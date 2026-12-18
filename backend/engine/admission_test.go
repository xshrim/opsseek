package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestExecutionAdmissionQueuesFIFOAndTransfersPermits(t *testing.T) {
	a := newExecutionAdmission(1)
	if err := a.acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	order := make(chan int, 2)
	var wg sync.WaitGroup
	for _, value := range []int{1, 2} {
		wg.Add(1)
		go func(value int) {
			defer wg.Done()
			if err := a.acquire(context.Background()); err != nil {
				t.Errorf("acquire %d: %v", value, err)
				return
			}
			order <- value
			a.release()
		}(value)
		deadline := time.Now().Add(time.Second)
		for {
			a.mu.Lock()
			queued := len(a.queue)
			a.mu.Unlock()
			if queued >= value {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("waiter did not join admission queue")
			}
			time.Sleep(time.Millisecond)
		}
	}
	a.release()
	wg.Wait()
	close(order)
	got := []int{}
	for value := range order {
		got = append(got, value)
	}
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("execution order = %v, want [1 2]", got)
	}
}

func TestExecutionAdmissionCancellationRemovesWaiter(t *testing.T) {
	a := newExecutionAdmission(1)
	if err := a.acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	canceled := make(chan error, 1)
	go func() { canceled <- a.acquire(ctx) }()
	cancel()
	if err := <-canceled; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled acquire = %v", err)
	}
	a.release()
	if err := a.acquire(context.Background()); err != nil {
		t.Fatal("capacity was not returned after cancellation:", err)
	}
	a.release()
}

func TestRuntimeAdmissionWaitDoesNotConsumeExecutionTimeout(t *testing.T) {
	runtime := New(fakeRunner{run: func(ctx context.Context, _ Request) (Result, error) {
		return Result{Status: StatusSucceeded}, nil
	}}).WithMaxConcurrency(1)
	_, release, err := runtime.AcquireExecution(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	started := make(chan error, 1)
	go func() {
		_, err := runtime.Execute(context.Background(), Request{ScopeID: "scope", Budget: Budget{Timeout: 40 * time.Millisecond}, Task: "queued"})
		started <- err
	}()
	time.Sleep(80 * time.Millisecond)
	release()
	if err := <-started; err != nil {
		t.Fatalf("execution after queue wait failed: %v", err)
	}
}

func TestRuntimeDoesNotReuseAnotherRuntimePermit(t *testing.T) {
	first := New(fakeRunner{run: func(ctx context.Context, _ Request) (Result, error) {
		return Result{Status: StatusSucceeded}, nil
	}}).WithMaxConcurrency(1)
	secondStarted := make(chan struct{}, 2)
	secondRelease := make(chan struct{})
	second := New(fakeRunner{run: func(ctx context.Context, _ Request) (Result, error) {
		secondStarted <- struct{}{}
		<-secondRelease
		return Result{Status: StatusSucceeded}, nil
	}}).WithMaxConcurrency(1)
	ctx, release, err := first.AcquireExecution(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	go func() { _, _ = second.Execute(ctx, Request{ScopeID: "scope", Task: "second-1"}) }()
	select {
	case <-secondStarted:
	case <-time.After(time.Second):
		t.Fatal("second runtime did not start")
	}
	go func() { _, _ = second.Execute(context.Background(), Request{ScopeID: "scope", Task: "second-2"}) }()
	select {
	case <-secondStarted:
		t.Fatal("second runtime exceeded its own concurrency limit")
	case <-time.After(20 * time.Millisecond):
	}
	close(secondRelease)
}

func TestExecutionAdmissionRejectsQueueOverflow(t *testing.T) {
	a := newExecutionAdmission(1)
	if err := a.acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range maxQueuedExecutions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := a.acquire(context.Background()); err != nil {
				t.Errorf("queued acquire: %v", err)
				return
			}
			a.release()
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		a.mu.Lock()
		queued := len(a.queue)
		a.mu.Unlock()
		if queued == maxQueuedExecutions {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("queued %d waiters, want %d", queued, maxQueuedExecutions)
		}
		time.Sleep(time.Millisecond)
	}
	if err := a.acquire(context.Background()); !errors.Is(err, ErrExecutionQueueFull) {
		t.Fatalf("overflow acquire = %v, want queue full", err)
	}
	a.release()
	wg.Wait()
}

func TestRuntimeReusesPermitForCompleteTree(t *testing.T) {
	runtime := New(fakeRunner{}).WithMaxConcurrency(1)
	parent, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	ctx, release, err := runtime.AcquireExecution(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, childRelease, err := runtime.AcquireExecution(ctx)
	if err != nil {
		t.Fatal(err)
	}
	childRelease()
	runtime.admission.mu.Lock()
	active := runtime.admission.active
	runtime.admission.mu.Unlock()
	if active != 1 {
		t.Fatalf("active tree slots = %d", active)
	}
	stopped := errors.New("worker stopped")
	cancel(stopped)
	if !errors.Is(context.Cause(ctx), stopped) {
		t.Fatal(context.Cause(ctx))
	}
	release()
	release()
	runtime.admission.mu.Lock()
	defer runtime.admission.mu.Unlock()
	if runtime.admission.active != 0 {
		t.Fatal("permit not released exactly once")
	}
}
