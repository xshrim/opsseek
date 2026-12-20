//go:build integration

package observability_test

import (
	"testing"
	"time"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/internal/testdb"
	"opsseek/backend/observability"
	"opsseek/backend/pagination"
)

func TestObservationNotifications(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	var scope string
	if err := pool.QueryRow(ctx, `SELECT id FROM scopes WHERE scope_type='platform'`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	q := observability.NewQuery(pool)
	changes, cancel := q.Subscribe(scope, false)
	defer cancel()
	wait := func() {
		t.Helper()
		select {
		case <-changes:
		case <-time.After(4 * time.Second):
			t.Fatal("notification timeout")
		}
	}
	wait()
	if _, err := pool.Exec(ctx, `INSERT INTO diagnosis_sessions(scope_id,status,scope_shared) VALUES ($1,'collecting',true)`, scope); err != nil {
		t.Fatal(err)
	}
	wait()
}

func TestHistoricalModelAndIncrementalSteps(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	var scope, session, run, name string
	if err := pool.QueryRow(ctx, `SELECT scope_id,name FROM engines WHERE status='active' LIMIT 1`).Scan(&scope, &name); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO diagnosis_sessions(scope_id,status,scope_shared) VALUES($1,'collecting',true) RETURNING id`, scope).Scan(&session); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO diagnosis_runs(session_id,sequence) VALUES($1,1) RETURNING id`, session).Scan(&run); err != nil {
		t.Fatal(err)
	}
	q := observability.NewQuery(pool)
	filter := authorization.ScopeFilter{ScopeIDs: []string{scope}}
	store := engine.NewPostgresStore(pool)
	execID := engine.AttemptExecutionID("diagnosis", run, 1, "main", 1)
	if err := store.EnsureExecution(ctx, engine.Request{ExecutionID: execID, ScopeID: scope, ActorID: "actor", Purpose: engine.PurposeDiagnosis}); err != nil {
		t.Fatal(err)
	}
	event := engine.Event{ExecutionID: execID, ScopeID: scope, ActorID: "actor", Sequence: 1, Type: "model.started", Timestamp: time.Now(), Payload: map[string]any{"iteration": 1, "provider_id": "p", "provider_name": "Acme", "model_name": "local-test"}}
	if err := store.AppendEvent(ctx, event); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM engine_scope_bindings WHERE scope_id=$1`, scope); err != nil {
		t.Fatal(err)
	}
	page, err := q.List(ctx, filter, "actor", observability.ListFilter{Engine: name, Channel: "Acme", Model: "local-test"}, nil, 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("historical model lookup %+v %v", page, err)
	}
	seq := map[string]int64{}
	read := func() []observability.TraceStep {
		_, steps, err := q.Get(ctx, filter, "actor", "diagnosis", "diagnosis:"+session, seq)
		if err != nil {
			t.Fatal(err)
		}
		return steps
	}
	if steps := read(); len(steps) != 1 || steps[0].Metadata["engine_name"] != name {
		t.Fatalf("first %+v", steps)
	}
	if len(read()) != 0 {
		t.Fatal("duplicate steps")
	}
	event.Sequence = 2
	event.Type = "tool.completed"
	event.Payload = map[string]any{"duration_ms": 0}
	if err := store.AppendEvent(ctx, event); err != nil {
		t.Fatal(err)
	}
	if steps := read(); len(steps) != 1 || steps[0].DurationMS == nil || *steps[0].DurationMS != 0 {
		t.Fatalf("delta %+v", steps)
	}
	if _, err := pool.Exec(ctx, `UPDATE diagnosis_sessions SET scope_shared=false WHERE id=$1`, session); err != nil {
		t.Fatal(err)
	}
	if _, _, err := q.Get(ctx, filter, "other", "diagnosis", "diagnosis:"+session, seq); err == nil {
		t.Fatal("private detail leaked")
	}
}

func TestLiveWindowRetainsCursorWhenRowsLeaveFilter(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	var scope string
	if err := pool.QueryRow(ctx, `SELECT id FROM scopes WHERE scope_type='platform'`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO diagnosis_sessions(scope_id,status,title,scope_shared,created_at)
 SELECT $1,'collecting',n::text,true,now()-n*interval '1 second' FROM generate_series(1,230) n`, scope); err != nil {
		t.Fatal(err)
	}
	q := observability.NewQuery(pool)
	filter := authorization.ScopeFilter{ScopeIDs: []string{scope}}
	live := observability.ListFilter{Status: "collecting"}
	read := func(after *pagination.Position, limit int) observability.TracePage {
		page, err := q.List(ctx, filter, "actor", live, after, limit)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	position := func(p observability.TracePage) *pagination.Position {
		cursor, err := pagination.DecodeCursor[pagination.Position](p.Boundary)
		if err != nil {
			t.Fatal(err)
		}
		return &cursor
	}
	first := read(nil, 120)
	if _, err := pool.Exec(ctx, `UPDATE diagnosis_sessions SET status='succeeded' WHERE title='10'`); err != nil {
		t.Fatal(err)
	}
	live.Through = position(first)
	window := read(nil, 30)
	if len(window.Items) != 119 || window.Boundary != first.Boundary {
		t.Fatalf("window size %d boundary %s", len(window.Items), window.Boundary)
	}
	live.Through = nil
	next := read(position(window), 30)
	if next.Items[0].Title != "121" {
		t.Fatalf("skipped boundary: %s", next.Items[0].Title)
	}
	last := read(position(next), 100)
	live.Through = position(last)
	capped := read(nil, 30)
	if len(capped.Items) != 200 || !capped.HasMore {
		t.Fatalf("cap %d", len(capped.Items))
	}
	older := read(position(capped), 30)
	if len(older.Items) != 29 || older.Items[0].Title != "202" || older.HasMore {
		t.Fatalf("older window %+v", older)
	}
}

func TestListAcceptsChannelModelAndEngineFilters(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	var scopeID string
	if err := pool.QueryRow(ctx, `SELECT id FROM scopes WHERE scope_type='platform'`).Scan(&scopeID); err != nil {
		t.Fatal(err)
	}
	query := observability.NewQuery(pool)
	filter := authorization.ScopeFilter{ScopeIDs: []string{scopeID}}
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	end := start.Add(time.Second)
	for _, created := range []time.Time{start.Add(-time.Microsecond), start, end.Add(-time.Microsecond), end} {
		if _, err := pool.Exec(ctx, `INSERT INTO diagnosis_sessions (scope_id, status, scope_shared, created_at) VALUES ($1,'succeeded',true,$2)`, scopeID, created); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		window observability.ListFilter
		count  int
	}{
		{observability.ListFilter{From: &start, To: &end}, 2},
		{observability.ListFilter{Recent: 5 * time.Minute}, 4},
		{observability.ListFilter{Recent: 5 * time.Second}, 0},
	} {
		page, err := query.List(ctx, filter, "actor", tc.window, nil, 30)
		if err != nil || len(page.Items) != tc.count || page.Summary.Total != int64(tc.count) {
			t.Fatalf("window %+v: got %+v, err %v", tc.window, page, err)
		}
	}
	first, err := query.List(ctx, filter, "actor", observability.ListFilter{}, nil, 2)
	if err != nil || len(first.Items) != 2 || !first.HasMore || first.Next == nil {
		t.Fatalf("first page %+v %v", first, err)
	}
	cursor, err := pagination.DecodeCursor[pagination.Position](*first.Next)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO diagnosis_sessions(scope_id,status,scope_shared) VALUES($1,'succeeded',true)`, scopeID); err != nil {
		t.Fatal(err)
	}
	second, err := query.List(ctx, filter, "actor", observability.ListFilter{}, &cursor, 2)
	if err != nil || len(second.Items) != 2 || second.HasMore || second.Next != nil || second.Items[0].ID == cursor.ID {
		t.Fatalf("second page %+v %v", second, err)
	}
	for _, listFilter := range []observability.ListFilter{
		{ScopeID: scopeID},
		{ScopeID: scopeID, Channel: "provider"},
		{ScopeID: scopeID, Model: "model"},
		{ScopeID: scopeID, Engine: "diagnosis"},
		{ScopeID: scopeID, Channel: "provider", Model: "model", Engine: "diagnosis"},
	} {
		page, err := query.List(ctx, filter, "actor", listFilter, nil, 30)
		if err != nil {
			t.Fatalf("List(%+v): %v", listFilter, err)
		}
		if page.Total == nil || page.Summary.Total != *page.Total {
			t.Fatalf("summary total = %d, page total = %v", page.Summary.Total, page.Total)
		}
		if page.Summary.Succeeded+page.Summary.Failed+page.Summary.Active > page.Summary.Total {
			t.Fatalf("summary status counts exceed total: %+v", page.Summary)
		}
		if page.Summary.AverageDurationMS < 0 {
			t.Fatalf("average duration is negative: %+v", page.Summary)
		}
	}
}
