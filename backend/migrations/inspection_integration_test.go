//go:build integration

package migrations

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/inspection"
	"opsseek/backend/pagination"
)

func TestExecutionEvidenceReadsRespectSourcePermissions(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var scope, source string
	if err := pool.QueryRow(ctx, `SELECT id FROM scopes WHERE scope_type='platform' LIMIT 1`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO resources(scope_id,kind,name) VALUES($1,'PostgreSQL','evidence-db') RETURNING id`, scope).Scan(&source); err != nil {
		t.Fatal(err)
	}
	store := engine.NewPostgresStore(pool)
	if err := store.EnsureExecution(ctx, engine.Request{ExecutionID: "inspection-evidence", ScopeID: scope, ActorID: "actor", Purpose: engine.PurposeInspection}); err != nil {
		t.Fatal(err)
	}
	id, err := store.SaveExecutionEvidence(ctx, "inspection-evidence", scope, engine.ToolObservation{
		Type: "tool", ResourceID: source, ToolName: "database_status", CallID: "call-1", CallSequence: 2, CollectedAt: time.Now(),
		Status: engine.StatusFailed, ErrorCode: "timeout", Result: engine.ToolResult{Output: map[string]any{"error": "timeout"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ungranted := authorization.WithResourceReadFilter(ctx, authorization.ResourceFilter{})
	if records, err := store.ListExecutionEvidence(ungranted, "inspection-evidence", id, nil, 1); err != nil || len(records) != 0 {
		t.Fatalf("unauthorized records: %+v %v", records, err)
	}
	granted := authorization.WithResourceReadFilter(ctx, authorization.ResourceFilter{ResourceIDs: []string{source}})
	records, err := store.ListExecutionEvidence(granted, "inspection-evidence", id, nil, 1)
	if err != nil || len(records) != 1 || records[0].ErrorCode != "timeout" || records[0].CallID != "call-1" || len(records[0].Content) == 0 {
		t.Fatalf("evidence readback: %+v %v", records, err)
	}
}

func TestInspectionLastEditorAndRevisions(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var scope, target string
	if err := pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform' LIMIT 1").Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO users(id,name,password_hash) VALUES ('author','author','unused'),('editor','task-editor','unused'),('operator','run-operator','unused')"); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO resources(scope_id,kind,name) VALUES($1,'PostgreSQL','orders') RETURNING id", scope).Scan(&target); err != nil {
		t.Fatal(err)
	}
	store := inspection.NewStore(pool)
	task, err := store.CreateTask(ctx, inspection.Task{ScopeID: scope, Name: "orders", Retries: 1, Description: "active", Cron: "* * * * *", Status: "active", ProviderID: "p", ModelName: "m", MaxTokens: 1000, MaxToolCalls: 5, TimeoutSeconds: 60, TargetResourceIDs: []string{target}}, "author")
	if err != nil || task.UpdatedBy != "author" || task.Collaboration != 2 {
		t.Fatalf("create: %+v %v", task, err)
	}
	task.Collaboration = 4
	edited, err := store.UpdateTask(ctx, task, "editor")
	if err != nil || edited.UpdatedBy != "editor" || edited.CreatedBy != "author" {
		t.Fatalf("edit: %+v %v", edited, err)
	}
	if _, err = store.UpdateTask(ctx, task, "author"); !errors.Is(err, inspection.ErrConflict) {
		t.Fatalf("stale update: %v", err)
	}
	if _, err = store.CreateManualRun(ctx, task, time.Now()); err == nil {
		t.Fatal("stale run")
	}
	operator := authorization.WithScopeFilter(ctx, authorization.ScopeFilter{SubjectID: "operator", ScopeIDs: []string{scope}})
	id, err := inspection.NewService(store, nil).StartManualRun(operator, scope, task.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var actor string
	var level int
	if err := pool.QueryRow(ctx, "SELECT triggered_by,(task_snapshot->>'collaboration')::int FROM inspection_runs WHERE id=$1", id).Scan(&actor, &level); err != nil || actor != "operator" || level != 4 {
		t.Fatalf("triggered by %s %v", actor, err)
	}
	if n, err := store.ScheduleDue(ctx, time.Now().Add(2*time.Minute)); err != nil || n != 1 {
		t.Fatalf("schedule: %d %v", n, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE users SET name='renamed' WHERE id='editor'"); err != nil {
		t.Fatal(err)
	}
	var scheduled string
	if err := pool.QueryRow(ctx, "SELECT id FROM inspection_runs WHERE trigger='schedule' AND task_id=$1", task.ID).Scan(&scheduled); err != nil {
		t.Fatal(err)
	}
	var jobID string
	if err := pool.QueryRow(ctx, "SELECT id FROM inspection_jobs WHERE run_id=$1", scheduled).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		job, ok, err := store.ClaimJob(ctx, jobID, "worker", time.Minute)
		if err != nil || !ok {
			t.Fatalf("claim %d: %v", attempt, err)
		}
		if err = store.StartRun(ctx, job); err != nil {
			t.Fatal(err)
		}
		if attempt == 1 {
			err = store.CompleteRun(ctx, job, inspection.ExecutionResult{Content: "部分", ResultLevel: inspection.ResultCritical}, errors.New("interrupted"))
			if err == nil {
				_, err = pool.Exec(ctx, "UPDATE inspection_jobs SET available_at=now() WHERE id=$1", jobID)
			}
		} else {
			err = store.CompleteRun(ctx, job, inspection.ExecutionResult{Content: "正常", ResultLevel: inspection.ResultInfo, TargetStates: []inspection.TargetState{{ResourceID: target, Status: "succeeded", ExecutionID: "result", EvidenceIDs: []string{"e"}}}}, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		if events, _, err := store.ListEventsPage(ctx, scope, inspection.EventFilter{}, 10, nil); err != nil || len(events) != attempt-1 {
			t.Fatalf("attempt leaked: %+v %v", events, err)
		}
	}
	events, _, err := store.ListEventsPage(ctx, scope, inspection.EventFilter{}, 10, nil)
	if err != nil || len(events) != 1 || events[0].ActorID != "editor" || events[0].Actor != "task-editor" || events[0].Scope != "platform" || events[0].ScopeName == "" || events[0].Status != "succeeded" || events[0].Duration < 0 {
		t.Fatal(events, err)
	}
	if r, _, _, err := store.GetRun(ctx, scheduled); err != nil || r.ResultLevel != inspection.ResultInfo || r.Status != "succeeded" {
		t.Fatalf("retry: %+v %v", r, err)
	}
	summary, err := store.Summary(ctx, scope, []string{task.ID})
	if err != nil || summary.LatestEventID != scheduled || summary.LastRuns[task.ID] == nil || summary.LastRuns[task.ID].ID != scheduled {
		t.Fatalf("summary %+v %v", summary, err)
	}
	edited.Status = "disabled"
	if err := store.SetTaskStatus(ctx, edited, "author"); err != nil {
		t.Fatal(err)
	}
	history, _, err := store.ListRunsPage(ctx, scope, inspection.RunFilter{TaskID: task.ID}, 10, nil)
	if err != nil || len(history) != 2 {
		t.Fatalf("history: %v %v", history, err)
	}
	for _, run := range history {
		if run.ID == scheduled && (run.ReportAttempt != 2 || len(run.Attempts) != 2 || len(run.Attempts[1].TargetStates) != 1 || run.Attempts[1].TargetStates[0].ExecutionID != "result") {
			t.Fatalf("attempt origins: %+v", run)
		}
		if run.ExecutorName != map[string]string{id: "run-operator", scheduled: "task-editor"}[run.ID] {
			t.Fatalf("wrong executor %s for %s", run.ExecutorName, run.ID)
		}
	}
	for _, runID := range []string{id, scheduled} {
		run, snapshot, _, err := store.GetRun(ctx, runID)
		if runID == id && run.TriggeredBy != "operator" || runID == scheduled && run.TriggeredBy != "" {
			t.Fatalf("incorrect trigger: %+v", run)
		}
		if err != nil || snapshot.UpdatedBy != "editor" {
			t.Fatalf("snapshot: %+v %v", snapshot, err)
		}
	}
	disabled, err := store.GetTask(ctx, scope, task.ID)
	if err != nil || disabled.UpdatedBy != "author" {
		t.Fatalf("disabled: %+v %v", disabled, err)
	}
	disabled.Status = "active"
	if err := store.SetTaskStatus(ctx, disabled, "editor"); err != nil {
		t.Fatal(err)
	}
	var scheduledLater bool
	if err := pool.QueryRow(ctx, "SELECT next_run_at>now() AND updated_by='editor' FROM inspection_tasks WHERE id=$1", task.ID).Scan(&scheduledLater); err != nil || !scheduledLater {
		t.Fatalf("reactivation: %v %v", scheduledLater, err)
	}
	for _, tc := range []struct {
		filter inspection.TaskFilter
		want   int64
	}{
		{inspection.TaskFilter{Name: "active"}, 0}, {inspection.TaskFilter{Status: "active", Target: target, Name: "orders", Schedule: "* * *"}, 1}, {inspection.TaskFilter{Query: "active"}, 1},
	} {
		page, err := store.ListTasksPage(ctx, scope, tc.filter, 1, 10)
		if err != nil || page.Total != tc.want {
			t.Fatalf("filter %+v: %+v %v", tc.filter, page, err)
		}
	}
}

func TestInspectionDraftDebugAndRetryPersistence(t *testing.T) {
	pool := integrationPool(t)
	ctx := context.Background()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var scope, resource, channel string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM scopes WHERE scope_type='platform' LIMIT 1`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO resources(scope_id,kind,name) VALUES($1::text,'PostgreSQL','test-db') RETURNING id::text`, scope).Scan(&resource); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO notification_channels(scope_id,name,kind) VALUES($1::text,'test-channel','webhook') RETURNING id::text`, scope).Scan(&channel); err != nil {
		t.Fatal(err)
	}
	store := inspection.NewStore(pool)
	task := inspection.Task{ScopeID: scope, Name: "草稿", Status: inspection.TaskDraft, Labels: map[string]string{"env": "test"}, TimeoutSeconds: 60, MaxTokens: 1000, MaxToolCalls: 2}
	saved, err := store.CreateTask(ctx, task, "")
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := store.ListTasksPage(ctx, scope, inspection.TaskFilter{}, 1, 10)
	items := tasks.Items
	if err != nil || len(items) != 1 || items[0].Labels["env"] != "test" {
		t.Fatalf("task readback: %#v %v", items, err)
	}
	if n, err := store.ScheduleDue(ctx, time.Now()); err != nil || n != 0 {
		t.Fatalf("draft scheduled: %d %v", n, err)
	}
	saved.TargetResourceIDs = []string{resource}
	saved.Description = "输出状态报告"
	saved.Cron = "0 * * * *"
	if _, err = store.UpdateTask(ctx, saved, ""); err != nil {
		t.Fatal(err)
	}
	taskID := saved.ID
	saved.ID = ""
	saved.Retries = 1
	id, err := store.CreateManualRun(ctx, saved, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	run, frozen, targets, err := store.GetRun(ctx, id)
	if len(targets) != 1 {
		t.Fatalf("snapshot targets: %v %v", targets, err)
	}
	if err == nil && frozen.Timeout() != time.Minute {
		t.Fatalf("debug timeout after snapshot round trip = %v, want 1m", frozen.Timeout())
	}
	if err != nil || run.Trigger != "debug" || run.TaskID != "" {
		t.Fatalf("debug: %#v %v", run, err)
	}
	var jobID string
	if err := pool.QueryRow(ctx, `SELECT id FROM inspection_jobs WHERE run_id=$1`, id).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	job, ok, err := store.ClaimJob(ctx, jobID, "test-worker", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}
	if err = store.StartRun(ctx, job); err != nil {
		t.Fatal(err)
	}
	failure := errors.New(strings.Repeat("错", 700))
	stale := job
	stale.Attempt--
	if err = store.CompleteRun(ctx, stale, inspection.ExecutionResult{}, failure); err == nil {
		t.Fatal("stale lease attempt saved report")
	}
	if err = store.CompleteRun(ctx, job, inspection.ExecutionResult{Content: "已有输出", ResultLevel: inspection.ResultCritical}, failure); err != nil {
		t.Fatal(err)
	}
	run, _, _, err = store.GetRun(ctx, id)
	if err != nil || run.Content != "已有输出" || run.Status != inspection.RunQueued {
		t.Fatalf("retry lost partial output: %#v %v", run, err)
	}
	if _, err = pool.Exec(ctx, `UPDATE inspection_jobs SET available_at=now() WHERE id=$1::text`, job.ID); err != nil {
		t.Fatal(err)
	}
	job, ok, err = store.ClaimJob(ctx, job.ID, "test-worker", time.Minute)
	if err != nil || !ok {
		t.Fatalf("reclaim: %v %v", ok, err)
	}
	if err = store.StartRun(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err = store.CompleteRun(ctx, job, inspection.ExecutionResult{AllowPreviousReport: true}, failure); err != nil {
		t.Fatal(err)
	}
	run, _, _, err = store.GetRun(ctx, id)
	if err != nil || run.ReportAttempt != 1 || run.Content != "已有输出" || !run.Partial || run.Status != inspection.RunFailed || run.ResultLevel != inspection.ResultCritical {
		t.Fatalf("empty retry lost previous report: %#v %v", run, err)
	}
	if events, _, err := store.ListEventsPage(ctx, scope, inspection.EventFilter{Levels: []string{"critical"}}, 10, nil); err != nil || len(events) != 0 {
		t.Fatalf("debug events published: %+v %v", events, err)
	}
	var attempts int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM inspection_attempts WHERE run_id=$1`, id).Scan(&attempts); err != nil || attempts != 2 {
		t.Fatalf("attempts: %d %v", attempts, err)
	}
	for _, content := range []string{"one", "two", "slow_100%"} {
		if _, err := pool.Exec(ctx, `INSERT INTO inspection_runs(scope_id,task_id,window_start,trigger,status,task_snapshot,completed_at,content,result_level)
 VALUES($1,$2,clock_timestamp(),'manual','succeeded','{"name":"巡检任务","revision":1}',now(),$3,CASE WHEN $3='slow_100%' THEN 'notice' ELSE 'critical' END)`, scope, taskID, content); err != nil {
			t.Fatal(err)
		}
	}
	events, more, err := store.ListEventsPage(ctx, scope, inspection.EventFilter{Levels: []string{"critical"}}, 10, nil)
	if err != nil || len(events) != 2 || more {
		t.Fatalf("retry lost event: %+v more=%t err=%v", events, more, err)
	}
	matched, more, err := store.ListEventsPage(ctx, scope, inspection.EventFilter{Levels: []string{"critical", "notice"}, Query: "巡检 SLOW", Content: "_100%", Task: "任务"}, 1, nil)
	if err != nil || more || len(matched) != 1 || matched[0].Content != "slow_100%" {
		t.Fatalf("event filters: %v %v %v", matched, more, err)
	}
	event := matched[0]
	end := event.CreatedAt.Add(time.Second)
	exact := inspection.EventFilter{TaskID: taskID, EventID: event.ID, From: &event.CreatedAt, To: &end}
	if rows, _, err := store.ListEventsPage(ctx, scope, exact, 10, nil); err != nil || len(rows) != 1 || rows[0].ID != event.ID {
		t.Fatalf("exact event: %+v %v", rows, err)
	}
	for _, filter := range []inspection.EventFilter{{TaskID: "another-task"}, {EventID: event.ID, To: &event.CreatedAt}, {EventID: event.ID, From: &end}} {
		if rows, _, err := store.ListEventsPage(ctx, scope, filter, 10, nil); err != nil || len(rows) != 0 {
			t.Fatalf("unexpected event: %+v %v", rows, err)
		}
	}
	taskPage, err := store.ListTasksPage(ctx, scope, inspection.TaskFilter{TaskID: taskID}, 1, 10)
	if err != nil || taskPage.Total != 1 || len(taskPage.Items) != 1 || taskPage.Items[0].LastRun == nil || taskPage.Items[0].LastRun.Status != "succeeded" {
		t.Fatalf("task latest run: %+v %v", taskPage, err)
	}
	firstPage, more, err := store.ListEventsPage(ctx, scope, inspection.EventFilter{Levels: []string{"critical"}}, 1, nil)
	if err != nil || len(firstPage) != 1 || !more {
		t.Fatalf("first event page: %+v more=%t err=%v", firstPage, more, err)
	}
	cursor := &pagination.Position{CreatedAt: firstPage[0].CreatedAt, ID: firstPage[0].ID}
	secondPage, more, err := store.ListEventsPage(ctx, scope, inspection.EventFilter{Levels: []string{"critical"}}, 1, cursor)
	if err != nil || len(secondPage) != 1 || more || secondPage[0].ID == firstPage[0].ID {
		t.Fatalf("cursor event page: %+v more=%t err=%v", secondPage, more, err)
	}
	// Lose the worker before a report is saved.
	id, err = store.CreateManualRun(ctx, saved, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT id FROM inspection_jobs WHERE run_id=$1`, id).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	first, ok, err := store.ClaimJob(ctx, jobID, "replica-a", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim first: %v %v", ok, err)
	}
	if err = store.StartRun(ctx, first); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE inspection_jobs SET lease_expires_at=now()-interval '1 second' WHERE id=$1`, jobID); err != nil {
		t.Fatal(err)
	}
	second, ok, err := store.ClaimJob(ctx, jobID, "replica-b", time.Minute)
	if err != nil || !ok {
		t.Fatalf("takeover: %v %v", ok, err)
	}
	if err = store.StartRun(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err = store.CompleteRun(ctx, first, inspection.ExecutionResult{}, failure); !errors.Is(err, inspection.ErrConflict) {
		t.Fatalf("stale owner: %v", err)
	}
	run, _, _, err = store.GetRun(ctx, id)
	if err != nil || len(run.TargetStates) != 1 {
		t.Fatalf("recovered targets: %+v %v", run, err)
	}
	var rule string
	if err = pool.QueryRow(ctx, `INSERT INTO inspection_notification_rules(scope_id,name,conditions)
 VALUES($1,'日报','[{"field":"level","operator":"equals","values":["info"]}]') RETURNING id`, scope).Scan(&rule); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO inspection_notification_rule_channels(rule_id,channel_id,subject_template,body_template) VALUES($1,$2,'{{.level}}','{{.content}} {{.unchecked}} {{.evidence}} {{.knowledge}} {{.reason}}')`, rule, channel); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "UPDATE inspection_runs SET trigger='schedule',task_id=$2 WHERE id=$1", id, taskID); err != nil {
		t.Fatal(err)
	}
	daily := inspection.ExecutionResult{Estimated: true, TotalTokens: 120, ResultLevel: inspection.ResultInfo, Content: "  数据库\n  可用\n", Evidence: "负载正常", Knowledge: "手册", Reason: "低于阈值", Unchecked: []string{"日志缺失"}}
	if err = store.CompleteRun(ctx, second, daily, nil); err != nil {
		t.Fatal(err)
	}
	// A broken delivery insert cannot roll back the report or repeat the model.
	if _, err = pool.Exec(ctx, "ALTER TABLE inspection_run_notifications ADD CONSTRAINT simulate_failure CHECK(false) NOT VALID"); err != nil {
		t.Fatal(err)
	}
	if claimed, dispatchErr := store.DispatchNotification(ctx); !claimed || dispatchErr == nil {
		t.Fatalf("expected enqueue failure: %v %v", claimed, dispatchErr)
	}
	var durable bool
	if err = pool.QueryRow(ctx, `SELECT r.status='succeeded' AND j.status='succeeded' AND r.content=$2 AND o.attempts=1 AND o.available_at>now()
 FROM inspection_runs r JOIN inspection_jobs j ON j.run_id=r.id JOIN inspection_notification_outbox o ON o.run_id=r.id WHERE r.id=$1`, id, daily.Content).Scan(&durable); err != nil || !durable {
		t.Fatalf("lost successful report: %v", err)
	}
	if _, err = pool.Exec(ctx, "ALTER TABLE inspection_run_notifications DROP CONSTRAINT simulate_failure; UPDATE inspection_notification_outbox SET available_at=now()"); err != nil {
		t.Fatal(err)
	}
	if claimed, err := store.DispatchNotification(ctx); !claimed || err != nil {
		t.Fatalf("dispatch recovery: %v %v", claimed, err)
	}
	if claimed, err := store.DispatchNotification(ctx); claimed || err != nil {
		t.Fatalf("duplicate dispatch: %v %v", claimed, err)
	}
	summaries, _, err := store.ListRunsPage(ctx, scope, inspection.RunFilter{Summary: true, IDs: []string{id}}, 1, nil)
	if err != nil || len(summaries) != 1 || !summaries[0].Summary || !summaries[0].Estimated || summaries[0].Content != "" || len(summaries[0].TargetStates)+len(summaries[0].Attempts) > 0 {
		t.Fatalf("bad summary %+v %v", summaries, err)
	}
	details, _, err := store.ListRunsPage(ctx, scope, inspection.RunFilter{IDs: []string{id}}, 1, nil)
	if err != nil || len(details) != 1 || details[0].Content != daily.Content || len(details[0].Attempts) != 2 || !details[0].Attempts[1].Estimated {
		t.Fatalf("missing history details %+v %v", details, err)
	}
	var subject, body string
	if err = pool.QueryRow(ctx, `SELECT subject,message FROM inspection_run_notifications WHERE run_id=$1 AND channel_id=$2`, id, channel).Scan(&subject, &body); err != nil || subject != "info" || body != "  数据库\n  可用\n - 日志缺失 负载正常 手册 低于阈值" {
		t.Fatalf("delivery: %q %q %v", subject, body, err)
	}
	run, _, _, err = store.GetRun(ctx, id)
	if err != nil || run.ResultLevel != inspection.ResultInfo || len(run.Unchecked) != 1 || run.Content != daily.Content || run.TargetStates[0].Status != "not_checked" {
		t.Fatalf("report: %+v %v", run, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE inspection_tasks SET name='变更', labels='{}' WHERE id=$1", taskID); err != nil {
		t.Fatal(err)
	}
	events, _, err = store.ListEventsPage(ctx, scope, inspection.EventFilter{Levels: []string{"info"}}, 10, nil)
	if err != nil || len(events) != 1 || events[0].ID != id || events[0].TaskName != "草稿" || events[0].TaskLabels["env"] != "test" || len(events[0].Unchecked) != 1 || events[0].NotificationStatus != "pending" {
		t.Fatal(events, err)
	}
}

func TestInspectionSummaryRollingEventCount(t *testing.T) {
	ctx, pool := t.Context(), integrationPool(t)
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var root string
	if err := pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform'").Scan(&root); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
        INSERT INTO inspection_runs(scope_id,window_start,trigger,status,task_snapshot,content,completed_at)
        SELECT $1,now()-age,source,state,'{}','report',now()-age
        FROM (VALUES
            ('manual','succeeded',interval '23 hours'),
            ('schedule','succeeded',interval '1 hour'),
            ('schedule','succeeded',interval '25 hours'),
            ('manual','failed',interval '2 hours'),
            ('debug','succeeded',interval '3 hours')
        ) AS sample(source,state,age)`, root); err != nil {
		t.Fatal(err)
	}
	counts, err := inspection.NewStore(pool).Summary(ctx, root, nil)
	if err != nil || counts.EventCount24h != 2 {
		t.Fatalf("expected only successful non-debug events within 24 hours: %+v %v", counts, err)
	}
}

func TestInspectionHistoryExcludesInactiveDescendantScopes(t *testing.T) {
	pool := integrationPool(t)
	ctx := context.Background()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var root string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM scopes WHERE scope_type='platform' AND status='active' AND deleted_at IS NULL LIMIT 1`).Scan(&root); err != nil {
		t.Fatal(err)
	}
	var activeTeam, activeProject, disabledTeam, hiddenProject, deletedProject string
	for _, item := range []struct {
		kind, parent string
		output       *string
	}{
		{kind: "team", parent: root, output: &activeTeam},
		{kind: "project", parent: "active-team", output: &activeProject},
		{kind: "team", parent: root, output: &disabledTeam},
		{kind: "project", parent: "disabled-team", output: &hiddenProject},
		{kind: "project", parent: "active-team", output: &deletedProject},
	} {
		parent := item.parent
		if parent == "active-team" {
			parent = activeTeam
		} else if parent == "disabled-team" {
			parent = disabledTeam
		}
		if err := pool.QueryRow(ctx, `INSERT INTO scopes(scope_type,parent_scope_id,status) VALUES($1,$2::text,'active') RETURNING id::text`, item.kind, parent).Scan(item.output); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE scopes SET status='disabled' WHERE id=$1::text`, disabledTeam); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE scopes SET deleted_at=now() WHERE id=$1::text`, deletedProject); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	runs := map[string]string{}
	for name, scope := range map[string]string{
		"active": activeProject, "inactive-parent": hiddenProject, "deleted": deletedProject,
	} {
		var runID string
		if err := pool.QueryRow(ctx, `WITH task AS (INSERT INTO inspection_tasks(scope_id,name,status,cron) VALUES($1,'scope-check','draft','') RETURNING id)
 INSERT INTO inspection_runs(scope_id,window_start,trigger,status,task_snapshot,task_id,content,completed_at) SELECT $1::text,$2,'manual','succeeded','{"name":"scope-check","revision":1}'::jsonb,id,'report',now() FROM task RETURNING id::text`, scope, now).Scan(&runID); err != nil {
			t.Fatal(err)
		}
		runs[name] = runID
		if _, err := pool.Exec(ctx, "UPDATE inspection_tasks SET deleted_at=now() WHERE scope_id=$1 AND name='scope-check'", scope); err != nil {
			t.Fatal(err)
		}
	}
	store := inspection.NewStore(pool)
	for _, owner := range []string{root, activeTeam, activeProject, hiddenProject, deletedProject} {
		if _, err := pool.Exec(ctx, `INSERT INTO inspection_tasks(scope_id,name,cron,status,provider_id,model_name,next_run_at) VALUES($1,$1,'0 * * * *','active','p','m',now()-interval '1 minute')`, owner); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		ids     []string
		count   int
		history int
	}{
		{[]string{root, activeTeam, activeProject, hiddenProject, deletedProject}, 3, 1},
		{[]string{root, activeProject}, 2, 1},
		{[]string{root}, 1, 0},
	} {
		limited := authorization.WithScopeFilter(ctx, authorization.ScopeFilter{ScopeIDs: tc.ids})
		page, err := store.ListTasksPage(limited, root, inspection.TaskFilter{}, 1, 1)
		if err != nil || int(page.Total) != tc.count || len(page.Items) != 1 {
			t.Fatalf("tasks=%+v err=%v", page, err)
		}
		counts, err := store.Summary(limited, root, nil)
		if err != nil || counts.TaskCount != tc.count || counts.EventCount24h != tc.history {
			t.Fatalf("counts=%+v err=%v", counts, err)
		}
		items, _, err := store.ListRunsPage(limited, root, inspection.RunFilter{}, 200, nil)
		if err != nil || len(items) != tc.history {
			t.Fatalf("runs=%v err=%v", items, err)
		}
		rows, _, err := store.ListEventsPage(limited, root, inspection.EventFilter{}, 200, nil)
		if err != nil || len(rows) != tc.history {
			t.Fatalf("events=%v err=%v", rows, err)
		}
	}
	if _, err := store.ScheduleDue(ctx, now); err != nil {
		t.Fatal(err)
	}
	var due int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM inspection_tasks WHERE next_run_at <= $1`, now).Scan(&due); err != nil || due != 2 {
		t.Fatalf("inactive due tasks=%d err=%v", due, err)
	}
	events, _, err := store.ListEventsPage(ctx, root, inspection.EventFilter{Levels: []string{"info"}}, 200, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, runID := range runs {
		found := false
		for _, event := range events {
			if event.ID == runID {
				found = true
				if name != "active" {
					t.Errorf("event from %s scope leaked into parent history: %+v", name, event)
				}
			}
		}
		if (name == "active") != found {
			t.Errorf("event visibility for %s scope = %t", name, found)
		}
	}
	runsPage, _, err := store.ListRunsPage(ctx, root, inspection.RunFilter{}, 200, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, runID := range runs {
		found := false
		for _, run := range runsPage {
			if run.ID == runID {
				found = true
				if name != "active" {
					t.Errorf("run from %s scope leaked into parent history: %+v", name, run)
				}
			}
		}
		if (name == "active") != found {
			t.Errorf("run visibility for %s scope = %t", name, found)
		}
	}
}

func TestInspectionTaskTargetsLoadForListsAndDirectReads(t *testing.T) {
	pool := integrationPool(t)
	ctx := context.Background()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var scope, firstResource, secondResource string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM scopes WHERE scope_type='platform' LIMIT 1`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	for index, target := range []*string{&firstResource, &secondResource} {
		if err := pool.QueryRow(ctx, `INSERT INTO resources(scope_id,kind,name) VALUES($1::text,'PostgreSQL',$2) RETURNING id::text`, scope, fmt.Sprintf("task-target-%d", index)).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	store := inspection.NewStore(pool)
	first, err := store.CreateTask(ctx, inspection.Task{
		ScopeID: scope, Name: "目标读取一", Status: inspection.TaskDraft, TimeoutSeconds: 60, MaxTokens: 1000, MaxToolCalls: 2,
		TargetResourceIDs: []string{firstResource}, Labels: map[string]string{},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.CreateTask(ctx, inspection.Task{
		ScopeID: scope, Name: "目标读取二", Status: inspection.TaskDraft, TimeoutSeconds: 60, MaxTokens: 1000, MaxToolCalls: 2,
		ProviderID: "channel-b", ModelName: "model-b",
		TargetResourceIDs: []string{secondResource}, TargetScopeIDs: []string{scope},
		Labels: map[string]string{},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := store.ListTasksPage(ctx, scope, inspection.TaskFilter{}, 1, 10)
	items := tasks.Items
	if err != nil || len(items) != 2 {
		t.Fatalf("tasks=%d error=%v", len(items), err)
	}
	byID := make(map[string]inspection.Task, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	if got := byID[first.ID]; len(got.TargetResourceIDs) != 1 || got.TargetResourceIDs[0] != firstResource || len(got.TargetScopeIDs) != 0 {
		t.Fatalf("first task targets = %+v", got)
	}
	if got := byID[second.ID]; len(got.TargetResourceIDs) != 1 || got.TargetResourceIDs[0] != secondResource || len(got.TargetScopeIDs) != 1 || got.TargetScopeIDs[0] != scope {
		t.Fatalf("second task targets = %+v", got)
	}
	direct, err := store.GetTask(ctx, scope, second.ID)
	if err != nil || len(direct.TargetResourceIDs) != 1 || direct.TargetResourceIDs[0] != secondResource || len(direct.TargetScopeIDs) != 1 {
		t.Fatalf("direct task read = %+v error=%v", direct, err)
	}
	if byID[second.ID].ModelName != "model-b" || direct.ProviderID != "channel-b" || direct.ModelName != "model-b" {
		t.Fatalf("model selection was not persisted: %+v", direct)
	}
	direct.ProviderID, direct.ModelName = "", ""
	if _, err := store.UpdateTask(ctx, direct, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetTask(ctx, scope, second.ID); err != nil || got.ModelName != "" || got.ProviderID != "" {
		t.Fatalf("clear model: %+v %v", got, err)
	}
	if _, err := store.GetTask(ctx, scope, first.ID+"-missing"); err != inspection.ErrNotFound {
		t.Fatalf("missing task error = %v, want ErrNotFound", err)
	}
}

func TestToolAndWorkflowNodeEventsDoNotCloseExecution(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	store := engine.NewPostgresStore(pool)
	for _, eventType := range []string{"tool.completed", "tool.failed", "workflow.node.completed"} {
		executionID := "execution-" + eventType
		if err := store.AppendEvent(ctx, engine.Event{ExecutionID: executionID, ScopeID: "scope", ActorID: "actor", Sequence: 1, Type: eventType, Status: engine.StatusSucceeded, Timestamp: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if err := store.RequestExecutionCancel(ctx, executionID); err != nil {
			t.Fatalf("%s closed a running execution: %v", eventType, err)
		}
		if err := store.AppendEvent(ctx, engine.Event{ExecutionID: executionID, ScopeID: "scope", ActorID: "actor", Sequence: 2, Type: "execution.cancelled", Status: engine.StatusCancelled, Timestamp: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if err := store.RequestExecutionCancel(ctx, executionID); err == nil {
			t.Fatal("cancelled execution remained open")
		}
	}
}

func TestInspectionWorkerBudgetAcrossPersistedAttempts(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(t, Apply(ctx, pool))
	var scope, target string
	must(t, pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform'").Scan(&scope))
	must(t, pool.QueryRow(ctx, "INSERT INTO resources(scope_id,kind,name) VALUES($1,'PostgreSQL','budget-db') RETURNING id", scope).Scan(&target))
	store := inspection.NewStore(pool)
	task := inspection.Task{Name: "预算验收", ScopeID: scope, TimeoutSeconds: 60, MaxTokens: 1000, MaxToolCalls: 4, Retries: 2, TargetResourceIDs: []string{target}}
	for _, tc := range []struct {
		name    string
		partial bool
		status  string
		code    string
	}{
		{"partial", true, inspection.RunFailed, "budget_exhausted"},
		{"complete", false, inspection.RunSucceeded, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runID, err := store.CreateManualRun(ctx, task, time.Now())
			must(t, err)
			var jobID string
			must(t, pool.QueryRow(ctx, "SELECT id FROM inspection_jobs WHERE run_id=$1", runID).Scan(&jobID))
			calls := 0
			runner := debugRunner(func(_ context.Context, run inspection.Run, snapshot inspection.Task, targets []string) (inspection.ExecutionResult, error) {
				calls++
				if len(targets) != 1 || targets[0] != target || run.Attempt != calls {
					t.Errorf("attempt %d, targets %v", run.Attempt, targets)
				}
				if calls == 1 {
					return inspection.ExecutionResult{TotalTokens: 400, Estimated: true, ToolCallCount: 1}, errors.New("temporary")
				}
				if snapshot.MaxTokens != 600 || snapshot.MaxToolCalls != 3 {
					t.Errorf("remaining tokens %d, tools %d", snapshot.MaxTokens, snapshot.MaxToolCalls)
				}
				return inspection.ExecutionResult{TotalTokens: 600, ToolCallCount: 1, Partial: tc.partial, Content: "核查结果", ResultLevel: inspection.ResultWarning}, nil
			})
			worker := inspection.NewWorker(store, runner, "budget-worker", time.Minute)
			for range 2 {
				_, err = pool.Exec(ctx, "UPDATE inspection_jobs SET available_at=now() WHERE id=$1", jobID)
				must(t, err)
				ok, err := worker.Process(ctx, jobID)
				must(t, err)
				if !ok {
					t.Fatal("missing retry")
				}
			}
			run, _, _, err := store.GetRun(ctx, runID)
			must(t, err)
			if run.Status != tc.status || run.ErrorCode != tc.code || run.Content != "核查结果" || run.Partial != tc.partial || run.TotalTokens != 1000 || !run.Estimated || run.ToolCallCount != 2 || calls != 2 {
				t.Fatalf("status=%s code=%s tokens=%d estimated=%t calls=%d content=%q", run.Status, run.ErrorCode, run.TotalTokens, run.Estimated, calls, run.Content)
			}
		})
	}
}

func TestInspectionReclaimRestoresOnlyUncommittedUsage(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Apply(ctx, pool))
	var scope, target, jobID string
	must(pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform'").Scan(&scope))
	must(pool.QueryRow(ctx, "INSERT INTO resources(scope_id,kind,name) VALUES($1,'PostgreSQL','lost-db') RETURNING id", scope).Scan(&target))
	store := inspection.NewStore(pool)
	task := inspection.Task{Name: "失联预算", ScopeID: scope, TimeoutSeconds: 60, MaxTokens: 1000, MaxToolCalls: 6, Retries: 2, TargetResourceIDs: []string{target}}
	runID, err := store.CreateManualRun(ctx, task, time.Now())
	must(err)
	must(pool.QueryRow(ctx, "SELECT id FROM inspection_jobs WHERE run_id=$1", runID).Scan(&jobID))
	claim := func(owner string) inspection.Job {
		job, ok, err := store.ClaimJob(ctx, jobID, owner, time.Minute)
		must(err)
		if !ok {
			t.Fatal("missing claim")
		}
		must(store.StartRun(ctx, job))
		return job
	}
	expire := func() {
		_, err := pool.Exec(ctx, "UPDATE inspection_jobs SET lease_expires_at=now()-interval '1 second' WHERE id=$1", jobID)
		must(err)
	}
	events := engine.NewPostgresStore(pool)
	write := func(node string, attempt int, seq int64, kind string, payload map[string]any) {
		id := engine.AttemptExecutionID("inspection", runID, attempt, node, 1)
		actor := ""
		if node == "investigation_3" {
			actor = "foreign"
		}
		if seq == 1 {
			must(events.EnsureExecution(ctx, engine.Request{ExecutionID: id, ScopeID: scope, ActorID: actor, Purpose: engine.PurposeInspection}))
		}
		must(events.AppendEvent(ctx, engine.Event{ExecutionID: id, Sequence: seq, Timestamp: time.Now(), Type: kind, Payload: payload}))
	}
	claim("lost")
	write("report", 1, 1, "model.completed", map[string]any{"iteration": 1, "total_tokens": 300})
	write("report", 1, 2, "assistant.progress", map[string]any{"iteration": 2, "kind": "model_retry_wait", "total_tokens": 60})
	write("report", 1, 3, "model.completed", map[string]any{"iteration": 2, "total_tokens": 100})
	write("report", 1, 4, "model.completed", map[string]any{"iteration": 2, "total_tokens": 100})
	write("report", 1, 5, "tool.requested", map[string]any{"call_sequence": 9, "activity": "engine-context"})
	write("report", 1, 6, "knowledge.requested", map[string]any{"call_sequence": 2})
	write("report", 1, 7, "investigation.progress", map[string]any{"total_tokens": 500})
	write("investigation_1", 1, 1, "model.completed", map[string]any{"iteration": 1, "total_tokens": 120})
	write("investigation_1", 1, 2, "execution.failed", map[string]any{"total_tokens": 150, "tool_call_count": 1, "estimated": true})
	write("investigation_2", 1, 1, "assistant.progress", map[string]any{"iteration": 1, "kind": "model_retry_wait", "total_tokens": 50})
	write("investigation_3", 1, 1, "execution.completed", map[string]any{"total_tokens": 1000})
	expire()
	second := claim("replacement")
	run, _, _, err := store.GetRun(ctx, runID)
	must(err)
	if run.TotalTokens != 600 || run.ToolCallCount != 3 || !run.Estimated || run.ReportAttempt != 0 || len(run.ExecutionIDs) != 0 {
		t.Fatalf("recovered %+v", run)
	}
	var tokens int64
	var ids []string
	must(pool.QueryRow(ctx, "SELECT total_tokens,execution_ids FROM inspection_attempts WHERE run_id=$1 AND attempt=1 AND error_code='lease_expired'", runID).Scan(&tokens, &ids))
	if tokens != 600 || len(ids) != 3 || second.Attempt != 2 {
		t.Fatalf("attempt %d %v", tokens, ids)
	}
	write("report", 2, 1, "execution.completed", map[string]any{"total_tokens": 400, "tool_call_count": 1})
	expire()
	worker := inspection.NewWorker(store, debugRunner(func(context.Context, inspection.Run, inspection.Task, []string) (inspection.ExecutionResult, error) {
		t.Fatal("exhausted run must not invoke a model")
		return inspection.ExecutionResult{}, nil
	}), "last", time.Minute)
	ok, err := worker.Process(ctx, jobID)
	must(err)
	run, _, _, err = store.GetRun(ctx, runID)
	must(err)
	if !ok || run.TotalTokens != 1000 || run.ToolCallCount != 4 || !run.Estimated || run.ErrorCode != "budget_exhausted" || run.Content != "" {
		t.Fatalf("final %+v", run)
	}
}
