package inspection

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

type timeoutStore struct {
	Store
	saved   ExecutionResult
	saveErr error
}

func (*timeoutStore) ClaimJob(context.Context, string, string, time.Duration) (Job, bool, error) {
	return Job{ID: "job", RunID: "run", Attempt: 2, MaxAttempts: 2}, true, nil
}
func (*timeoutStore) GetRun(context.Context, string) (Run, Task, []string, error) {
	return Run{ID: "run"}, Task{TimeoutSeconds: 1}, nil, nil
}
func (*timeoutStore) StartRun(context.Context, Job) error { return nil }
func (s *timeoutStore) CompleteRun(ctx context.Context, _ Job, result ExecutionResult, _ error) error {
	s.saved = result
	s.saveErr = ctx.Err()
	return ctx.Err()
}

type timeoutRunner struct{ t *testing.T }

func (r timeoutRunner) Run(ctx context.Context, run Run, _ Task, _ []string) (ExecutionResult, error) {
	if run.Attempt != 2 {
		r.t.Fatalf("retry attempt not passed to engine runner: %d", run.Attempt)
	}
	<-ctx.Done()
	return ExecutionResult{Content: "中断前已有输出"}, ctx.Err()
}

func TestTimeoutPersistsPartialOutputWithLiveSaveContext(t *testing.T) {
	store := &timeoutStore{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	claimed, err := NewWorker(store, timeoutRunner{t}, "worker", time.Minute).Process(ctx, "job")
	if !claimed || err != nil || store.saveErr != nil || store.saved.Content != "中断前已有输出" {
		t.Fatalf("claim=%v err=%v saved=%+v", claimed, err, store)
	}
}

type completedTargetsStore struct {
	Store
	completed ExecutionResult
}

func (*completedTargetsStore) ClaimJob(context.Context, string, string, time.Duration) (Job, bool, error) {
	return Job{ID: "job", RunID: "run", Attempt: 2, MaxAttempts: 2}, true, nil
}
func (*completedTargetsStore) GetRun(context.Context, string) (Run, Task, []string, error) {
	return Run{ID: "run", Content: "此前报告", ResultLevel: ResultWarning, ToolCallCount: 4, TotalTokens: 120, Partial: true, TargetStates: []TargetState{{ResourceID: "resource-1", Status: "succeeded"}}}, Task{TimeoutSeconds: 1}, []string{"resource-1"}, nil
}
func (*completedTargetsStore) StartRun(context.Context, Job) error { return nil }
func (s *completedTargetsStore) CompleteRun(_ context.Context, _ Job, result ExecutionResult, err error) error {
	s.completed = result
	return err
}

type reportOnlyRunner struct{ t *testing.T }

func (r reportOnlyRunner) Run(_ context.Context, _ Run, _ Task, targets []string) (ExecutionResult, error) {
	if len(targets) != 1 || targets[0] != "resource-1" {
		r.t.Fatal("retry lost an authorized candidate")
	}
	return ExecutionResult{Content: "恢复报告"}, nil
}

func TestRetryUsesFullCandidateScope(t *testing.T) {
	store := &completedTargetsStore{}
	claimed, err := NewWorker(store, reportOnlyRunner{t}, "worker", time.Minute).Process(context.Background(), "job")
	if !claimed || err != nil {
		t.Fatalf("claim=%v err=%v", claimed, err)
	}
	if store.completed.Content != "恢复报告" || store.completed.ToolCallCount != 0 {
		t.Fatalf("missing regenerated report: %+v", store.completed)
	}
}

type admissionGate struct {
	ready   chan struct{}
	release chan struct{}
}

func (g admissionGate) AcquireExecution(ctx context.Context) (context.Context, func(), error) {
	close(g.ready)
	select {
	case <-g.release:
		return ctx, func() {}, nil
	case <-ctx.Done():
		return ctx, nil, ctx.Err()
	}
}

type claimCountingStore struct {
	Store
	claims atomic.Int32
}

func (s *claimCountingStore) ClaimJob(context.Context, string, string, time.Duration) (Job, bool, error) {
	s.claims.Add(1)
	return Job{}, false, nil
}

func TestInspectionWaitsForEngineAdmissionBeforeClaiming(t *testing.T) {
	store := &claimCountingStore{}
	gate := admissionGate{ready: make(chan struct{}), release: make(chan struct{})}
	worker := NewWorker(store, timeoutRunner{t}, "worker", time.Minute, gate)
	done := make(chan error, 1)
	go func() {
		_, err := worker.Process(context.Background(), "job")
		done <- err
	}()
	<-gate.ready
	if claims := store.claims.Load(); claims != 0 {
		t.Fatalf("claimed %d jobs while queued for Engine capacity", claims)
	}
	close(gate.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if claims := store.claims.Load(); claims != 1 {
		t.Fatalf("claims after admission = %d, want 1", claims)
	}
}

func TestPreviousReportUsesItsOwnEvidence(t *testing.T) {
	previous := ExecutionResult{ReportAttempt: 1, Content: "partial", Unchecked: []string{"logs"}, ExecutionIDs: []string{"first"}, EvidenceIDs: []string{"ev1"}, TotalTokens: 50}
	current := ExecutionResult{ExecutionIDs: []string{"second"}, EvidenceIDs: []string{"ev2"}, TotalTokens: 12}
	if got := mergeExecutionAttempt(previous, current, false); got.Content != "" || got.ReportAttempt != 0 || got.EvidenceIDs[0] != "ev2" {
		t.Fatal(got)
	}
	current.AllowPreviousReport = true
	if got := mergeExecutionAttempt(previous, current, false); got.ReportAttempt != 1 || got.TotalTokens != 62 || got.ExecutionIDs[0] != "first" || got.EvidenceIDs[0] != "ev1" || got.Unchecked[0] != "logs" {
		t.Fatal(got)
	}
}

func TestMergeExecutionAttemptPreservesAccumulatedRunState(t *testing.T) {
	previous := ExecutionResult{
		Content:     "首轮发现数据库连接拥塞。",
		ResultLevel: ResultWarning,

		ToolCallCount: 3,
		TotalTokens:   120,
		ExecutionIDs:  []string{"execution-1"},
		EvidenceIDs:   []string{"evidence-1"},
	}
	current := ExecutionResult{
		Content:       "重试检查恢复正常。",
		ResultLevel:   ResultInfo,
		ToolCallCount: 2,
		TotalTokens:   80,
		ExecutionIDs:  []string{"execution-2"},
		EvidenceIDs:   []string{"evidence-2"},
	}

	recovered := mergeExecutionAttempt(previous, current, true)
	if recovered.Content != current.Content || recovered.ResultLevel != ResultInfo || recovered.TotalTokens != 200 {
		t.Fatal(recovered)
	}
	merged := mergeExecutionAttempt(previous, current, false)
	if merged.Content != current.Content {
		t.Fatalf("merged report = %q", merged.Content)
	}
	if merged.ResultLevel != ResultWarning {
		t.Fatalf("merged notification state = %+v", merged)
	}
	if merged.ToolCallCount != 5 || merged.TotalTokens != 200 || len(merged.ExecutionIDs) != 1 || len(merged.EvidenceIDs) != 1 {
		t.Fatalf("merged execution totals and references = %+v", merged)
	}
}

func TestRemainingRunBudget(t *testing.T) {
	task := Task{MaxToolCalls: 10, MaxTokens: 5000}
	if err := remainingBudget(&task, Run{ToolCallCount: 4, TotalTokens: 1200}); err != nil || task.MaxToolCalls != 6 || task.MaxTokens != 3800 {
		t.Fatalf("remaining budget %+v: %v", task, err)
	}
	for _, run := range []Run{{ToolCallCount: 6}, {TotalTokens: 3801}} {
		next := task
		if remainingBudget(&next, run) != errBudgetExhausted {
			t.Fatal("exhausted run fell back to defaults")
		}
	}
}

type completionRetryStore struct {
	completedTargetsStore
	writes int
}

func (s *completionRetryStore) CompleteRun(_ context.Context, _ Job, result ExecutionResult, runErr error) error {
	s.writes++
	if s.writes == 1 {
		return &pgconn.PgError{Code: "40001"}
	}
	s.completed = result
	return runErr
}

type countingRunner struct{ calls int }

func (r *countingRunner) Run(context.Context, Run, Task, []string) (ExecutionResult, error) {
	r.calls++
	return ExecutionResult{Content: "保留本次报告"}, nil
}
func TestCompletionRetryDoesNotRepeatModel(t *testing.T) {
	s := &completionRetryStore{}
	runner := &countingRunner{}
	ok, err := NewWorker(s, runner, "worker", time.Minute).Process(t.Context(), "job")
	if err != nil || !ok || runner.calls != 1 || s.writes != 2 || s.completed.Content != "保留本次报告" {
		t.Fatalf("retry repeated work: %+v %v %v", s, runner, err)
	}
}
