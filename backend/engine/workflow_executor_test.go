package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"opsseek/backend/pagination"
)

type memoryWorkflowRuns struct {
	mu   sync.Mutex
	runs map[string]WorkflowRun
}

func (m *memoryWorkflowRuns) CreateWorkflowRun(context.Context, WorkflowRunInput) (WorkflowRun, error) {
	panic("unused")
}
func (m *memoryWorkflowRuns) GetWorkflowRun(_ context.Context, id string) (WorkflowRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	run, ok := m.runs[id]
	if !ok {
		return WorkflowRun{}, ErrWorkflowRunNotFound
	}
	return run, nil
}
func (m *memoryWorkflowRuns) ListWorkflowRuns(context.Context, string, int, *pagination.Position) ([]WorkflowRun, error) {
	panic("unused")
}
func (m *memoryWorkflowRuns) UpdateWorkflowRun(_ context.Context, id string, patch WorkflowRunPatch) (WorkflowRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	run, ok := m.runs[id]
	if !ok {
		return WorkflowRun{}, ErrWorkflowRunNotFound
	}
	if run.Status != WorkflowRunRunning || run.Attempt != patch.Attempt {
		return WorkflowRun{}, ErrWorkflowRunConflict
	}
	updated, err := run.Transition(patch.Status)
	if err != nil {
		return WorkflowRun{}, err
	}
	if patch.CurrentNodeID != "" {
		updated.CurrentNodeID = patch.CurrentNodeID
	}
	updated.Attempt = patch.Attempt
	if patch.State != nil {
		updated.State = patch.State
	}
	updated.ErrorCode, updated.ErrorMessage = patch.ErrorCode, patch.ErrorMessage
	m.runs[id] = updated
	return updated, nil
}

func TestWorkflowExecutorPersistsNodeProgressAndResumesApproval(t *testing.T) {
	workflow := Workflow{ID: "wf-1", ScopeID: "scope-1", Name: "test", Version: 1, Enabled: true, Nodes: []WorkflowNode{
		{ID: "a", Type: WorkflowNodeTool, Name: "first"}, {ID: "approval", Type: WorkflowNodeApproval, Name: "approve"}, {ID: "b", Type: WorkflowNodeAgent, Name: "last"},
	}, Edges: []WorkflowEdge{{From: "a", To: "approval"}, {From: "approval", To: "b"}}}
	store := &memoryWorkflowRuns{runs: map[string]WorkflowRun{"run-1": {ID: "run-1", WorkflowID: "wf-1", WorkflowVersion: 1, Status: WorkflowRunPending, State: map[string]any{}}}}
	executor := WorkflowExecutor{Runs: store}
	called := make([]string, 0)
	step := func(_ context.Context, _ WorkflowRun, node WorkflowNode) (WorkflowNodeResult, error) {
		called = append(called, node.ID)
		return WorkflowNodeResult{Output: map[string]any{"secret": "value"}}, nil
	}
	run, err := executor.Execute(context.Background(), workflow, "run-1", step)
	if err != nil || run.Status != WorkflowRunWaitingApproval || len(called) != 1 || called[0] != "a" {
		t.Fatalf("first execution run=%#v called=%v err=%v", run, called, err)
	}
	if _, ok := run.State["node_outputs"].(map[string]any); !ok {
		t.Fatalf("node output snapshot missing: %#v", run.State)
	}
	run, err = executor.Execute(context.Background(), workflow, "run-1", step)
	if err != nil || run.Status != WorkflowRunSucceeded || len(called) != 2 || called[1] != "b" {
		t.Fatalf("resumed execution run=%#v called=%v err=%v", run, called, err)
	}
}

func TestWorkflowFailureCancelsSibling(t *testing.T) {
	w := Workflow{ID: "wf", Version: 1, Nodes: []WorkflowNode{{ID: "fail", Type: WorkflowNodeTool, Name: "fail"}, {ID: "other", Type: WorkflowNodeTool, Name: "other"}}}
	e := WorkflowExecutor{Runs: &memoryWorkflowRuns{runs: map[string]WorkflowRun{"r": {ID: "r", WorkflowID: w.ID, WorkflowVersion: 1, Status: WorkflowRunPending}}}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started := make(chan struct{})
	stopped := make(chan struct{})
	run, err := e.Execute(ctx, w, "r", func(ctx context.Context, _ WorkflowRun, node WorkflowNode) (WorkflowNodeResult, error) {
		if node.ID == "fail" {
			select {
			case <-started:
			case <-ctx.Done():
			}
			return WorkflowNodeResult{}, errors.New("failed")
		}
		close(started)
		<-ctx.Done()
		close(stopped)
		return WorkflowNodeResult{}, ctx.Err()
	})
	if err != nil || run.Status != WorkflowRunFailed || ctx.Err() != nil {
		t.Fatalf("run %v, error %v", run, err)
	}
	select {
	case <-stopped:
	default:
		t.Fatal("executor returned before sibling stopped")
	}
}

func TestWorkflowExecutorStopsAfterNodeFailure(t *testing.T) {
	workflow := Workflow{ID: "wf-1", ScopeID: "scope-1", Name: "test", Version: 1, Enabled: true, Nodes: []WorkflowNode{{ID: "a", Type: WorkflowNodeTool, Name: "first"}}}
	store := &memoryWorkflowRuns{runs: map[string]WorkflowRun{"run-1": {ID: "run-1", WorkflowID: "wf-1", WorkflowVersion: 1, Status: WorkflowRunPending, State: map[string]any{}}}}
	_, err := (WorkflowExecutor{Runs: store}).Execute(context.Background(), workflow, "run-1", func(context.Context, WorkflowRun, WorkflowNode) (WorkflowNodeResult, error) {
		return WorkflowNodeResult{}, errors.New("failed")
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.runs["run-1"].Status != WorkflowRunFailed || store.runs["run-1"].ErrorCode != "node_failed" {
		t.Fatalf("failed run=%#v", store.runs["run-1"])
	}
}

type workflowAdmissionGate struct {
	ready   chan struct{}
	release chan struct{}
}

func (g workflowAdmissionGate) AcquireExecution(ctx context.Context) (context.Context, func(), error) {
	close(g.ready)
	select {
	case <-g.release:
		return ctx, func() {}, nil
	case <-ctx.Done():
		return ctx, nil, ctx.Err()
	}
}

func TestWorkflowWaitsForAdmissionBeforeClaimingRun(t *testing.T) {
	w := Workflow{ID: "wf", ScopeID: "scope", Name: "workflow", Version: 1, Enabled: true, Nodes: []WorkflowNode{{ID: "a", Type: WorkflowNodeTool, Name: "tool"}}}
	store := &memoryWorkflowRuns{runs: map[string]WorkflowRun{"run": {ID: "run", WorkflowID: w.ID, WorkflowVersion: w.Version, Status: WorkflowRunPending}}}
	gate := workflowAdmissionGate{ready: make(chan struct{}), release: make(chan struct{})}
	executor := WorkflowExecutor{Runs: store, Admission: gate}
	done := make(chan error, 1)
	go func() {
		_, err := executor.Execute(context.Background(), w, "run", func(context.Context, WorkflowRun, WorkflowNode) (WorkflowNodeResult, error) {
			return WorkflowNodeResult{}, nil
		})
		done <- err
	}()
	<-gate.ready
	if got := store.runs["run"].Status; got != WorkflowRunPending {
		t.Fatalf("workflow status while waiting = %s, want pending", got)
	}
	close(gate.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := store.runs["run"].Status; got != WorkflowRunSucceeded {
		t.Fatalf("workflow status after execution = %s, want succeeded", got)
	}
}

func TestWorkflowCancellationReleasesQueuedAdmissionWait(t *testing.T) {
	w := Workflow{ID: "wf", ScopeID: "scope", Name: "workflow", Version: 1, Enabled: true, Nodes: []WorkflowNode{{ID: "a", Type: WorkflowNodeTool, Name: "tool"}}}
	store := &memoryWorkflowRuns{runs: map[string]WorkflowRun{"run": {ID: "run", WorkflowID: w.ID, WorkflowVersion: w.Version, Status: WorkflowRunPending}}}
	gate := workflowAdmissionGate{ready: make(chan struct{}), release: make(chan struct{})}
	service := NewWorkflowService(store, &workflowServiceEngine{}, nil, nil).WithAdmission(gate)
	done := make(chan error, 1)
	go func() {
		_, err := service.ExecuteRun(context.Background(), w, store.runs["run"])
		done <- err
	}()
	<-gate.ready
	if err := service.CancelRun(context.Background(), "run"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("queued workflow cancellation = %v, want context canceled", err)
	}
	if got := store.runs["run"].Status; got != WorkflowRunPending {
		t.Fatalf("workflow status after local queue cancellation = %s, want pending", got)
	}
}

func (m *memoryWorkflowRuns) ClaimWorkflowRun(_ context.Context, want WorkflowRun) (WorkflowRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.runs[want.ID]
	if r.Status != want.Status || r.Attempt != want.Attempt || (r.Status != WorkflowRunPending && r.Status != WorkflowRunWaitingApproval) {
		return WorkflowRun{}, ErrWorkflowRunConflict
	}
	r.Status = WorkflowRunRunning
	r.Attempt++
	m.runs[r.ID] = r
	return r, nil
}
func (m *memoryWorkflowRuns) RenewWorkflowRun(context.Context, string, int) error { return nil }
func (m *memoryWorkflowRuns) CancelWorkflowRun(context.Context, string) (WorkflowRun, error) {
	panic("unused")
}

func TestConcurrentWorkflowClaimAndJoin(t *testing.T) {
	w := Workflow{ID: "wf", Version: 1, Nodes: []WorkflowNode{{ID: "a", Type: WorkflowNodeTool, Name: "a"}, {ID: "b", Type: WorkflowNodeTool, Name: "b"}, {ID: "join", Type: WorkflowNodeAgent, Name: "join"}}, Edges: []WorkflowEdge{{From: "a", To: "join"}, {From: "b", To: "join"}}}
	e := WorkflowExecutor{Runs: &memoryWorkflowRuns{runs: map[string]WorkflowRun{"r": {ID: "r", WorkflowID: w.ID, WorkflowVersion: 1, Status: WorkflowRunPending}}}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started := make(chan string, 4)
	release := make(chan struct{})
	step := func(ctx context.Context, r WorkflowRun, n WorkflowNode) (WorkflowNodeResult, error) {
		if n.ID == "join" {
			if len(workflowOutputs(r.State)) != 2 {
				t.Error("missing predecessor outputs")
			}
			return WorkflowNodeResult{}, nil
		}
		started <- n.ID
		select {
		case <-ctx.Done():
			return WorkflowNodeResult{}, ctx.Err()
		case <-release:
		}
		return WorkflowNodeResult{Output: map[string]any{"name": n.ID}}, nil
	}
	result := make(chan error, 1)
	go func() {
		r, err := e.Execute(ctx, w, "r", step)
		if err == nil && r.Status != WorkflowRunSucceeded {
			err = errors.New("did not succeed")
		}
		result <- err
	}()
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("independent nodes did not overlap")
		}
	}
	if _, err := e.Execute(ctx, w, "r", step); !errors.Is(err, ErrWorkflowRunConflict) {
		t.Fatalf("second start: %v", err)
	}
	close(release)
	if err := <-result; err != nil || len(started) != 0 {
		t.Fatalf("repeated execution or failure: %v", err)
	}
}
