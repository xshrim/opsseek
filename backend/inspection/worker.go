package inspection

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel/attribute"
	"opsseek/backend/engine"
	"opsseek/backend/observability"
)

// Runner turns a frozen task snapshot into a report. It receives only the
// authorized targets resolved for this run.
type Runner interface {
	Run(context.Context, Run, Task, []string) (ExecutionResult, error)
}

type Worker struct {
	store     Store
	runner    Runner
	owner     string
	lease     time.Duration
	admission engine.ExecutionAdmission
}

func NewWorker(store Store, runner Runner, owner string, lease time.Duration, admission ...engine.ExecutionAdmission) *Worker {
	if lease <= 0 {
		lease = 45 * time.Second
	}
	var scheduler engine.ExecutionAdmission
	if len(admission) > 0 {
		scheduler = admission[0]
	}
	return &Worker{store: store, runner: runner, owner: owner, lease: lease, admission: scheduler}
}

// Process claims the exact durable run identified by a queue delivery. The worker saves generated content before it
// reports an execution error, preserving partial evidence for failed runs.
func (w *Worker) Process(ctx context.Context, id string) (claimedResult bool, err error) {
	if w == nil || w.store == nil || w.runner == nil {
		return false, errors.New("inspection worker dependencies are unavailable")
	}
	traceCtx, executionTrace := observability.StartExecution(ctx, "inspection",
		attribute.String("opsseek.inspection.job_id", id))
	defer func() { executionTrace.End(err) }()
	ctx = traceCtx
	permitCtx := ctx
	release := func() {}
	if admission := w.admission; admission != nil {
		var err error
		permitCtx, release, err = admission.AcquireExecution(ctx)
		if err != nil {
			return false, err
		}
	}
	defer release()
	job, claimed, err := w.store.ClaimJob(permitCtx, id, w.owner, w.lease)
	if err != nil || !claimed {
		return claimed, err
	}
	result, runErr := w.run(permitCtx, job)
	if errors.Is(context.Cause(permitCtx), engine.ErrWorkerStopped) {
		return true, engine.ErrWorkerStopped
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(permitCtx), 10*time.Second)
	defer cancel()
	// The job lease and attempt fence an ambiguous commit. Never repeat the
	// model call to recover a transient write error.
	for n := 0; ; n++ {
		err = w.store.CompleteRun(finishCtx, job, result, runErr)
		var dbErr *pgconn.PgError
		transient := pgconn.SafeToRetry(err) || errors.As(err, &dbErr) && (dbErr.Code == "40001" || dbErr.Code == "40P01" || dbErr.Code == "55P03")
		if !transient || n == 2 {
			return true, err
		}
		select {
		case <-finishCtx.Done():
			return true, finishCtx.Err()
		case <-time.After((100 * time.Millisecond) << n):
		}
	}
}

func (w *Worker) run(ctx context.Context, job Job) (ExecutionResult, error) {
	run, task, targets, err := w.store.GetRun(ctx, job.RunID)
	if err != nil {
		return ExecutionResult{}, err
	}
	if err := w.store.StartRun(ctx, job); err != nil {
		return ExecutionResult{}, err
	}
	run.Attempt = job.Attempt
	if err := remainingBudget(&task, run); err != nil {
		return ExecutionResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, task.Timeout())
	defer cancel()
	stop := make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(stop) })
	leaseLost := make(chan struct{})
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		heartbeatInterval := w.lease / 3
		if heartbeatInterval < time.Millisecond {
			heartbeatInterval = time.Millisecond
		}
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				heartbeatCtx, heartbeatCancel := context.WithTimeout(ctx, min(heartbeatInterval, 5*time.Second))
				ok, heartbeatErr := w.store.Heartbeat(heartbeatCtx, job, w.lease)
				heartbeatCancel()
				if heartbeatErr != nil || !ok {
					cancel()
					close(leaseLost)
					return
				}
			}
		}
	}()

	result, runErr := w.runner.Run(ctx, run, task, targets)
	once.Do(func() { close(stop) })
	<-heartbeatDone
	if ctx.Err() != nil {
		select {
		case <-leaseLost:
			runErr = fmt.Errorf("inspection job lease lost")
		default:
			if runErr == nil {
				runErr = ctx.Err()
			}
		}
	}
	// CompleteRun validates the report before deciding whether to retry.
	// The last token may still produce a complete, successful report.
	if task.MaxTokens > 0 && result.TotalTokens >= task.MaxTokens || task.MaxToolCalls > 0 && result.ToolCallCount >= task.MaxToolCalls {
		result.BudgetExhausted = true
	}
	return result, runErr
}

var errBudgetExhausted = errors.New("巡检运行的工具或 Token 预算已用尽")

// A retry rechecks all authorized candidates with the remaining run budget.
// The timeout still bounds each individual attempt.
func remainingBudget(task *Task, run Run) error {
	budget := engine.Budget{MaxTokens: task.MaxTokens, MaxToolCalls: task.MaxToolCalls}
	remaining, ok := budget.Remaining(engine.ExecutionTotals{TotalTokens: run.TotalTokens, ToolCallCount: run.ToolCallCount})
	if !ok {
		return errBudgetExhausted
	}
	task.MaxTokens, task.MaxToolCalls = remaining.MaxTokens, remaining.MaxToolCalls
	return nil
}
