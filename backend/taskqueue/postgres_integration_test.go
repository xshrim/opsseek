//go:build integration

package taskqueue

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/internal/testdb"
)

func TestPostgresContract(t *testing.T) { testContract(t, NewPostgres(testdb.Pool(t))) }

func TestPostgresSharedDeliveryAndFencing(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	replica, err := pgxpool.NewWithConfig(ctx, pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Close()
	first, second := NewPostgres(pool), NewPostgres(replica)
	task := Task{Kind: "diagnosis", ID: "shared-session"}
	if err := first.Publish(ctx, task); err != nil {
		t.Fatal(err)
	}
	d := receive(t, second, task.Kind)
	if other, err := first.Receive(ctx, []string{task.Kind}); err != nil || other != nil {
		t.Fatalf("duplicate active delivery %v %v", other, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE task_queue SET available_at=now()-interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	next := receive(t, first, task.Kind)
	for _, op := range []func(context.Context) error{d.Ack, d.Renew, d.Retry} {
		if err := op(ctx); !errors.Is(err, ErrLeaseLost) {
			t.Fatalf("stale receipt accepted %v", err)
		}
	}
	if err := next.Retry(ctx); err != nil {
		t.Fatal(err)
	}
	if err := next.Ack(ctx); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("retry receipt retained ownership %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE task_queue SET available_at=now()-interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	if err := receive(t, second, task.Kind).Ack(ctx); err != nil {
		t.Fatal(err)
	}
	if err := second.Publish(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := receive(t, first, task.Kind).Ack(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresBoundedPublication(t *testing.T) {
	q := NewPostgres(testdb.Pool(t))
	q.capacity = 2
	ctx := context.Background()
	a, b, c := Task{Kind: "diagnosis", ID: "a"}, Task{Kind: "workflow", ID: "b"}, Task{Kind: "inspection", ID: "c"}
	for _, task := range []Task{a, b, a} {
		if err := q.Publish(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.Publish(ctx, c); !errors.Is(err, ErrFull) {
		t.Fatalf("full publication %v", err)
	}
	if err := receive(t, q, a.Kind).Ack(ctx); err != nil {
		t.Fatal(err)
	}
	if err := q.Publish(ctx, c); err != nil {
		t.Fatal(err)
	}
}
