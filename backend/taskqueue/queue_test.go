package taskqueue

import (
	"context"
	"errors"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
)

func natsQueue(t *testing.T) *NATS {
	t.Helper()
	server, err := natsserver.NewServer(&natsserver.Options{JetStream: true, StoreDir: t.TempDir(), Port: -1})
	if err != nil {
		t.Fatal(err)
	}
	go server.Start()
	if !server.ReadyForConnections(5 * time.Second) {
		t.Fatal("NATS did not start")
	}
	t.Cleanup(server.Shutdown)
	q, err := NewNATS(server.ClientURL(), "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(q.Close)
	return q
}
func receive(t *testing.T, q Queue, kinds ...string) *Delivery {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	for ctx.Err() == nil {
		d, err := q.Receive(ctx, kinds)
		if err != nil {
			t.Fatal(err)
		}
		if d != nil {
			return d
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no delivery")
	return nil
}
func testContract(t *testing.T, q Queue) {
	t.Helper()
	ctx := context.Background()
	task := Task{Kind: "diagnosis", ID: "session-1"}
	for i := 0; i < 3; i++ {
		if err := q.Publish(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	if d, err := q.Receive(ctx, []string{"notification"}); err != nil || d != nil {
		t.Fatalf("wrong topic %+v %v", d, err)
	}
	d := receive(t, q, "diagnosis")
	if d.Task != task {
		t.Fatal(d.Task)
	}
	if err := q.Publish(ctx, task); err != nil {
		t.Fatal(err)
	} // coalesces even while active
	if other, err := q.Receive(ctx, []string{"diagnosis"}); err != nil || other != nil {
		t.Fatalf("duplicate delivered %+v %v", other, err)
	}
	if err := d.Renew(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.Ack(ctx); err != nil {
		t.Fatal(err)
	}
	if err := q.Publish(ctx, task); err != nil {
		t.Fatal(err)
	} // later question with the same session
	d = receive(t, q, "diagnosis")
	if err := d.Retry(ctx); err != nil {
		t.Fatal(err)
	}
	d = receive(t, q, "diagnosis")
	if err := Handle(ctx, d, func(c context.Context, got Task) error {
		if got != task {
			t.Fatal(got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := q.Publish(ctx, Task{Kind: "bad.topic", ID: "id"}); err == nil {
		t.Fatal("invalid subject accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := q.Receive(canceled, []string{"diagnosis"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled receive %v", err)
	}
}
func TestMemoryContract(t *testing.T) { testContract(t, NewMemory()) }
func TestNATSContract(t *testing.T)   { testContract(t, natsQueue(t)) }

func TestMemoryExpiredDeliveryIsFenced(t *testing.T) {
	q := NewMemory()
	ctx := context.Background()
	_ = q.Publish(ctx, Task{Kind: "workflow", ID: "run"})
	first := receive(t, q, "workflow")
	q.mu.Lock()
	q.entries[0].until = time.Now().Add(-time.Second)
	q.mu.Unlock()
	next := receive(t, q, "workflow")
	if err := first.Ack(ctx); !errors.Is(err, ErrLeaseLost) {
		t.Fatal(err)
	}
	if err := next.Ack(ctx); err != nil {
		t.Fatal(err)
	}
}
func TestDeliveryCancellationDoesNotAcknowledge(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	acked := false
	d := &Delivery{Task: Task{Kind: "inspection", ID: "run"}, Ack: func(context.Context) error { acked = true; return nil }, Renew: func(context.Context) error { return nil }}
	err := Handle(ctx, d, func(c context.Context, _ Task) error { cancel(); <-c.Done(); return c.Err() })
	if !errors.Is(err, context.Canceled) || acked {
		t.Fatalf("err=%v acknowledged=%v", err, acked)
	}
}

func TestNATSReplicasShareDurableConsumers(t *testing.T) {
	first := natsQueue(t)
	second, err := NewNATS(first.nc.ConnectedUrl(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	ctx := context.Background()
	for _, id := range []string{"one", "two"} {
		if err := first.Publish(ctx, Task{Kind: "diagnosis", ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	a, b := receive(t, first, "diagnosis"), receive(t, second, "diagnosis")
	if a.Task == b.Task {
		t.Fatal("replicas received the same active task")
	}
	if err := a.Ack(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.Ack(ctx); err != nil {
		t.Fatal(err)
	}
	if err := second.Publish(ctx, a.Task); err != nil {
		t.Fatal(err)
	}
	if err := receive(t, first, "diagnosis").Ack(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestCompletionWaitsForInFlightRenewal(t *testing.T) {
	renewing, finishRenew := make(chan struct{}), make(chan struct{})
	acked := false
	d := &Delivery{
		Ack: func(context.Context) error { acked = true; return nil },
		Renew: func(context.Context) error {
			close(renewing)
			<-finishRenew
			return ErrLeaseLost
		},
	}
	err := handle(context.Background(), d, func(context.Context, Task) error {
		<-renewing
		go func() {
			time.Sleep(time.Millisecond)
			close(finishRenew)
		}()
		return nil
	}, time.Millisecond)
	if !errors.Is(err, ErrLeaseLost) || acked {
		t.Fatalf("renewal loss at completion err=%v acked=%v", err, acked)
	}
}
