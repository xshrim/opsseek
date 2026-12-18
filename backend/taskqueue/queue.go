// Package taskqueue transports durable business references. Business stores own
// execution state and retry policy. Delivery leases only protect transport.
package taskqueue

import (
	"context"
	"errors"
	"time"
	"unicode"
)

const Lease = 60 * time.Second

var ErrFull = errors.New("task queue is full")
var ErrLeaseLost = errors.New("task delivery lease lost")

type Task struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

func (t Task) valid() bool {
	if t.Kind == "" || t.ID == "" || len(t.ID) > 256 {
		return false
	}
	for _, s := range []string{t.Kind, t.ID} {
		for _, r := range s {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' {
				return false
			}
		}
	}
	return true
}

type Delivery struct {
	Task  Task
	Ack   func(context.Context) error
	Retry func(context.Context) error
	Renew func(context.Context) error
}

type Queue interface {
	Publish(context.Context, Task) error
	Receive(context.Context, []string) (*Delivery, error)
	Healthy(context.Context) error
	Close()
}

// Handle keeps the delivery alive while a business handler runs. A failed
// handler returns its reference for transport retry without changing the
// business attempt budget. Cancellation leaves recovery to the delivery lease.
func Handle(ctx context.Context, d *Delivery, handler func(context.Context, Task) error) error {
	return handle(ctx, d, handler, Lease/3)
}

func handle(ctx context.Context, d *Delivery, handler func(context.Context, Task) error, renewInterval time.Duration) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stopRenew := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(renewInterval)
		defer tick.Stop()
		for {
			select {
			case <-stopRenew:
				return
			case <-ctx.Done():
				return
			case <-tick.C:
				c, stop := context.WithTimeout(ctx, 5*time.Second)
				err := d.Renew(c)
				stop()
				if err != nil {
					cancel(err)
					return
				}
			}
		}
	}()
	err := handler(ctx, d.Task)
	close(stopRenew)
	<-done
	if cause := context.Cause(ctx); cause != nil {
		return errors.Join(err, cause)
	}
	c, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if err != nil {
		return errors.Join(err, d.Retry(c))
	}
	return d.Ack(c)
}
