//go:build integration

package diagnosis

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/internal/testdb"
)

func TestFollowUpWaitsForCompleteExecutionTree(t *testing.T) {
	pool := testdb.Pool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	replica, err := pgxpool.NewWithConfig(ctx, pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Close()
	first, second := NewStore(pool), NewStore(replica)
	var scopeID string
	if err := pool.QueryRow(ctx, `SELECT scope_id FROM platforms LIMIT 1`).Scan(&scopeID); err != nil {
		t.Fatal(err)
	}
	session, err := first.Start(ctx, StartInput{ScopeID: scopeID, Question: "initial"})
	if err != nil {
		t.Fatal(err)
	}
	leaseA, leaseB := first.(RunLeaseStore), second.(RunLeaseStore)
	if _, ok, err := leaseA.ClaimRunLease(ctx, session.ID, "replica-a", time.Minute); err != nil || !ok {
		t.Fatalf("first claim %v %v", ok, err)
	}
	ownerCtx := withRunLease(ctx, "replica-a")
	if _, err := first.Finish(ownerCtx, session.ID, StatusSucceeded, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := second.AppendMessage(ctx, session.ID, AppendMessageInput{Role: "user", Content: "follow-up during post-processing"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := leaseB.ClaimRunLease(ctx, session.ID, "replica-b", time.Minute); err != nil || ok {
		t.Fatalf("overlapping post-processing %v %v", ok, err)
	}
	if ok, err := leaseA.HeartbeatRun(ctx, session.ID, "replica-a", time.Minute); err != nil || !ok {
		t.Fatalf("heartbeat after terminal status %v %v", ok, err)
	}
	if err := leaseA.ReleaseRunLease(ctx, session.ID, "replica-a"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := leaseB.ClaimRunLease(ctx, session.ID, "replica-b", time.Minute); err != nil || !ok {
		t.Fatalf("follow-up claim %v %v", ok, err)
	}
	if _, err := first.Finish(ownerCtx, session.ID, StatusFailed, "stale", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale worker finish %v", err)
	}
}

func TestEventCursorPreservesCrossReplicaCommitOrder(t *testing.T) {
	pool := testdb.Pool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	replica, err := pgxpool.NewWithConfig(ctx, pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Close()
	first, second := NewStore(pool), NewStore(replica)
	var scopeID string
	if err := pool.QueryRow(ctx, `SELECT scope_id FROM platforms LIMIT 1`).Scan(&scopeID); err != nil {
		t.Fatal(err)
	}
	session, err := first.Start(ctx, StartInput{ScopeID: scopeID, Question: "event order"})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(ctx, `SELECT id FROM diagnosis_sessions WHERE id=$1 FOR UPDATE`, session.ID); err != nil {
		t.Fatal(err)
	}
	var firstID int64
	if err = tx.QueryRow(ctx, `INSERT INTO diagnosis_events(session_id,event_type,payload) VALUES($1,'first','{}') RETURNING id`, session.ID).Scan(&firstID); err != nil {
		t.Fatal(err)
	}
	type result struct {
		event Event
		err   error
	}
	completed := make(chan result, 1)
	go func() {
		event, err := second.AppendEvent(ctx, session.ID, CreateEventInput{Type: "second", Payload: map[string]any{}})
		completed <- result{event, err}
	}()
	select {
	case result := <-completed:
		t.Fatalf("later event committed before earlier event %v", result)
	case <-time.After(50 * time.Millisecond):
	}
	if events, err := second.EventsAfter(ctx, session.ID, firstID-1, 10); err != nil || len(events) != 0 {
		t.Fatalf("cursor saw uncommitted/later event %v %v", events, err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	resultB := <-completed
	if resultB.err != nil || resultB.event.ID <= firstID {
		t.Fatalf("event order %v %v", resultB.event, resultB.err)
	}
	events, err := first.EventsAfter(ctx, session.ID, firstID-1, 10)
	if err != nil || len(events) != 2 || events[0].ID != firstID || events[1].ID != resultB.event.ID {
		t.Fatalf("durable cursor order %v %v", events, err)
	}
}
