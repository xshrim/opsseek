package diagnosis

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/resource"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

type batchCountingResources struct {
	items map[string]resource.Resource
	calls int
}

func (r *batchCountingResources) Get(_ context.Context, id string) (resource.Resource, error) {
	item, ok := r.items[id]
	if !ok {
		return resource.Resource{}, resource.ErrNotFound
	}
	return item, nil
}

func (r *batchCountingResources) GetMetadataMany(_ context.Context, ids []string) ([]resource.Resource, error) {
	r.calls++
	items := make([]resource.Resource, 0, len(ids))
	for _, id := range ids {
		if item, ok := r.items[id]; ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func TestInvestigationTargetsLoadsResourceMetadataInOneBatch(t *testing.T) {
	store := newRecordingStore()
	store.targets = []Target{
		{ResourceID: "resource-1"},
		{ResourceID: "resource-2"},
		{ResourceID: "resource-3"},
	}
	resources := &batchCountingResources{items: map[string]resource.Resource{
		"resource-1": {ID: "resource-1", ScopeID: "scope-1", Kind: "PostgreSQL", Name: "db-1"},
		"resource-2": {ID: "resource-2", ScopeID: "scope-1", Kind: "Redis", Name: "cache"},
		"resource-3": {ID: "resource-3", ScopeID: "scope-1", Kind: "Host", Name: "host"},
	}}
	orchestrator := NewOrchestrator(&Service{store: store, resources: resources}, nil, 0)

	targets, err := orchestrator.investigationTargets(context.Background(), store.session)
	if err != nil {
		t.Fatalf("investigationTargets() error = %v", err)
	}
	if resources.calls != 1 {
		t.Fatalf("metadata batch calls = %d, want 1", resources.calls)
	}
	if len(targets) != 3 || targets[0].Ref != "target_1" || targets[2].Name != "host" {
		t.Fatalf("investigation targets = %+v", targets)
	}
}

func TestSharedResourceKeepsMainRefAcrossBindings(t *testing.T) {
	store := newRecordingStore()
	store.targets = []Target{{ResourceID: "db"}, {ResourceID: "repo"}}
	store.session.ApplicationContext = json.RawMessage(`{"applications":[{"application":{"name":"A"},"resources":[{"id":"db","binding":{"database":"a"}}]},{"application":{"name":"B"},"resources":[{"id":"db","binding":{"database":"b"}}]}]}`)
	resources := &batchCountingResources{items: map[string]resource.Resource{"db": {ID: "db", ScopeID: "scope-1", Name: "db"}, "repo": {ID: "repo", ScopeID: "scope-1", Name: "repo"}}}
	targets, err := NewOrchestrator(&Service{store: store, resources: resources}, nil, 0).investigationTargets(t.Context(), store.session)
	if err != nil || len(targets) != 3 || targets[0].Ref == targets[1].Ref || targets[0].ResourceRef != "target_1" || targets[1].ResourceRef != "target_1" || targets[2].Ref != "target_2" {
		t.Fatalf("refs: %+v %v", targets, err)
	}
}

func TestInvestigationBatchRechecksDistinctResourceAccessOnce(t *testing.T) {
	resources := &batchCountingResources{items: map[string]resource.Resource{
		"resource-1": {ID: "resource-1", ScopeID: "scope-1"},
		"resource-2": {ID: "resource-2", ScopeID: "scope-1"},
	}}
	orchestrator := NewOrchestrator(&Service{resources: resources}, nil, 0)
	if err := orchestrator.authorizeInvestigationResources(context.Background(), []string{"resource-1", "resource-2", "resource-1"}); err != nil {
		t.Fatalf("authorizeInvestigationResources() error = %v", err)
	}
	if resources.calls != 1 {
		t.Fatalf("metadata batch calls = %d, want 1", resources.calls)
	}
	if err := orchestrator.authorizeInvestigationResources(context.Background(), []string{"resource-missing"}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("missing target error = %v, want forbidden", err)
	}
}

func TestInvestigationFailureReasonsExplainsToolBudget(t *testing.T) {
	reasons := investigationFailureReasons(engine.Result{ErrorCode: "tool_budget", ErrorMessage: "tool call budget exceeded"}, errors.New("tool call budget exceeded"))
	if len(reasons) != 1 || reasons[0] != "调查范围较大，单轮工具调用预算已用尽；此前收集的证据已保留，主智能体可据此继续分析或缩小范围后补充调查。" {
		t.Fatalf("tool budget reasons = %#v", reasons)
	}
}

func TestInvestigationOutputSchemaAcceptsUncitedStatements(t *testing.T) {
	var schemaValue any
	if err := json.Unmarshal([]byte(investigationOutputSchema), &schemaValue); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("memory://investigation-schema.json", schemaValue); err != nil {
		t.Fatalf("add schema: %v", err)
	}
	schema, err := compiler.Compile("memory://investigation-schema.json")
	if err != nil {
		t.Fatalf("compile schema: %v", err)
	}
	var report any
	if err := json.Unmarshal([]byte(`{
		"facts":["服务入口"],
		"inferences":[],
		"unchecked":["未检查依赖服务"],
		"suggestions":["检查运行日志"]
	}`), &report); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	if err := schema.Validate(report); err != nil {
		t.Fatalf("schema rejected structured investigation report: %v", err)
	}
	for _, invalid := range []any{"", 7} {
		report.(map[string]any)["facts"] = []any{invalid}
		if schema.Validate(report) == nil {
			t.Fatal("invalid fact accepted")
		}
	}
}

func TestDecodeInvestigationResultAcceptsUncitedStatements(t *testing.T) {
	result, err := decodeInvestigationResult(`{
		"facts":["服务入口"],
		"inferences":["入口可用"],
		"unchecked":["未检查依赖服务"],
		"suggestions":["检查运行日志"]
	}`)
	if err != nil {
		t.Fatalf("decodeInvestigationResult() error = %v", err)
	}
	if len(result.Facts) != 1 || result.Facts[0] != "服务入口" {
		t.Fatalf("facts = %#v", result.Facts)
	}
	if len(result.Inferences) != 1 || result.Inferences[0] != "入口可用" {
		t.Fatalf("inferences = %#v", result.Inferences)
	}
	if len(result.Unchecked) != 1 || result.Unchecked[0] != "未检查依赖服务" {
		t.Fatalf("unchecked = %#v", result.Unchecked)
	}
	if len(result.Suggestions) != 1 || result.Suggestions[0] != "检查运行日志" {
		t.Fatalf("suggestions = %#v", result.Suggestions)
	}
}

func TestInvestigationTargetKeepsServerContextOutOfModelPayload(t *testing.T) {
	target := investigationTarget{
		Ref:     "target_1",
		Name:    "orders",
		Kind:    "PostgreSQL",
		context: json.RawMessage(`{"applications":[{"internal":"large server-only context"}]}`),
	}
	encoded, err := json.Marshal(target)
	if err != nil {
		t.Fatalf("marshal target: %v", err)
	}
	if string(encoded) != `{"ref":"target_1","name":"orders","kind":"PostgreSQL"}` {
		t.Fatalf("model target payload = %s", encoded)
	}
}
