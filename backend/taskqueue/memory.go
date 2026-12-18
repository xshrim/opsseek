package taskqueue

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"time"
)

type memoryEntry struct {
	task  Task
	token string
	until time.Time
}
type Memory struct {
	mu      sync.Mutex
	entries []*memoryEntry
}

func NewMemory() *Memory                          { return &Memory{} }
func (*Memory) Close()                            {}
func (*Memory) Healthy(ctx context.Context) error { return ctx.Err() }
func (q *Memory) Publish(ctx context.Context, t Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !t.valid() {
		return errors.New("invalid task reference")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, e := range q.entries {
		if e.task == t {
			return nil
		}
	}
	if len(q.entries) >= 4096 {
		return ErrFull
	}
	q.entries = append(q.entries, &memoryEntry{task: t})
	return nil
}
func (q *Memory) Receive(ctx context.Context, kinds []string) (*Delivery, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, e := range q.entries {
		allowed := false
		for _, k := range kinds {
			if k == e.task.Kind {
				allowed = true
				break
			}
		}
		if !allowed || time.Now().Before(e.until) {
			continue
		}
		token := rand.Text()
		e.token = token
		e.until = time.Now().Add(Lease)
		update := func(ctx context.Context, action string) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			q.mu.Lock()
			defer q.mu.Unlock()
			if e.token != token || !time.Now().Before(e.until) {
				return ErrLeaseLost
			}
			switch action {
			case "ack":
				for i, v := range q.entries {
					if v == e {
						q.entries = append(q.entries[:i], q.entries[i+1:]...)
						break
					}
				}
				e.token = ""
			case "retry":
				e.token = ""
				e.until = time.Now().Add(2 * time.Second)
			default:
				e.until = time.Now().Add(Lease)
			}
			return nil
		}
		return &Delivery{Task: e.task, Ack: func(c context.Context) error { return update(c, "ack") }, Retry: func(c context.Context) error { return update(c, "retry") }, Renew: func(c context.Context) error { return update(c, "renew") }}, nil
	}
	return nil, nil
}
