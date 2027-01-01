package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

func TestInvestigationFailureReasonsExplainsToolBudget(t *testing.T) {
	reasons := investigationFailureReasons(Result{ErrorCode: "tool_budget", ErrorMessage: "tool call budget exceeded"}, errors.New("tool call budget exceeded"))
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

type pinnedInvestigator struct{ fakeExpertResolver }

func (p pinnedInvestigator) ResolveVersion(_ context.Context, scope, id, version string) (Expert, error) {
	if scope != "scope" || id != "db" || version != "pinned" {
		return Expert{}, errors.New("unexpected version")
	}
	return p.profile, nil
}

func TestInspectionNativeInvestigation(t *testing.T) {
	expert := Expert{ExpertID: "db", ExpertVersionID: "pinned", Name: "数据库"}
	var statuses []string
	var progress int
	var shared *executionBudget
	runner := fakeRunner{run: func(ctx context.Context, req Request) (Result, error) {
		var delegate Tool
		for _, tool := range req.InternalTools {
			if tool.Definition().Name == "investigate" {
				delegate = tool
			}
		}
		if req.ExecutionID != "parent" {
			if delegate != nil || req.Investigation != nil || req.ExecutionID != "child-investigation_1" || req.ActorID != "operator" || req.Purpose != PurposeInspection || req.ProviderID != "provider" || req.ModelName != "model" || req.ExpertVersionID != "pinned" || req.ResolvedExpert == nil || !req.delegated() || executionBudgetFromContext(ctx) != shared || !slices.Equal(req.Context.Targets.ResourceIDs(), []string{"r2"}) || !strings.Contains(req.Instruction, "排查锁") {
				return Result{}, errors.New("child escaped its grant")
			}
			if err := req.EventSink(Event{Type: "tool.requested", Payload: map[string]any{"purpose": "检查锁"}}); err != nil {
				return Result{}, err
			}
			_, err := req.EvidenceSink(ctx, ToolObservation{Type: "tool", Target: "target_2", ResourceID: "r2", ExecutionID: req.ExecutionID, ToolName: "locks", Status: StatusSucceeded})
			return Result{Output: `{"facts":["ok"],"inferences":[],"unchecked":[],"suggestions":[]}`, TotalTokens: 77, ToolCallCount: 1, Estimated: true}, err
		}
		shared = executionBudgetFromContext(ctx)
		if delegate == nil || delegate.Definition().Source != "engine-investigation" || !strings.Contains(req.Instruction, "expert_1") {
			t.Fatal("missing native tool")
		}
		task := map[string]any{"objective": "check", "targets": []string{"target_2"}, "reason": "why", "expected": "facts"}
		invoke := func() (ToolResult, error) { return delegate.Invoke(ctx, map[string]any{"tasks": []any{task}}) }
		if _, err := invoke(); err == nil {
			t.Fatal("missing member accepted")
		}
		task["expert"] = "expert_2"
		if _, err := invoke(); err == nil {
			t.Fatal("unknown member accepted")
		}
		task["expert"] = "expert_1"
		task["targets"] = []string{"target_1"}
		if _, err := invoke(); !errors.Is(err, ErrToolDenied) {
			t.Fatalf("denied target: %v", err)
		}
		task["targets"] = []string{"target_2"}
		if _, err := invoke(); err != nil {
			t.Fatal(err)
		}
		extra, err := invoke()
		if err != nil || extra.Output.(map[string]any)["status"] != "not_started" {
			t.Fatal("limit bypassed")
		}
		return Result{Output: "report", TotalTokens: 10, ToolCallCount: 1}, nil
	}}
	runtime := NewWithContext(runner, fakeRuntimeContextResolver{}, NewPolicyGateway(nil, 0, 0, 0)).WithExpertResolver(pinnedInvestigator{fakeExpertResolver{profile: expert}}).WithPlanResolver(hybridSkillPlans{}).WithMaxConcurrency(1)
	result, err := runtime.Execute(t.Context(), Request{
		ExecutionID: "parent", ActorID: "operator", ScopeID: "scope", ProviderID: "provider", ModelName: "model", Purpose: PurposeInspection, Profile: ProfileInspection, Task: "inspect",
		Context:             ContextRequest{DynamicResources: true, ResourceIDs: []string{"r1", "r2"}, TrackTargetStates: true},
		ResolvedExpertGroup: &ExpertGroup{Members: []ExpertGroupMember{{Expert: expert, Responsibility: "排查锁"}}},
		Investigation: &InvestigationPolicy{RunID: "test", MembersOnly: true, MaxTasks: 1, Concurrency: 1, Collaboration: 4,
			ExecutionID: func(ref string) string { return "child-" + ref },
			Authorize: func(ctx context.Context, ids []string) (context.Context, error) {
				if !slices.Equal(ids, []string{"r2"}) {
					return nil, ErrToolDenied
				}
				return ctx, nil
			}},
		EventSink: func(e Event) error {
			if e.Type == "investigation.updated" {
				statuses = append(statuses, e.Payload["status"].(string))
			}
			if e.Type == "investigation.progress" {
				progress++
			}
			return nil
		},
		EvidenceSink:   func(_ context.Context, o ToolObservation) (string, error) { return "e1", nil },
		EvidenceAccess: func(_ context.Context, items []EvidenceReference) map[string]bool { return map[string]bool{"e1": true} },
	})
	if err != nil || result.Status != StatusSucceeded || result.TotalTokens != 10 || len(result.Investigations) != 1 || result.Investigations[0].TotalTokens != 77 || !result.Investigations[0].Estimated || len(result.Evidence) != 1 || result.Evidence[0].ID != "e1" || !slices.Equal(statuses, []string{"queued", "running", "succeeded"}) || progress != 1 {
		t.Fatalf("result=%+v status=%v progress=%d err=%v", result, statuses, progress, err)
	}
	if usage := result.Totals(); usage.TotalTokens != 87 || usage.ToolCallCount != 2 || !usage.Estimated || !slices.Equal(usage.ExecutionIDs, []string{"parent", "child-investigation_1"}) {
		t.Fatal(usage)
	}
	if !slices.ContainsFunc(result.TargetStates, func(s TargetExecutionState) bool {
		return s.ResourceID == "r2" && s.Status == "observed" && s.ToolCalls == 1
	}) {
		t.Fatal(result.TargetStates)
	}
}

func TestDelegatesPreserveSummaryBudget(t *testing.T) {
	b := newExecutionBudget(Budget{MaxTokens: 100, MaxIterations: 2})
	if !b.beginIteration(true) || b.beginIteration(true) || !b.beginIteration(false) || b.beginIteration(false) {
		t.Fatal("invalid turn allowance")
	}
	maxOutput, release, ok := b.reserveModelTokens(10, 100, 25)
	if !ok || maxOutput != 65 {
		t.Fatal(maxOutput)
	}
	if _, _, ok := b.reserveModelTokens(1, 1, 25); ok {
		t.Fatal("second delegate consumed summary budget")
	}
	b.addTokens(75)
	release()
	if _, _, ok := b.reserveModelTokens(12, 13, 0); !ok {
		t.Fatal("parent could not summarize")
	}
}

func TestInvestigationConcurrencyAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{}, 3)
	terminal := make(chan string, 3)
	runner := fakeRunner{run: func(ctx context.Context, req Request) (Result, error) {
		if req.ExecutionID != "parent" {
			started <- struct{}{}
			<-ctx.Done()
			return Result{Status: StatusCancelled}, ctx.Err()
		}
		for _, tool := range req.InternalTools {
			if tool.Definition().Name != "investigate" {
				continue
			}
			if _, err := parseAgentToolSchema(tool.Definition(), "investigation"); err != nil {
				return Result{}, err
			}
			tasks := []any{}
			for _, id := range []string{"target_1", "target_2", "target_3"} {
				tasks = append(tasks, map[string]any{"objective": "check", "reason": "why", "expected": "facts", "targets": []string{id}})
			}
			_, err := tool.Invoke(ctx, map[string]any{"tasks": tasks})
			return Result{}, err
		}
		return Result{}, errors.New("delegate tool was not exposed")
	}}
	runtime := NewWithContext(runner, fakeRuntimeContextResolver{}, NewPolicyGateway(nil, 0, 0, 0)).WithPlanResolver(hybridSkillPlans{}).WithMaxConcurrency(1)
	done := make(chan error, 1)
	go func() {
		_, err := runtime.Execute(ctx, Request{ExecutionID: "parent", ScopeID: "scope", Task: "check", Purpose: PurposeDiagnosis,
			Context:       ContextRequest{ResourceIDs: []string{"a", "b", "c"}, DynamicResources: true},
			Investigation: &InvestigationPolicy{RunID: "run", Collaboration: 5, MaxTasks: 3, Concurrency: 2, ExecutionID: func(ref string) string { return ref }, Authorize: func(ctx context.Context, _ []string) (context.Context, error) { return ctx, nil }},
			EventSink: func(e Event) error {
				if e.Type == "investigation.updated" && e.Payload["completed_at"] != nil {
					terminal <- e.Payload["status"].(string)
				}
				return nil
			},
		})
		done <- err
	}()
	deadline := time.After(5 * time.Second)
	for range 2 {
		select {
		case <-started:
		case err := <-done:
			t.Fatal("unexpected completion", err)
		case <-deadline:
			t.Fatal("no parallel execution")
		}
	}
	cancel()
	select {
	case <-done:
	case <-deadline:
		t.Fatal("cancellation did not propagate")
	}
	if len(started) != 0 || len(terminal) != 3 {
		t.Fatal("unexpected extra starts or missing completion", len(started), len(terminal))
	}
	for range 3 {
		if status := <-terminal; status != "cancelled" {
			t.Fatal(status)
		}
	}
}
