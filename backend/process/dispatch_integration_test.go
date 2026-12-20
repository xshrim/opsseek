//go:build integration

package process

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/internal/testdb"
	"opsseek/backend/taskqueue"
)

func TestPostgresDispatchUsesIndependentReplicaCapacity(t *testing.T) {
	pool := testdb.Pool(t)
	replica, err := pgxpool.NewWithConfig(context.Background(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Close()
	testExecutionReplicas(t, taskqueue.NewPostgres(pool), taskqueue.NewPostgres(replica))
}

type failingPublication struct {
	taskqueue.Queue
	fail bool
}

func (q *failingPublication) Publish(ctx context.Context, task taskqueue.Task) error {
	if q.fail {
		q.fail = false
		return errors.New("temporary queue outage")
	}
	return q.Queue.Publish(ctx, task)
}

func TestPublisherAdvancesBeyondFirstPageAndRepairsFailedPublication(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `CREATE TABLE publication_fixture(id text PRIMARY KEY, created_at timestamptz NOT NULL); INSERT INTO publication_fixture SELECT 'session-'||lpad(i::text,4,'0'), now()+make_interval(secs=>i) FROM generate_series(1,450)i`); err != nil {
		t.Fatal(err)
	}
	sources := []taskSource{{kind: "diagnosis", query: `SELECT id,created_at FROM publication_fixture WHERE (created_at,id)>($1::timestamptz,$2) ORDER BY created_at,id LIMIT 200`}}
	q := &failingPublication{Queue: taskqueue.NewPostgres(pool), fail: true}
	if _, err := publishTasks(ctx, pool, q, sources); err == nil {
		t.Fatal("publication failure hidden")
	}
	if !sources[0].afterAt.IsZero() || sources[0].afterID != "" {
		t.Fatal("failed publication advanced cursor")
	}
	for range 3 {
		if _, err := publishTasks(ctx, pool, q, sources); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM task_queue`).Scan(&count); err != nil || count != 450 {
		t.Fatalf("published count=%d err=%v", count, err)
	}
	if !sources[0].afterAt.IsZero() || sources[0].afterID != "" {
		t.Fatal("scan did not wrap after last page")
	}
	if _, err := publishTasks(ctx, pool, q, sources); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM task_queue`).Scan(&count); err != nil || count != 450 {
		t.Fatalf("reconciliation duplicated tasks count=%d err=%v", count, err)
	}
	// Every production source must remain valid against the migrated schema.
	if _, err := publishTasks(ctx, pool, q, taskSources()); err != nil {
		t.Fatal(err)
	}
}
