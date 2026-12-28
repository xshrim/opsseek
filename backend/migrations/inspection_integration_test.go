//go:build integration

package migrations

import (
	"context"
	"errors"
	"fmt"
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
	task := inspection.Task{ScopeID: scope, Name: "草稿", Status: inspection.TaskDraft, TargetLabels: map[string]string{}, Labels: map[string]string{"env": "test"}, Timeout: time.Minute, MaxTokens: 1000, MaxToolCalls: 2}
	saved, err := store.CreateTask(ctx, task, "")
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := store.ListTasksPage(ctx, scope, "", 1, 10)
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
	saved.ID = ""
	saved.Retries = 1
	targets, err := store.ResolveTargets(ctx, saved)
	if err != nil || len(targets) != 1 {
		t.Fatalf("snapshot targets: %v %v", targets, err)
	}
	id, err := store.CreateManualRun(ctx, saved, time.Now(), targets)
	if err != nil {
		t.Fatal(err)
	}
	run, frozen, _, err := store.GetRun(ctx, id)
	if err == nil && frozen.Timeout != time.Minute {
		t.Fatalf("debug timeout after snapshot round trip = %v, want 1m", frozen.Timeout)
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
	failure := errors.New("test timeout")
	stale := job
	stale.Attempt--
	states := []inspection.TargetState{{ResourceID: resource, Status: "succeeded", ToolCalls: 2, ExecutionID: "execution", EvidenceIDs: []string{"evidence"}}}
	batch := inspection.ExecutionResult{TargetStates: states, ExecutionIDs: []string{"execution"}, ResultLevel: inspection.ResultCritical, ReportMarkdown: "已完成的批次", TotalTokens: 42}
	if err = store.Checkpoint(ctx, stale, batch); !errors.Is(err, inspection.ErrConflict) {
		t.Fatalf("stale checkpoint: %v", err)
	}
	if err = store.Checkpoint(ctx, job, batch); err != nil {
		t.Fatal(err)
	}
	beforeFinish, _, _, err := store.GetRun(ctx, id)
	if err != nil || len(beforeFinish.TargetStates) != 1 || beforeFinish.TargetStates[0].ExecutionID != "execution" {
		t.Fatalf("checkpoint missing before completion: %+v %v", beforeFinish, err)
	}
	if len(beforeFinish.CompletedBatches) != 1 || beforeFinish.CompletedBatches[0].ReportMarkdown != batch.ReportMarkdown || beforeFinish.CompletedBatches[0].TotalTokens != 42 || len(beforeFinish.CompletedBatches[0].TargetStates) != 1 {
		t.Fatalf("batch report missing: %+v", beforeFinish.CompletedBatches)
	}
	if err = store.CompleteRun(ctx, stale, inspection.ExecutionResult{}, failure); err == nil {
		t.Fatal("stale lease attempt saved report")
	}
	if err = store.CompleteRun(ctx, job, inspection.ExecutionResult{ReportMarkdown: "已有输出", ResultLevel: inspection.ResultCritical, Events: []inspection.EventInput{{Level: inspection.ResultCritical, Title: "严重异常"}, {Level: inspection.ResultCritical, Title: "关联异常"}}}, failure); err != nil {
		t.Fatal(err)
	}
	run, _, _, err = store.GetRun(ctx, id)
	if err != nil || run.ReportMarkdown != "已有输出" || run.Status != inspection.RunQueued {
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
	if err = store.CompleteRun(ctx, job, inspection.ExecutionResult{}, failure); err != nil {
		t.Fatal(err)
	}
	run, _, _, err = store.GetRun(ctx, id)
	if err != nil || run.ReportMarkdown != "已有输出" || !run.Partial || run.Status != inspection.RunFailed || run.NotificationRequested || run.ResultLevel != inspection.ResultCritical {
		t.Fatalf("empty retry lost previous report: %#v %v", run, err)
	}
	events, more, err := store.ListEventsPage(ctx, scope, "critical", 10, nil)
	if err != nil || len(events) != 2 || more {
		t.Fatalf("retry lost event: %+v more=%t err=%v", events, more, err)
	}
	firstPage, more, err := store.ListEventsPage(ctx, scope, "critical", 1, nil)
	if err != nil || len(firstPage) != 1 || !more {
		t.Fatalf("first event page: %+v more=%t err=%v", firstPage, more, err)
	}
	cursor := &pagination.Position{CreatedAt: firstPage[0].CreatedAt, ID: firstPage[0].ID}
	secondPage, more, err := store.ListEventsPage(ctx, scope, "critical", 1, cursor)
	if err != nil || len(secondPage) != 1 || more || secondPage[0].ID == firstPage[0].ID {
		t.Fatalf("cursor event page: %+v more=%t err=%v", secondPage, more, err)
	}
	// Lose the worker after a batch has committed but before a report is saved.
	id, err = store.CreateManualRun(ctx, saved, time.Now().Add(time.Minute), targets)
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
	if err = store.Checkpoint(ctx, first, batch); err != nil {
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
	if err = store.Checkpoint(ctx, first, batch); !errors.Is(err, inspection.ErrConflict) {
		t.Fatalf("stale owner: %v", err)
	}
	run, _, _, err = store.GetRun(ctx, id)
	if err != nil || len(run.TargetStates) != 1 {
		t.Fatalf("recovered targets: %+v %v", run, err)
	}
	got := run.TargetStates[0]
	if got.Status != "succeeded" || got.ToolCalls != 2 || got.ExecutionID != "execution" || len(got.EvidenceIDs) != 1 || got.EvidenceIDs[0] != "evidence" {
		t.Fatalf("lost checkpoint: %+v", got)
	}
	// A scheduled status report can request a delivery level independent of the result.
	var rule string
	if err = pool.QueryRow(ctx, `INSERT INTO inspection_notification_rules(scope_id,name,conditions,subject_template,body_template)
 VALUES($1,'日报','[{"field":"result_level","operator":"equals","values":["notice"]}]','{{result.level}}','{{report}}') RETURNING id`, scope).Scan(&rule); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO inspection_notification_rule_channels(rule_id,channel_id,subject_template,body_template) VALUES($1,$2,'{{result.level}}','{{report}}')`, rule, channel); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "UPDATE inspection_runs SET trigger='schedule' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	daily := inspection.ExecutionResult{ResultLevel: inspection.ResultNormal, ReportMarkdown: "完整状态报告", NotificationRequested: true, NotificationLevel: inspection.ResultNotice, NotificationContent: "在线 3 台"}
	if err = store.CompleteRun(ctx, second, daily, nil); err != nil {
		t.Fatal(err)
	}
	var subject, body string
	if err = pool.QueryRow(ctx, `SELECT subject,message FROM inspection_run_notifications WHERE run_id=$1 AND channel_id=$2`, id, channel).Scan(&subject, &body); err != nil || subject != "提示" || body != "在线 3 台" {
		t.Fatalf("delivery: %q %q %v", subject, body, err)
	}
	run, _, _, err = store.GetRun(ctx, id)
	if err != nil || run.ResultLevel != inspection.ResultNormal || run.NotificationLevel != inspection.ResultNotice || run.ReportMarkdown != daily.ReportMarkdown || run.NotificationContent != body {
		t.Fatalf("report: %+v %v", run, err)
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
		if err := pool.QueryRow(ctx, `INSERT INTO inspection_runs(scope_id,window_start,window_end,trigger,status,task_snapshot) VALUES($1::text,$2,$2,'manual','succeeded','{}'::jsonb) RETURNING id::text`, scope, now).Scan(&runID); err != nil {
			t.Fatal(err)
		}
		runs[name] = runID
		if _, err := pool.Exec(ctx, `INSERT INTO inspection_events(run_id,scope_id,level,title) VALUES($1::text,$2::text,'info',$3)`, runID, scope, "scope-check-"+name); err != nil {
			t.Fatal(err)
		}
	}
	store := inspection.NewStore(pool)
	for _, owner := range []string{root, activeTeam, activeProject, hiddenProject, deletedProject} {
		if _, err := pool.Exec(ctx, `INSERT INTO inspection_tasks(scope_id,name,cron,status,next_run_at) VALUES($1,$1,'0 * * * *','active',now()-interval '1 minute')`, owner); err != nil {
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
		page, err := store.ListTasksPage(limited, root, "", 1, 1)
		if err != nil || int(page.Total) != tc.count || len(page.Items) != 1 {
			t.Fatalf("tasks=%+v err=%v", page, err)
		}
		counts, err := store.Summary(limited, root)
		if err != nil || int(counts.TaskCount) != tc.count {
			t.Fatalf("counts=%+v err=%v", counts, err)
		}
		items, _, err := store.ListRunsPage(limited, root, inspection.RunFilter{}, 200, nil)
		if err != nil || len(items) != tc.history {
			t.Fatalf("runs=%v err=%v", items, err)
		}
		rows, _, err := store.ListEventsPage(limited, root, "", 200, nil)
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
	events, _, err := store.ListEventsPage(ctx, root, "info", 200, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, runID := range runs {
		found := false
		for _, event := range events {
			if event.RunID == runID {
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
		ScopeID: scope, Name: "目标读取一", Status: inspection.TaskDraft, Timeout: time.Minute, MaxTokens: 1000, MaxToolCalls: 2,
		TargetResourceIDs: []string{firstResource}, TargetLabels: map[string]string{}, Labels: map[string]string{},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.CreateTask(ctx, inspection.Task{
		ScopeID: scope, Name: "目标读取二", Status: inspection.TaskDraft, Timeout: time.Minute, MaxTokens: 1000, MaxToolCalls: 2,
		ProviderID: "channel-b", ModelName: "model-b",
		TargetResourceIDs: []string{secondResource}, TargetScopeIDs: []string{scope},
		TargetLabels: map[string]string{}, Labels: map[string]string{},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := store.ListTasksPage(ctx, scope, "", 1, 10)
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
