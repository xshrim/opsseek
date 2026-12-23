package inspection

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"opsseek/backend/engine"
	"opsseek/backend/observability"
)

type Checkpoint func(context.Context, ExecutionResult) error

// Runner turns a frozen task snapshot into a report. It receives only the
// authorized targets resolved for this run.
type Runner interface {
	Run(context.Context, Run, Task, []string, Checkpoint) (ExecutionResult, error)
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
		attribute.String("opsseek.inspection.run_id", id))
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
	return true, w.store.CompleteRun(finishCtx, job, result, runErr)
}

func (w *Worker) run(ctx context.Context, job Job) (ExecutionResult, error) {
	if job.Attempt > job.MaxAttempts {
		return ExecutionResult{}, errors.New("inspection retry budget exhausted after lease expiration")
	}
	run, task, targets, err := w.store.GetRun(ctx, job.RunID)
	if err != nil {
		return ExecutionResult{}, err
	}
	if err := w.store.StartRun(ctx, job); err != nil {
		return ExecutionResult{}, err
	}
	completed := make(map[string]struct{}, len(run.TargetStates))
	for _, target := range run.TargetStates {
		if target.Status == "succeeded" {
			completed[target.ResourceID] = struct{}{}
		}
	}
	remaining := make([]string, 0, len(targets))
	for _, targetID := range targets {
		if _, done := completed[targetID]; !done {
			remaining = append(remaining, targetID)
		}
	}
	run.Attempt = job.Attempt
	ctx, cancel := context.WithTimeout(ctx, task.Timeout)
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
				heartbeatCtx, heartbeatCancel := context.WithTimeout(ctx, minDuration(heartbeatInterval, 5*time.Second))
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

	result, runErr := w.runner.Run(ctx, run, task, remaining, func(ctx context.Context, batch ExecutionResult) error {
		return w.store.Checkpoint(ctx, job, batch)
	})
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
	return result, runErr
}

func minDuration(left, right time.Duration) time.Duration {
	if left < right {
		return left
	}
	return right
}
