package engine

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type workflowServiceEngine struct {
	mu       sync.Mutex
	requests []Request
}

func (e *workflowServiceEngine) Name() string { return "test" }
func (e *workflowServiceEngine) Execute(_ context.Context, request Request) (Result, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.requests = append(e.requests, request)
	return Result{ExecutionID: request.ExecutionID, Status: StatusSucceeded, Output: "ok", TotalTokens: 3}, nil
}
func (e *workflowServiceEngine) Stream(context.Context, Request) (<-chan Event, error) {
	return nil, nil
}
func (e *workflowServiceEngine) Cancel(context.Context, string) error { return nil }

type workflowServiceRetriever struct{}

func (workflowServiceRetriever) Retrieve(context.Context, KnowledgeQuery) (RetrievalResult, error) {
	return RetrievalResult{Chunks: []KnowledgeChunk{{ID: "chunk-1", Content: "evidence"}}}.Normalize(), nil
}

func TestWorkflowServiceExecutesModelAndRetrievalNodes(t *testing.T) {
	store := &memoryWorkflowRuns{runs: map[string]WorkflowRun{"run-1": {
		ID: "run-1", WorkflowID: "wf-1", WorkflowVersion: 1, ExecutionID: "exec-1", ScopeID: "scope-1", Status: WorkflowRunPending,
		Input: map[string]any{"from_run": true}, State: map[string]any{},
	}}}
	engine := &workflowServiceEngine{}
	service := NewWorkflowService(store, engine, nil, workflowServiceRetriever{})
	wf := Workflow{ID: "wf-1", ScopeID: "scope-1", Name: "test", Version: 1, Enabled: true, Nodes: []WorkflowNode{
		{ID: "retrieve", Type: WorkflowNodeRetrieval, Name: "retrieve", Config: map[string]any{"knowledge_base_ids": []string{"kb-1"}, "query": "latency"}},
		{ID: "agent", Type: WorkflowNodeAgent, Name: "agent", Config: map[string]any{"task": "summarize", "purpose": "diagnosis"}},
	}, Edges: []WorkflowEdge{{From: "retrieve", To: "agent"}}}
	if _, err := service.Execute(context.Background(), wf, "run-1"); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if len(engine.requests) != 1 || engine.requests[0].Task != "summarize" || engine.requests[0].Purpose != PurposeDiagnosis {
		t.Fatalf("unexpected model requests: %+v", engine.requests)
	}
	if store.runs["run-1"].Status != WorkflowRunSucceeded {
		t.Fatalf("status=%s", store.runs["run-1"].Status)
	}
	outputs, ok := store.runs["run-1"].State["node_outputs"].(map[string]any)
	if !ok || outputs["retrieve"] == nil || outputs["agent"] == nil {
		t.Fatalf("missing node outputs: %#v", store.runs["run-1"].State)
	}
}

func TestWorkflowServiceToolNodeUsesGateway(t *testing.T) {
	store := &memoryWorkflowRuns{runs: map[string]WorkflowRun{"run-1": {ID: "run-1", WorkflowID: "wf-1", WorkflowVersion: 1, ExecutionID: "exec-1", ScopeID: "scope-1", Status: WorkflowRunPending, State: map[string]any{}}}}
	var closed atomic.Int32
	provider := fixedToolProvider{closeFn: func() error { closed.Add(1); return nil }, accessModeContextProvider: accessModeContextProvider{kinds: []string{"Host"}, modes: []string{"direct"}}, value: "ok"}
	tooling := NewContextTooling(fakeContextResourceReader{resources: map[string]ContextResource{"resource-1": {ID: "resource-1", ScopeID: "scope-1", Kind: "Host", Form: "direct"}}}, provider)
	service := NewWorkflowService(store, &workflowServiceEngine{}, tooling, nil)
	wf := Workflow{ID: "wf-1", ScopeID: "scope-1", Name: "test", Version: 1, Enabled: true, Nodes: []WorkflowNode{{ID: "tool", Type: WorkflowNodeTool, Name: "inspect", Config: map[string]any{"resource_id": "resource-1", "name": "host_processes", "arguments": map[string]any{"key": "value"}}}}}
	if _, err := service.Execute(context.Background(), wf, "run-1"); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if store.runs["run-1"].Status != WorkflowRunSucceeded {
		t.Fatalf("status=%s", store.runs["run-1"].Status)
	}
	if closed.Load() != 1 {
		t.Fatalf("tool cleanup count = %d", closed.Load())
	}
	wf.Nodes[0].Config["name"] = "unknown"
	if _, err := service.tool(t.Context(), store.runs["run-1"], wf.Nodes[0]); err == nil || closed.Load() != 2 {
		t.Fatalf("unknown tool: err=%v cleanups=%d", err, closed.Load())
	}
}

func TestWorkflowServiceParallelBranchesRunConcurrently(t *testing.T) {
	store := &memoryWorkflowRuns{runs: map[string]WorkflowRun{"run-1": {ID: "run-1", WorkflowID: "wf-1", WorkflowVersion: 1, ExecutionID: "exec-1", ScopeID: "scope-1", Status: WorkflowRunPending, State: map[string]any{}}}}
	engine := &workflowServiceEngine{}
	service := NewWorkflowService(store, engine, nil, nil)
	wf := Workflow{ID: "wf-1", ScopeID: "scope-1", Name: "parallel", Version: 1, Enabled: true, Nodes: []WorkflowNode{{
		ID: "fanout", Type: WorkflowNodeParallel, Name: "fanout", Config: map[string]any{"branches": []any{
			map[string]any{"id": "one", "type": "agent", "name": "one", "config": map[string]any{"task": "one"}},
			map[string]any{"id": "two", "type": "agent", "name": "two", "config": map[string]any{"task": "two"}},
		}},
	}}}
	if _, err := service.Execute(context.Background(), wf, "run-1"); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if len(engine.requests) != 2 {
		t.Fatalf("requests=%d, want 2", len(engine.requests))
	}
}

func TestWorkflowServiceBoundsNestedParallelBranchesAcrossOneTree(t *testing.T) {
	store := &memoryWorkflowRuns{runs: map[string]WorkflowRun{"run-1": {ID: "run-1", WorkflowID: "wf-1", WorkflowVersion: 1, ExecutionID: "exec-1", ScopeID: "scope-1", Status: WorkflowRunPending, State: map[string]any{}}}}
	var active, maximum atomic.Int32
	service := NewWorkflowService(store, &concurrencyWorkflowEngine{active: &active, maximum: &maximum}, nil, nil)
	branches := make([]any, 32)
	for i := range branches {
		branches[i] = map[string]any{"id": fmt.Sprintf("branch-%d", i), "type": "agent", "name": "branch", "config": map[string]any{"task": "work"}}
	}
	wf := Workflow{ID: "wf-1", ScopeID: "scope-1", Name: "parallel", Version: 1, Enabled: true, Nodes: []WorkflowNode{{
		ID: "fanout", Type: WorkflowNodeParallel, Name: "fanout", Config: map[string]any{"branches": branches},
	}}}
	if _, err := service.Execute(context.Background(), wf, "run-1"); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if got := maximum.Load(); got > maxWorkflowConcurrency {
		t.Fatalf("workflow parallelism=%d, want <=%d", got, maxWorkflowConcurrency)
	}
}

type concurrencyWorkflowEngine struct {
	active, maximum *atomic.Int32
}

func (*concurrencyWorkflowEngine) Name() string { return "concurrency-test" }
func (e *concurrencyWorkflowEngine) Execute(ctx context.Context, request Request) (Result, error) {
	current := e.active.Add(1)
	for {
		old := e.maximum.Load()
		if current <= old || e.maximum.CompareAndSwap(old, current) {
			break
		}
	}
	time.Sleep(2 * time.Millisecond)
	e.active.Add(-1)
	return Result{ExecutionID: request.ExecutionID, Status: StatusSucceeded, Output: "ok"}, nil
}
func (*concurrencyWorkflowEngine) Stream(context.Context, Request) (<-chan Event, error) {
	return nil, nil
}
func (*concurrencyWorkflowEngine) Cancel(context.Context, string) error { return nil }

func TestWorkflowServiceRejectsApprovalBranchBeforeStartingParallelWork(t *testing.T) {
	store := &memoryWorkflowRuns{runs: map[string]WorkflowRun{"run-1": {
		ID: "run-1", WorkflowID: "wf-1", WorkflowVersion: 1, ExecutionID: "exec-1", ScopeID: "scope-1", Status: WorkflowRunPending, State: map[string]any{},
	}}}
	model := &workflowServiceEngine{}
	service := NewWorkflowService(store, model, nil, nil)
	wf := Workflow{ID: "wf-1", ScopeID: "scope-1", Name: "parallel", Version: 1, Enabled: true, Nodes: []WorkflowNode{{
		ID: "fanout", Type: WorkflowNodeParallel, Name: "fanout", Config: map[string]any{"branches": []any{
			map[string]any{"id": "work", "type": "agent", "name": "work", "config": map[string]any{"task": "work"}},
			map[string]any{"id": "approval", "type": "approval", "name": "approval"},
		}},
	}}}
	run, err := service.Execute(context.Background(), wf, "run-1")
	if err != nil {
		t.Fatalf("workflow persistence error = %v", err)
	}
	if run.Status != WorkflowRunFailed || !strings.Contains(run.ErrorMessage, "approval nodes are not supported") {
		t.Fatalf("expected explicit approval rejection, run=%+v", run)
	}
	if len(model.requests) != 0 {
		t.Fatalf("parallel work started before validation: %d requests", len(model.requests))
	}
}

func TestWorkflowModelExecutionIdentity(t *testing.T) {
	e := &workflowServiceEngine{}
	s := &WorkflowService{Engine: e}
	node := WorkflowNode{ID: "n", Type: WorkflowNodeAgent, Config: map[string]any{"task": "test", "execution_id": "fixed"}}
	node.Retry.MaxAttempts = 2
	for round := 1; round <= 2; round++ {
		_, err := executeWorkflowNode(t.Context(), WorkflowRun{ID: "r", Attempt: round}, node, func(ctx context.Context, run WorkflowRun, n WorkflowNode) (WorkflowNodeResult, error) {
			result, err := s.node(ctx, run, n)
			if n.attempt == 1 {
				return result, context.DeadlineExceeded
			}
			return result, err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	ids := map[string]bool{}
	for _, r := range e.requests {
		ids[r.ExecutionID] = true
	}
	if len(ids) != 4 || ids["fixed"] {
		t.Fatal(ids)
	}
}
