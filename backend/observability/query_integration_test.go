//go:build integration

package observability_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/internal/testdb"
	"opsseek/backend/observability"
	"opsseek/backend/pagination"
)

func TestObservationWorkspace(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	q := observability.NewQuery(pool)
	var platform string
	if err := pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform'").Scan(&platform); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO scopes(id,scope_type,parent_scope_id) VALUES
		('a','team',$1),('b','team',$1),('a1','project','a'),('a2','project','a'),('b1','project','b')`, platform); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO diagnosis_sessions(id,scope_id,status,scope_shared,completed_at)
		VALUES ('one','a1','succeeded',true,now()+interval '65 seconds'),
		('two','a2','succeeded',true,now()+interval '200 seconds'),
		('three','b1','succeeded',true,now()+interval '5 seconds'),
		('private','a1','succeeded',false,now()+interval '300 seconds'),
		('team','a','succeeded',true,now()+interval '15 seconds')`); err != nil {
		t.Fatal(err)
	}
	grants := authorization.ScopeFilter{ScopeIDs: []string{"a", "a1", "b1"}}
	for _, test := range []struct {
		root           string
		count, average int64
	}{
		{platform, 3, 28333}, {"a", 2, 40000}, {"a1", 1, 65000}, {"b", 1, 5000},
	} {
		filter, err := q.Workspace(ctx, grants, test.root)
		if err != nil {
			t.Fatal(err)
		}
		page, err := q.List(ctx, filter, "actor", observability.ListFilter{}, nil, 1)
		if err != nil || page.Summary.Total != test.count || page.Summary.KindCounts["diagnosis"] != test.count || page.Summary.AverageDurationMS != test.average || page.HasMore != (test.count > 1) {
			t.Fatalf("workspace %s: %+v %v", test.root, page, err)
		}
	}
	page, err := q.List(ctx, grants, "actor", observability.ListFilter{Kinds: []string{"inspection", "workflow"}, Search: "one", Status: "succeeded"}, nil, 1)
	if err != nil || len(page.Items) != 0 || page.Summary.Total != 0 || page.Summary.Succeeded != 0 || page.Summary.AverageDurationMS != 0 || page.Summary.KindCounts["diagnosis"] != 1 || len(page.Summary.KindCounts) != 3 {
		t.Fatalf("type counts must retain the other matching records: %+v %v", page, err)
	}
	if _, err := q.Workspace(ctx, grants, "a2"); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("ungranted project: %v", err)
	}
	team, err := q.Workspace(ctx, grants, "a")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"two", "three", "private"} {
		if _, _, err := q.Get(ctx, team, "actor", "diagnosis", "diagnosis:"+id, nil); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("unexpected access to %s: %v", id, err)
		}
	}
}

func TestInspectionTraceVisibilityAndLiveSteps(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	var scope string
	if err := pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform' LIMIT 1").Scan(&scope); err != nil {
		t.Fatal(err)
	}
	filter := authorization.ScopeFilter{ScopeIDs: []string{scope}, Permission: authorization.InspectionManage}
	granted := authorization.WithCapabilityFilter(ctx, filter)
	if _, err := pool.Exec(ctx, `INSERT INTO inspection_runs(id,scope_id,window_start,trigger,status,task_snapshot)
 VALUES ('run',$1,now(),'manual','running','{}'),('preview',$1,now(),'debug','running','{}')`, scope); err != nil {
		t.Fatal(err)
	}
	events := engine.NewPostgresStore(pool)
	id := engine.AttemptExecutionID("inspection", "run", 1, "batch-1", 1)
	if err := events.EnsureExecution(ctx, engine.Request{ExecutionID: id, ScopeID: scope, ActorID: "editor", Purpose: engine.PurposeInspection}); err != nil {
		t.Fatal(err)
	}
	if err := events.AppendEvent(ctx, engine.Event{ExecutionID: id, ScopeID: scope, ActorID: "editor", Sequence: 1, Type: "model.started", Timestamp: time.Now()}); err != nil {
		t.Fatal(err)
	}
	q := observability.NewQuery(pool)
	previewID := engine.AttemptExecutionID("inspection", "preview", 1, "batch-1", 1)
	if err := events.EnsureExecution(ctx, engine.Request{ExecutionID: previewID, ScopeID: scope, ActorID: "editor", Purpose: engine.PurposeInspection}); err != nil {
		t.Fatal(err)
	}
	if ok, err := events.CanAccessExecution(ctx, id, filter); err != nil || ok {
		t.Fatalf("ungranted stream: %v %v", ok, err)
	}
	for key, want := range map[string]bool{id: true, previewID: false} {
		if ok, err := events.CanAccessExecution(granted, key, filter); err != nil || ok != want {
			t.Fatalf("stream %s: %v %v", key, ok, err)
		}
		if ok, err := events.CanReadInspectionEvidence(granted, key, filter); err != nil || ok != want {
			t.Fatalf("evidence %s: %v %v", key, ok, err)
		}
	}
	if _, _, err := q.Get(ctx, filter, "reader", "inspection", "inspection:run", nil); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("ungranted: %v", err)
	}
	if _, _, err := q.Get(granted, filter, "reader", "inspection", "inspection:preview", nil); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("debug: %v", err)
	}
	page, err := q.List(granted, filter, "reader", observability.ListFilter{}, nil, 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].ExecutionID != id {
		t.Fatalf("list: %+v %v", page, err)
	}
	record, steps, err := q.Get(granted, filter, "reader", "inspection", "inspection:run", nil)
	if err != nil || record.ExecutionID != id || len(steps) == 0 {
		t.Fatalf("steps: %+v %+v %v", record, steps, err)
	}
}

func TestObservationUserInputs(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	var scope string
	if err := pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform' LIMIT 1").Scan(&scope); err != nil {
		t.Fatal(err)
	}
	filter := authorization.ScopeFilter{ScopeIDs: []string{scope}, Permission: authorization.InspectionManage}
	ctx = authorization.WithCapabilityFilter(ctx, filter)
	for _, sql := range []string{
		`INSERT INTO diagnosis_sessions(id,scope_id,status,scope_shared) VALUES ('s',$1,'collecting',true)`,
		`INSERT INTO inspection_runs(id,scope_id,window_start,trigger,status,task_snapshot)
		 VALUES ('i',$1,now(),'manual','running','{"name":"主机","description":"检查内存"}')`,
		`INSERT INTO resources(id,scope_id,kind,name) VALUES ('wf',$1,'Workflow','工作流')`,
		`INSERT INTO ai_workflow_runs(id,workflow_resource_id,workflow_version,execution_id,scope_id,input)
		 VALUES ('w','wf',1,'workflow-test',$1,'{"task":"检查磁盘","nested":[{"token":"hidden"}]}')`,
	} {
		if _, err := pool.Exec(ctx, sql, scope); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO diagnosis_messages(id,session_id,role,content)
	 VALUES ('m1','s','user','首问'),('m2','s','user','追问'),('m3','s','user','旧问题');
	 INSERT INTO diagnosis_runs(session_id,sequence,question_message_id,status,superseded)
	 VALUES ('s',1,'m1','succeeded',false),('s',2,'m2','queued',false),('s',3,'m3','succeeded',true)`); err != nil {
		t.Fatal(err)
	}
	q := observability.NewQuery(pool)
	cursor := map[string]int64{}
	read := func(kind, id string) observability.TraceStep {
		t.Helper()
		_, steps, err := q.Get(ctx, filter, "actor", kind, kind+":"+id, cursor)
		if err != nil || len(steps) != 1 || steps[0].Kind != "user_input" || steps[0].Metadata["source"] != kind {
			t.Fatalf("invalid %s input: %+v %v", kind, steps, err)
		}
		return steps[0]
	}
	first := read("diagnosis", "s")
	if first.Input != "首问" || first.Metadata["origin"] != "manual" {
		t.Fatal(first)
	}
	if _, err := pool.Exec(ctx, `UPDATE diagnosis_runs SET status='running' WHERE question_message_id='m2'`); err != nil {
		t.Fatal(err)
	}
	if second := read("diagnosis", "s"); second.ID == first.ID || second.Input != "追问" {
		t.Fatal(second)
	}
	if step := read("inspection", "i"); step.Metadata["origin"] != "automatic" || step.Metadata["trigger"] != "manual" || step.Input != "执行巡检任务：主机\n检查内存" {
		t.Fatal(step)
	}
	step := read("workflow", "w")
	args := step.Input.(map[string]any)
	if step.Metadata["origin"] != "automatic" || args["task"] != "检查磁盘" || args["nested"].([]any)[0].(map[string]any)["token"] != "[redacted]" || step.Metadata["content"] != nil {
		t.Fatal(step)
	}
}

func TestObservationNotifications(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	var scope string
	if err := pool.QueryRow(ctx, `SELECT id FROM scopes WHERE scope_type='platform'`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	q := observability.NewQuery(pool)
	if _, err := pool.Exec(ctx, "INSERT INTO scopes(id,scope_type,parent_scope_id) VALUES ('child','team',$1)", scope); err != nil {
		t.Fatal(err)
	}
	filter, err := q.Workspace(ctx, authorization.ScopeFilter{ScopeIDs: []string{scope, "child"}}, scope)
	if err != nil {
		t.Fatal(err)
	}
	changes, cancel := q.Subscribe(filter.ScopeIDs, false)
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
	if _, err := pool.Exec(ctx, `INSERT INTO diagnosis_sessions(scope_id,status,scope_shared) VALUES ('child','collecting',true)`); err != nil {
		t.Fatal(err)
	}
	wait()
}

func TestObservationStepLifecycle(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	var scope, session, run string
	if err := pool.QueryRow(ctx, `INSERT INTO diagnosis_sessions(scope_id,status,scope_shared) SELECT id,'collecting',true FROM scopes WHERE scope_type='platform' RETURNING scope_id,id`).Scan(&scope, &session); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO diagnosis_runs(session_id,sequence) VALUES($1,1) RETURNING id`, session).Scan(&run); err != nil {
		t.Fatal(err)
	}
	id := engine.AttemptExecutionID("diagnosis", run, 1, "main", 1)
	store := engine.NewPostgresStore(pool)
	if err := store.EnsureExecution(ctx, engine.Request{ExecutionID: id, ScopeID: scope, ActorID: "actor", Purpose: engine.PurposeDiagnosis}); err != nil {
		t.Fatal(err)
	}
	initial := time.Now()
	events := []struct{ typ, payload string }{
		{"execution.started", "{}"},
		{"expert_group.resolved", `{"name":"DB experts","member_count":2}`},
		{"execution.skill.activated", `{"name":"SQL","duration_us":1200}`},
		{"execution.skill.skipped", `{"name":"SQL"}`},
		{"model.started", `{"iteration":1,"model_name":"model-a"}`},
		{"model.completed", `{"iteration":1}`},
		{"tool.requested", `{"iteration":1,"call_id":"a"}`},
		{"knowledge.requested", `{"iteration":1,"call_id":"b"}`},
		{"evidence.recorded", `{"evidence_id":"r","call_id":"b","duration_us":3500}`},
		{"knowledge.completed", `{"iteration":1,"call_id":"b"}`},
		{"tool.failed", `{"iteration":1,"call_id":"a"}`},
		{"assistant.completed", `{"iteration":1,"text":"answer"}`},
		{"execution.completed", "{}"},
	}
	appendEvent := func(i int) {
		_, err := pool.Exec(ctx, `INSERT INTO engine_execution_events(execution_id,scope_id,actor_id,sequence,type,status,occurred_at,payload) VALUES($1,$2,'actor',$3,$4,'running',$5,$6::jsonb)`, id, scope, i+1, events[i].typ, initial.Add(time.Duration(i)*time.Second), events[i].payload)
		if err != nil {
			t.Fatal(err)
		}
	}
	query := observability.NewQuery(pool)
	after := map[string]int64{}
	read := func() map[string]observability.TraceStep {
		_, steps, err := query.Get(ctx, authorization.ScopeFilter{ScopeIDs: []string{scope}}, "actor", "diagnosis", "diagnosis:"+session, after)
		if err != nil {
			t.Fatal(err)
		}
		items := map[string]observability.TraceStep{}
		for _, step := range steps {
			items[step.Kind+":"+step.Status] = step
		}
		return items
	}
	for i := 0; i < len(events)-2; i++ {
		appendEvent(i)
	}
	steps := read()
	for _, key := range []string{"expert:running", "skill:succeeded", "skill:skipped", "execution:running", "model:succeeded", "tool:failed", "knowledge:succeeded", "evidence:succeeded"} {
		if _, ok := steps[key]; !ok {
			t.Fatalf("missing %s: %+v", key, steps)
		}
	}
	if steps["evidence:succeeded"].ParentID != steps["knowledge:succeeded"].ID || !steps["tool:failed"].Parallel || *steps["model:succeeded"].DurationMS != 1000 || *steps["evidence:succeeded"].DurationMS != 3 {
		t.Fatalf("invalid hierarchy or durations %+v", steps)
	}
	appendEvent(len(events) - 2)
	updated := read()
	model := updated["model:succeeded"]
	if len(updated) != 1 || model.ID != steps["model:succeeded"].ID || model.Name != "model-a" || model.Output != "answer" || *model.DurationMS != 1000 {
		t.Fatalf("wrong decision delta %+v", updated)
	}
	appendEvent(len(events) - 1)
	delta := read()
	if len(delta) != 2 || delta["expert:succeeded"].Name != "DB experts" || delta["execution:succeeded"].ID == "" || len(read()) != 0 {
		t.Fatalf("wrong terminal delta %+v", delta)
	}
}

func TestDiagnosisShowsOnlyFinalCausalAnalysisPerTurn(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	var scope, session string
	if err := pool.QueryRow(ctx, `INSERT INTO diagnosis_sessions(scope_id,status,scope_shared) SELECT id,'succeeded',true FROM scopes WHERE scope_type='platform' RETURNING scope_id,id`).Scan(&scope, &session); err != nil {
		t.Fatal(err)
	}
	store := engine.NewPostgresStore(pool)
	q := observability.NewQuery(pool)
	filter := authorization.ScopeFilter{ScopeIDs: []string{scope}}
	after := map[string]int64{}
	read := func(cursor map[string]int64) []observability.TraceStep {
		t.Helper()
		_, steps, err := q.Get(ctx, filter, "actor", "diagnosis", "diagnosis:"+session, cursor)
		if err != nil {
			t.Fatal(err)
		}
		return steps
	}
	for i, status := range []string{"failed", "succeeded"} {
		var run string
		if err := pool.QueryRow(ctx, `INSERT INTO diagnosis_runs(session_id,sequence,status,attempt,causal_chain_status,causal_chain_attempt) VALUES($1,$2,'succeeded',1,'running',3) RETURNING id`, session, i+1).Scan(&run); err != nil {
			t.Fatal(err)
		}
		var id string
		for attempt := 1; attempt <= 3; attempt++ {
			id = engine.AttemptExecutionID("diagnosis", run, 1, "chain", attempt)
			if err := store.EnsureExecution(ctx, engine.Request{ExecutionID: id, ScopeID: scope, ActorID: "actor", Purpose: engine.PurposeDiagnosis}); err != nil {
				t.Fatal(err)
			}
			end := "execution.failed"
			if attempt == 3 && status == "succeeded" {
				end = "execution.completed"
			}
			for j, typ := range []string{"execution.started", "model.started", end} {
				if err := store.AppendEvent(ctx, engine.Event{ExecutionID: id, ScopeID: scope, ActorID: "actor", Sequence: int64(j + 1), Type: typ, Status: engine.StatusRunning, Timestamp: time.Now(), Payload: map[string]any{"iteration": 1}}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if steps := read(after); len(steps) != 0 {
			t.Fatalf("exposed unfinished attempts: %+v", steps)
		}
		if _, err := pool.Exec(ctx, `UPDATE diagnosis_runs SET causal_chain_status=$2 WHERE id=$1`, run, status); err != nil {
			t.Fatal(err)
		}
		steps := read(after)
		if len(steps) != 2 || steps[0].Kind != "causal_chain" || steps[0].Name != "因果分析" || steps[0].ExecutionID != id || steps[0].Status != status || steps[1].ParentID != steps[0].ID {
			t.Fatalf("unexpected analysis: %+v", steps)
		}
	}
	if steps := read(nil); len(steps) != 4 {
		t.Fatalf("expected both turns, got %+v", steps)
	}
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
		{},
		{Channel: "provider"},
		{Model: "model"},
		{Engine: "diagnosis"},
		{Channel: "provider", Model: "model", Engine: "diagnosis"},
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
