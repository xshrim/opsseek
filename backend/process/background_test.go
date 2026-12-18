package process

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

func testBackground() *background {
	return newBackground(slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestBackgroundWaitsForFirstSuccessfulCycle(t *testing.T) {
	b := testBackground()
	b.states["queue-monitor"] = loopState{Running: true, LastCompleted: time.Now()}
	b.limits["queue-monitor"] = time.Minute
	if b.check(context.Background()) == nil {
		t.Fatal("uninitialized loop reported ready")
	}
}

func TestBackgroundFirstLongInspectionCanBeReady(t *testing.T) {
	b := testBackground()
	b.states["inspection"] = loopState{Running: true, Busy: true, LastStarted: time.Now()}
	b.limits["inspection"] = time.Hour
	if err := b.check(context.Background()); err != nil {
		t.Fatalf("healthy first task must not hold readiness until its report finishes: %v", err)
	}
}

func TestBackgroundLoopsIndependentAndStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := testBackground()
	busy := make(chan struct{})
	notified := make(chan struct{}, 1)
	b.start(ctx, "inspection", time.Millisecond, time.Second, true, func(ctx context.Context) (bool, error) { close(busy); <-ctx.Done(); return true, ctx.Err() })
	<-busy
	b.start(ctx, "notification", time.Millisecond, time.Second, true, func(context.Context) (bool, error) {
		select {
		case notified <- struct{}{}:
		default:
		}
		return false, nil
	})
	select {
	case <-notified:
	case <-time.After(time.Second):
		t.Fatal("notification blocked by inspection")
	}
	cancel()
	waitCtx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := b.wait(waitCtx); err != nil {
		t.Fatal(err)
	}
	for name, state := range b.snapshot() {
		if state.Running || state.Busy {
			t.Fatalf("%s still running: %+v", name, state)
		}
	}
	if b.check(context.Background()) == nil {
		t.Fatal("stopped modules reported ready")
	}
}

func TestBackgroundFailureRecoveryAndStaleness(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := testBackground()
	var calls atomic.Int32
	var recovered atomic.Bool
	b.start(ctx, "scheduler", 5*time.Millisecond, time.Second, false, func(context.Context) (bool, error) {
		calls.Add(1)
		if !recovered.Load() {
			return false, errors.New("temporary failure")
		}
		return false, nil
	})
	deadline := time.Now().Add(time.Second)
	for !b.snapshot()["scheduler"].Failed && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if b.check(context.Background()) == nil {
		t.Fatal("failure reported ready")
	}
	recovered.Store(true)
	for (b.snapshot()["scheduler"].Failed || b.snapshot()["scheduler"].LastSuccess.IsZero()) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if err := b.check(context.Background()); err != nil {
		t.Fatal(err)
	}
	cancel()
	waitCtx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := b.wait(waitCtx); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	state := b.states["scheduler"]
	state.Running = true
	state.LastCompleted = time.Now().Add(-time.Hour)
	b.states["scheduler"] = state
	b.mu.Unlock()
	if b.check(context.Background()) == nil {
		t.Fatal("stale scheduler reported ready")
	}
}

func TestBackgroundShutdownDeadline(t *testing.T) {
	b := testBackground()
	release := make(chan struct{})
	runCtx, stopRun := context.WithCancel(context.Background())
	b.start(runCtx, "stuck", time.Millisecond, time.Hour, false, func(context.Context) (bool, error) { <-release; return false, nil })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if b.wait(ctx) == nil {
		t.Fatal("shutdown ignored deadline")
	}
	// Release the test loop with cancellation so no goroutine survives this test.
	stopRun()
	close(release)
	waitCtx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := b.wait(waitCtx); err != nil {
		t.Fatal(err)
	}
}

func TestBackgroundWorkerCanWaitForAdmissionWithoutOuterTimeout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := testBackground()
	started := make(chan struct{})
	b.start(ctx, "inspection", time.Millisecond, 0, true, func(ctx context.Context) (bool, error) {
		if _, deadline := ctx.Deadline(); deadline {
			t.Error("admission wait inherited an outer execution deadline")
		}
		close(started)
		<-ctx.Done()
		return false, ctx.Err()
	})
	<-started
	b.mu.Lock()
	state := b.states["inspection"]
	state.LastStarted = time.Now().Add(-24 * time.Hour)
	b.states["inspection"] = state
	b.mu.Unlock()
	if err := b.check(context.Background()); err != nil {
		t.Fatalf("waiting for shared admission must not mark worker overdue: %v", err)
	}
	cancel()
	waitCtx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := b.wait(waitCtx); err != nil {
		t.Fatal(err)
	}
}
