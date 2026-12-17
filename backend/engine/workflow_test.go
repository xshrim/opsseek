package engine

import (
	"context"
	"errors"
	"testing"
)

func TestWorkflowValidateAcceptsDAGAndRejectsUnknownEdges(t *testing.T) {
	workflow := Workflow{ID: "wf-1", ScopeID: "scope-1", Name: "diagnose", Version: 1, Nodes: []WorkflowNode{
		{ID: "retrieve", Type: WorkflowNodeRetrieval, Name: "retrieve evidence"},
		{ID: "agent", Type: WorkflowNodeAgent, Name: "analyze", Retry: RetryPolicy{MaxAttempts: 2}},
	}, Edges: []WorkflowEdge{{From: "retrieve", To: "agent"}}}
	if err := workflow.Validate(); err != nil {
		t.Fatalf("valid workflow rejected: %v", err)
	}
	workflow.Edges = append(workflow.Edges, WorkflowEdge{From: "agent", To: "missing"})
	if err := workflow.Validate(); err == nil {
		t.Fatal("unknown edge target accepted")
	}
}

func TestWorkflowValidateRejectsCycles(t *testing.T) {
	workflow := Workflow{ID: "wf-1", ScopeID: "scope-1", Name: "cycle", Version: 1, Nodes: []WorkflowNode{
		{ID: "a", Type: WorkflowNodeTool, Name: "a"}, {ID: "b", Type: WorkflowNodeTool, Name: "b"},
	}, Edges: []WorkflowEdge{{From: "a", To: "b"}, {From: "b", To: "a"}}}
	if err := workflow.Validate(); !errors.Is(err, ErrWorkflowCycle) {
		t.Fatalf("cycle error = %v", err)
	}
}

func TestWorkflowFromResourceRejectsUnsupportedConditions(t *testing.T) {
	for name, config := range map[string]map[string]any{
		"conditional edge": {
			"version": 1,
			"nodes": []any{
				map[string]any{"id": "a", "type": "tool", "name": "a"},
				map[string]any{"id": "b", "type": "tool", "name": "b"},
			},
			"edges": []any{map[string]any{"from": "a", "to": "b", "condition": "matched"}},
		},
		"condition node": {
			"version": 1,
			"nodes":   []any{map[string]any{"id": "a", "type": "condition", "name": "branch"}},
			"edges":   []any{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := WorkflowFromResource("wf", "scope", "workflow", config); err == nil {
				t.Fatal("unsupported condition contract was accepted")
			}
		})
	}
}

func TestWorkflowValidatesExplicitOutputReferences(t *testing.T) {
	base := Workflow{ID: "wf", ScopeID: "scope", Name: "flow", Version: 1, Nodes: []WorkflowNode{
		{ID: "fetch", Type: WorkflowNodeTool, Name: "fetch"},
		{ID: "use", Type: WorkflowNodeAgent, Name: "use", Config: map[string]any{"input": map[string]any{"value": map[string]any{"$ref": map[string]any{"node": "fetch", "path": []any{"items", float64(0), "name"}}}}}},
	}, Edges: []WorkflowEdge{{From: "fetch", To: "use"}}}
	if err := base.Validate(); err != nil {
		t.Fatalf("valid output reference rejected: %v", err)
	}
	base.Edges = nil
	if err := base.Validate(); err == nil {
		t.Fatal("reference without a dependency edge was accepted")
	}
}

func TestWorkflowExecutorResolvesOutputReferences(t *testing.T) {
	workflow := Workflow{ID: "wf-1", ScopeID: "scope-1", Name: "test", Version: 1, Enabled: true, Nodes: []WorkflowNode{
		{ID: "fetch", Type: WorkflowNodeTool, Name: "fetch"},
		{ID: "consume", Type: WorkflowNodeAgent, Name: "consume", Config: map[string]any{"input": map[string]any{"value": map[string]any{"$ref": map[string]any{"node": "fetch", "path": []any{"items", float64(0), "name"}}}}}},
	}, Edges: []WorkflowEdge{{From: "fetch", To: "consume"}}}
	store := &memoryWorkflowRuns{runs: map[string]WorkflowRun{"run-1": {ID: "run-1", WorkflowID: "wf-1", WorkflowVersion: 1, Status: WorkflowRunPending, State: map[string]any{}}}}
	var got any
	_, err := (WorkflowExecutor{Runs: store}).Execute(context.Background(), workflow, "run-1", func(_ context.Context, _ WorkflowRun, node WorkflowNode) (WorkflowNodeResult, error) {
		if node.ID == "fetch" {
			return WorkflowNodeResult{Output: map[string]any{"items": []any{map[string]any{"name": "resolved"}}}}, nil
		}
		got = node.Config["input"].(map[string]any)["value"]
		return WorkflowNodeResult{}, nil
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got != "resolved" {
		t.Fatalf("resolved input = %#v, want %q", got, "resolved")
	}
}

func TestWorkflowRunTransitionGuardsTerminalStates(t *testing.T) {
	run := WorkflowRun{ID: "run-1", WorkflowID: "wf-1", WorkflowVersion: 1, Status: WorkflowRunPending}
	var err error
	if run, err = run.Transition(WorkflowRunRunning); err != nil {
		t.Fatal(err)
	}
	if run, err = run.Transition(WorkflowRunWaitingApproval); err != nil {
		t.Fatal(err)
	}
	if run, err = run.Transition(WorkflowRunRunning); err != nil {
		t.Fatal(err)
	}
	if run, err = run.Transition(WorkflowRunSucceeded); err != nil {
		t.Fatal(err)
	}
	if _, err = run.Transition(WorkflowRunRunning); err == nil {
		t.Fatal("terminal workflow run was allowed to resume")
	}
}
