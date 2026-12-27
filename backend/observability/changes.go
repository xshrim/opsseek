package observability

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// One LISTEN connection per active server, never one pool slot per browser.
// Notifications coalesce. On reconnect every subscriber rereads its own scope.
type changeFeed struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	subs   map[chan struct{}]subscription
}
type subscription struct {
	scopes map[string]bool
	detail bool
}

func (q *Query) Subscribe(scopeIDs []string, detail bool) (<-chan struct{}, func()) {
	scopes := make(map[string]bool, len(scopeIDs))
	for _, id := range scopeIDs {
		scopes[id] = true
	}
	f := &q.changes
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.subs) == 0 {
		ctx, cancel := context.WithCancel(context.Background())
		f.cancel = cancel
		f.subs = make(map[chan struct{}]subscription)
		go f.listen(ctx, q.pool.Config().ConnConfig)
	}
	ch := make(chan struct{}, 1)
	f.subs[ch] = subscription{scopes, detail}
	return ch, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.subs, ch)
		if len(f.subs) == 0 {
			f.cancel()
		}
	}
}
func (f *changeFeed) signal(payload string) {
	kind, scope, _ := strings.Cut(payload, ":")
	f.mu.Lock()
	defer f.mu.Unlock()
	for ch, s := range f.subs {
		if kind == "steps" && !s.detail || scope != "" && !s.scopes[scope] {
			continue
		}
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
func (f *changeFeed) listen(ctx context.Context, cfg *pgx.ConnConfig) {
	for ctx.Err() == nil {
		conn, err := pgx.ConnectConfig(ctx, cfg)
		if err == nil {
			_, err = conn.Exec(ctx, "LISTEN opsseek_observation")
			if err == nil {
				f.signal("")
			}
			for err == nil {
				notification, waitErr := conn.WaitForNotification(ctx)
				if waitErr != nil {
					break
				}
				f.signal(notification.Payload)
			}
			_ = conn.Close(context.Background())
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
