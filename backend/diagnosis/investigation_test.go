package diagnosis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/resource"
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

type investigationRunner func(context.Context, engine.Request) (engine.Result, error)

func (f investigationRunner) Run(ctx context.Context, req engine.Request) (engine.Result, error) {
	return f(ctx, req)
}

type investigationResolver struct {
	engine.PlanResolver
}

func (investigationResolver) ResolveBuiltinSkills(context.Context, string, engine.SkillSelectionContext) ([]engine.BuiltinSkillSummary, []engine.AutomaticSkill, error) {
	return nil, nil, nil
}

func (investigationResolver) Resolve(_ context.Context, c engine.ContextRequest) (engine.ResolvedContext, error) {
	var result engine.ResolvedContext
	for _, id := range c.ResourceIDs {
		result.Resources = append(result.Resources, engine.ContextResource{ID: id, Name: "opsseek", Kind: "Repository", Binding: c.ResourceBindings[id]})
	}
	return result, nil
}

func TestInvestigationUsesMainTargetAndLimitsChild(t *testing.T) {
	store := newRecordingStore()
	session := store.session
	session.Collaboration = 3
	resources := &batchCountingResources{items: map[string]resource.Resource{"internal-repo": {ID: "internal-repo", ScopeID: "scope-1", Kind: "Repository"}}}
	registry := engine.NewTargetRegistry()
	var childLoaded bool
	runner := investigationRunner(func(ctx context.Context, req engine.Request) (engine.Result, error) {
		var load, investigate engine.Tool
		for _, tool := range req.InternalTools {
			switch tool.Definition().Name {
			case "load_resource_context":
				load = tool
			case "investigate":
				investigate = tool
			}
		}
		if load == nil {
			return engine.Result{}, errors.New("missing load tool")
		}
		args := map[string]any{"targets": []string{"target_2"}}
		if _, err := load.Invoke(ctx, args); err != nil {
			return engine.Result{}, err
		}
		if req.ResolvedContext.Resources[0].ID != "internal-repo" || req.ResolvedContext.Resources[0].Binding["branch"] != "main" {
			return engine.Result{}, errors.New("incorrect repository binding")
		}
		if investigate == nil {
			if _, err := load.Invoke(ctx, map[string]any{"targets": []string{"target_1"}}); !errors.Is(err, engine.ErrUnknownTarget) {
				return engine.Result{}, errors.New("child accessed unassigned target")
			}
			childLoaded = true
			return engine.Result{Status: engine.StatusSucceeded, Output: `{"facts":[],"inferences":[],"unchecked":[],"suggestions":[]}`}, nil
		}
		task := map[string]any{"objective": "inspect repo", "reason": "find entry point", "expected": "source", "targets": []string{"target_9"}}
		batch := map[string]any{"tasks": []any{task}}
		if _, err := investigate.Invoke(ctx, batch); !errors.Is(err, engine.ErrUnknownTarget) {
			t.Fatalf("unknown target error %v", err)
		}
		task["targets"] = args["targets"]
		result, err := investigate.Invoke(ctx, batch)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(result.Output)
		if !childLoaded || bytes.Contains(data, []byte("internal-repo")) || !bytes.Contains(data, []byte(`"targets":["target_2"]`)) {
			t.Fatalf("task payload %s", data)
		}
		return engine.Result{Status: engine.StatusSucceeded, Output: "done"}, nil
	})
	runtime := engine.NewWithContext(runner, investigationResolver{}, engine.NewPolicyGateway(nil, 0, 0, 0)).WithPlanResolver(investigationResolver{})
	o := NewOrchestrator(&Service{store: store, resources: resources}, runtime, 0)
	policy := o.investigationPolicy(t.Context(), session, Run{ID: "run"})
	options := engine.BindingOptions{}
	options.Add("internal-repo", map[string]any{"branch": "main"}, "app")
	_, err := runtime.Execute(t.Context(), engine.Request{ScopeID: "scope-1", Task: "main", Investigation: policy, Purpose: engine.PurposeDiagnosis, Context: engine.ContextRequest{DynamicResources: true, Targets: registry, ResourceIDs: []string{"db", "internal-repo"}, BindingOptions: options}})
	if err != nil || !childLoaded || resources.calls != 1 {
		t.Fatalf("child loaded %v, checks %d, err %v", childLoaded, resources.calls, err)
	}
}
