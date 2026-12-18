package taskqueue

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"
)

type NATS struct {
	nc             *nats.Conn
	js             nats.JetStreamContext
	prefix, stream string
	mu             sync.Mutex
	subs           map[string]*nats.Subscription
	next           atomic.Uint64
}

func NewNATS(url, prefix string) (*NATS, error) {
	nc, err := nats.Connect(url, nats.Name("opsseek-tasks"), nats.Timeout(5*time.Second))
	if err != nil {
		return nil, err
	}
	js, err := nc.JetStream()
	if err != nil {
		nc.Close()
		return nil, err
	}
	q := &NATS{nc: nc, js: js, prefix: prefix + ".tasks.", stream: strings.ToUpper(strings.ReplaceAll(prefix, "-", "_")) + "_TASKS", subs: map[string]*nats.Subscription{}}
	// One unacknowledged reference per subject coalesces reconciliation publishes,
	// including during execution. Ack removes it and allows a later business turn.
	_, err = js.AddStream(&nats.StreamConfig{Name: q.stream, Subjects: []string{q.prefix + ">"}, Storage: nats.FileStorage, Retention: nats.WorkQueuePolicy, Discard: nats.DiscardNew, DiscardNewPerSubject: true, MaxMsgsPerSubject: 1, MaxMsgs: 100000})
	if err != nil {
		nc.Close()
		return nil, err
	}
	return q, nil
}
func (q *NATS) Close()                          { q.nc.Close() }
func (q *NATS) Healthy(c context.Context) error { return q.nc.FlushWithContext(c) }
func (q *NATS) Publish(c context.Context, t Task) error {
	if !t.valid() {
		return errors.New("invalid task reference")
	}
	raw, _ := json.Marshal(t)
	_, err := q.js.Publish(q.prefix+t.Kind+"."+hex.EncodeToString([]byte(t.ID)), raw, nats.Context(c))
	var apiErr *nats.APIError
	// JSStreamMaxMsgsPerSubject is returned only for a reference already pending.
	if errors.As(err, &apiErr) && apiErr.ErrorCode == 10077 && apiErr.Description == "maximum messages per subject exceeded" {
		return nil
	}
	if errors.As(err, &apiErr) && apiErr.Description == "maximum messages exceeded" {
		return ErrFull
	}
	return err
}
func (q *NATS) subscription(kind string) (*nats.Subscription, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if s := q.subs[kind]; s != nil {
		return s, nil
	}
	s, err := q.js.PullSubscribe(q.prefix+kind+".*", strings.ToLower(q.stream)+"-"+kind, nats.BindStream(q.stream), nats.ManualAck(), nats.AckExplicit(), nats.AckWait(Lease), nats.MaxAckPending(4096))
	if err == nil {
		q.subs[kind] = s
	}
	return s, err
}
func (q *NATS) Receive(c context.Context, kinds []string) (*Delivery, error) {
	if len(kinds) == 0 {
		return nil, nil
	}
	start := int(q.next.Add(1) % uint64(len(kinds)))
	for i := range kinds {
		s, err := q.subscription(kinds[(start+i)%len(kinds)])
		if err != nil {
			return nil, err
		}
		fetchCtx, stop := context.WithTimeout(c, 50*time.Millisecond)
		msgs, err := s.Fetch(1, nats.Context(fetchCtx))
		stop()
		if errors.Is(err, nats.ErrTimeout) || errors.Is(err, context.DeadlineExceeded) {
			continue
		}
		if err != nil {
			return nil, err
		}
		m := msgs[0]
		var t Task
		if err = json.Unmarshal(m.Data, &t); err != nil || !t.valid() {
			_ = m.Term()
			return nil, fmt.Errorf("invalid queued task")
		}
		return &Delivery{Task: t, Ack: func(c context.Context) error { return m.AckSync(nats.Context(c)) }, Retry: func(c context.Context) error { return m.NakWithDelay(2*time.Second, nats.Context(c)) }, Renew: func(c context.Context) error { return m.InProgress(nats.Context(c)) }}, nil
	}
	return nil, nil
}
