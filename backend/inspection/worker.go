package inspection

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Runner turns a frozen task snapshot into a report. It receives only the
// authorized targets resolved for this run.
type Runner interface {
	Run(context.Context, Run, Task, []string) (ExecutionResult, error)
}

type Worker struct {
	store  Store
	runner Runner
	owner  string
	lease  time.Duration
}

func NewWorker(store Store, runner Runner, owner string, lease time.Duration) *Worker {
	if lease <= 0 {
		lease = 45 * time.Second
	}
	return &Worker{store: store, runner: runner, owner: owner, lease: lease}
}

// RunOnce claims one durable run. The worker saves generated content before it
// reports an execution error, preserving partial evidence for failed runs.
func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	if w == nil || w.store == nil || w.runner == nil {
		return false, errors.New("inspection worker dependencies are unavailable")
	}
	job, claimed, err := w.store.ClaimJob(ctx, w.owner, w.lease)
	if err != nil || !claimed {
		return claimed, err
	}
	runErr := w.run(ctx, job)
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return true, w.store.FinishJob(finishCtx, job.ID, w.owner, runErr)
}

func (w *Worker) run(ctx context.Context, job Job) error {
	run, task, targets, err := w.store.GetRun(ctx, job.RunID)
	if err != nil {
		return err
	}
	if err := w.store.StartRun(ctx, run.ID); err != nil {
		return err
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
				ok, heartbeatErr := w.store.Heartbeat(heartbeatCtx, job.ID, w.owner, w.lease)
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
	saveCtx, saveCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer saveCancel()
	if saveErr := w.store.CompleteRun(saveCtx, run.ID, job.ID, w.owner, result, runErr); saveErr != nil {
		return saveErr
	}
	return runErr
}

func minDuration(left, right time.Duration) time.Duration {
	if left < right {
		return left
	}
	return right
}
