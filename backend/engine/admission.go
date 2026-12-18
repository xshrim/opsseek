package engine

import (
	"context"
	"errors"
	"sync"
)

var ErrWorkerStopped = errors.New("execution worker stopped")

var ErrExecutionQueueFull = errors.New("Engine execution queue is full")

const maxQueuedExecutions = 1024

type admissionContextKey struct{}

type admissionPermit struct{ runtime *Runtime }

type admissionWaiter struct {
	ready   chan struct{}
	granted bool
}

type executionAdmission struct {
	mu       sync.Mutex
	capacity int
	active   int
	queue    []*admissionWaiter
}

func newExecutionAdmission(capacity int) *executionAdmission {
	if capacity < 1 {
		capacity = 1
	}
	return &executionAdmission{capacity: capacity}
}

func (a *executionAdmission) acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	a.mu.Lock()
	if a.active < a.capacity && len(a.queue) == 0 {
		a.active++
		a.mu.Unlock()
		return nil
	}
	if len(a.queue) >= maxQueuedExecutions {
		a.mu.Unlock()
		return ErrExecutionQueueFull
	}
	waiter := &admissionWaiter{ready: make(chan struct{})}
	a.queue = append(a.queue, waiter)
	a.mu.Unlock()

	select {
	case <-waiter.ready:
		if err := ctx.Err(); err != nil {
			a.release()
			return err
		}
		return nil
	case <-ctx.Done():
		a.mu.Lock()
		if waiter.granted {
			a.mu.Unlock()
			a.release()
			return ctx.Err()
		}
		for i, queued := range a.queue {
			if queued == waiter {
				a.queue = append(a.queue[:i], a.queue[i+1:]...)
				break
			}
		}
		a.mu.Unlock()
		return ctx.Err()
	}
}

func (a *executionAdmission) release() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.queue) > 0 {
		waiter := a.queue[0]
		a.queue = a.queue[1:]
		waiter.granted = true
		close(waiter.ready)
		return
	}
	a.active--
}

func (r *Runtime) AcquireExecution(ctx context.Context) (context.Context, func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if permit, ok := ctx.Value(admissionContextKey{}).(admissionPermit); ok && permit.runtime == r {
		return ctx, func() {}, nil
	}
	admission := r.ensureAdmission()
	if err := admission.acquire(ctx); err != nil {
		return ctx, nil, err
	}
	var once sync.Once
	ctx = context.WithValue(ctx, admissionContextKey{}, admissionPermit{runtime: r})
	return ctx, func() { once.Do(admission.release) }, nil
}
