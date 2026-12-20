package process

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"opsseek/backend/engine"
	"opsseek/backend/taskqueue"
)

func testExecutionReplicas(t *testing.T, first, second taskqueue.Queue) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < 6; i++ {
		if err := first.Publish(ctx, taskqueue.Task{Kind: "diagnosis", ID: fmt.Sprintf("session-%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	var active, maximum atomic.Int32
	started, finished := make(chan struct{}, 6), make(chan struct{}, 6)
	release := make(chan struct{})
	for _, q := range []taskqueue.Queue{first, second} {
		runtime := engine.New(nil).WithMaxConcurrency(2)
		// Separate loop registries reflect independently running replicas.
		b := testBackground()
		t.Cleanup(func() {
			cancel()
			waitCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			if err := b.wait(waitCtx); err != nil {
				t.Error(err)
			}
		})
		startExecutionConsumers(ctx, b, q, runtime, 2, time.Millisecond, []string{"diagnosis"}, func(c context.Context, _ taskqueue.Task) error {
			_, childRelease, err := runtime.AcquireExecution(c)
			if err != nil {
				return err
			}
			defer childRelease()
			count := active.Add(1)
			defer active.Add(-1)
			for old := maximum.Load(); count > old; old = maximum.Load() {
				if maximum.CompareAndSwap(old, count) {
					break
				}
			}
			started <- struct{}{}
			select {
			case <-release:
				finished <- struct{}{}
				return nil
			case <-c.Done():
				return c.Err()
			}
		})
	}
	for range 4 {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("replicas did not fill their independent slots")
		}
	}
	select {
	case <-started:
		t.Fatal("replicas exceeded per-process limits")
	case <-time.After(40 * time.Millisecond):
	}
	close(release)
	for range 6 {
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Fatal("queued execution did not finish")
		}
	}
	if maximum.Load() != 4 {
		t.Fatalf("combined capacity=%d want=4", maximum.Load())
	}
}

func TestDispatchSharesOneRuntimePermitThroughHandler(t *testing.T) {
	q := taskqueue.NewMemory()
	testExecutionReplicas(t, q, q)
}

func TestIdleExecutionConsumersDoNotReserveRuntimeSlots(t *testing.T) {
	q := taskqueue.NewMemory()
	runtime := engine.New(nil).WithMaxConcurrency(1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := testBackground()
	startExecutionConsumers(ctx, b, q, runtime, 1, time.Millisecond, []string{"diagnosis"}, func(context.Context, taskqueue.Task) error {
		return nil
	})
	waitCtx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	acquired, release, err := runtime.AcquireExecution(waitCtx)
	if err != nil {
		t.Fatalf("idle consumer reserved execution slot: %v", err)
	}
	release()
	if acquired == nil {
		t.Fatal("AcquireExecution returned a nil context")
	}
	cancel()
	if err := b.wait(waitCtx); err != nil {
		t.Fatal(err)
	}
}

func TestDispatchInterruptionIsRecoverable(t *testing.T) {
	q := taskqueue.NewMemory()
	ctx, cancel := context.WithCancel(context.Background())
	if err := q.Publish(ctx, taskqueue.Task{Kind: "diagnosis", ID: "interrupted"}); err != nil {
		t.Fatal(err)
	}
	_, err := dispatchOnce(ctx, q, []string{"diagnosis"}, engine.New(nil), func(c context.Context, _ taskqueue.Task) error {
		cancel()
		<-c.Done()
		if context.Cause(c) != engine.ErrWorkerStopped {
			t.Errorf("interruption cause=%v", context.Cause(c))
		}
		return context.Cause(c)
	})
	if err == nil {
		t.Fatal("interruption was acknowledged as success")
	}
	if d, err := q.Receive(context.Background(), []string{"diagnosis"}); err != nil || d != nil {
		t.Fatalf("active delivery lost its recovery lease %v %v", d, err)
	}
}
