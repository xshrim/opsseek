//go:build integration

package migrations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/inspection"
)

type debugRunner func(context.Context, inspection.Run, inspection.Task, []string) (inspection.ExecutionResult, error)

func (f debugRunner) Run(ctx context.Context, run inspection.Run, task inspection.Task, targets []string) (inspection.ExecutionResult, error) {
	return f(ctx, run, task, targets)
}

func TestInspectionDebugTimeoutMigration(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"", "0003_inspection_timeout.down.sql", "0003_inspection_timeout.sql"} {
		if name != "" {
			sql, err := migrationFiles.ReadFile("sql/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, string(sql)); err != nil {
				t.Fatal(err)
			}
		}
		var seconds int
		if err := pool.QueryRow(ctx, `INSERT INTO inspection_tasks(scope_id,name,cron,status)
			SELECT id,$1,'0 * * * *','draft' FROM scopes WHERE scope_type='platform' LIMIT 1 RETURNING timeout_seconds`,
			[]string{"initial", "existing", "new"}[i]).Scan(&seconds); err != nil || seconds != []int{300, 120, 300}[i] {
			t.Fatalf("migration %s: %d %v", name, seconds, err)
		}
	}
	var existing int
	if err := pool.QueryRow(ctx, `SELECT timeout_seconds FROM inspection_tasks WHERE name='existing'`).Scan(&existing); err != nil || existing != 120 {
		t.Fatalf("existing timeout changed: %d %v", existing, err)
	}
}

func TestInspectionDebugLiveProgress(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var scope, target string
	if err := pool.QueryRow(ctx, `SELECT id FROM scopes WHERE scope_type='platform' LIMIT 1`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO resources(scope_id,kind,name) VALUES($1,'PostgreSQL','debug-db') RETURNING id`, scope).Scan(&target); err != nil {
		t.Fatal(err)
	}
	store := inspection.NewStore(pool)
	service := inspection.NewService(store, nil)
	task := inspection.Task{Name: "调试", CreatedBy: "actor", ScopeID: scope, TimeoutSeconds: 120}
	task.ProviderID, task.ModelName = "channel", "debug-model"
	task.TargetResourceIDs = []string{target}
	id, err := store.CreateManualRun(ctx, task, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	user := authorization.WithResourceUseFilter(ctx, authorization.ResourceFilter{ResourceIDs: []string{target}})
	if _, err = service.DebugProgress(user, scope, id, "another", ""); !errors.Is(err, inspection.ErrNotFound) {
		t.Fatalf("foreign user: %v", err)
	}
	if _, err = service.DebugProgress(user, "other", id, "actor", ""); !errors.Is(err, inspection.ErrNotFound) {
		t.Fatalf("foreign scope: %v", err)
	}
	if _, err = service.DebugProgress(authorization.WithResourceUseFilter(ctx, authorization.ResourceFilter{}), scope, id, "actor", ""); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("missing permission: %v", err)
	}
	if p, err := service.DebugProgress(user, scope, id, "actor", ""); err != nil || p.Status != "queued" || p.ExecutorName != "actor" {
		t.Fatalf("queued: %+v %v", p, err)
	}
	var job string
	if err = pool.QueryRow(ctx, `SELECT id FROM inspection_jobs WHERE run_id=$1`, id).Scan(&job); err != nil {
		t.Fatal(err)
	}
	runner := debugRunner(func(ctx context.Context, run inspection.Run, snapshot inspection.Task, targets []string) (inspection.ExecutionResult, error) {
		if snapshot.ProviderID != task.ProviderID || snapshot.ModelName != task.ModelName {
			t.Errorf("model snapshot = %+v", snapshot)
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) < 110*time.Second || snapshot.Timeout() != task.Timeout() || len(targets) != 1 {
			t.Errorf("deadline %v timeout %v targets %v", deadline, snapshot.Timeout(), targets)
		}
		execution := engine.AttemptExecutionID("inspection", run.ID, run.Attempt, "report", 1)
		events := engine.NewPostgresStore(pool)
		for i, event := range []engine.Event{
			{Type: "model.started", Payload: map[string]any{"model_name": "test", "detail": "正在分析当前目标"}},
			{Type: "tool.requested", Payload: map[string]any{"tool": "db_status", "purpose": "检查数据库", "call_id": "db1", "arguments": map[string]any{"password": "private", "name": "db"}}},
			{Type: "tool.completed", Payload: map[string]any{"tool": "db_status", "call_id": "db1", "duration_ms": 23, "output": map[string]any{"token": "private", "state": "ready"}}},
			{Type: "model.started", Payload: map[string]any{"model_name": "test", "detail": "正在分析当前目标"}},
			{Type: "assistant.delta", Payload: map[string]any{"text": `{"level":"info","content":"数据库\n`}},
			{Type: "assistant.delta", Payload: map[string]any{"text": `正常\u4e`}},
		} {
			event.ExecutionID, event.ActorID, event.ScopeID = execution, task.CreatedBy, scope
			event.Timestamp, event.Sequence = time.Now(), int64(i+1)
			if err := events.AppendEvent(ctx, event); err != nil {
				return inspection.ExecutionResult{}, err
			}
		}
		p, err := service.DebugProgress(user, scope, id, "actor", "")
		delta, deltaErr := service.DebugProgress(user, scope, id, "actor", p.Cursor)
		if deltaErr != nil || len(delta.Steps) != 0 || delta.Cursor != p.Cursor {
			t.Fatalf("incremental: %+v %v", delta, deltaErr)
		}
		if err := events.AppendEvent(ctx, engine.Event{ExecutionID: execution, ActorID: task.CreatedBy, ScopeID: scope, Timestamp: time.Now(), Sequence: 7, Type: "assistant.delta", Payload: map[string]any{"text": "00"}}); err != nil {
			t.Fatal(err)
		}
		next, errNext := service.DebugProgress(user, scope, id, "actor", delta.Cursor)
		if errNext != nil || len(next.Steps) != 1 || next.Steps[0].Type != "report" || next.Steps[0].Text != "数据库\n正常一" {
			t.Fatalf("changed draft: %+v %v", next, errNext)
		}
		restarted := inspection.NewService(inspection.NewStore(pool), nil)
		replayed, replayErr := restarted.DebugProgress(user, scope, id, "actor", delta.Cursor)
		if replayErr != nil || len(replayed.Steps) != 1 || replayed.Steps[0].Text != next.Steps[0].Text || replayed.Cursor != next.Cursor {
			t.Fatalf("draft on a different replica: %+v %v", replayed, replayErr)
		}
		for i, event := range []engine.Event{
			{Type: "investigation.updated", Payload: map[string]any{"status": "running", "expert": "数据库", "objective": "排查锁", "task_ref": "investigation_1"}},
			{Type: "investigation.progress", Payload: map[string]any{"event_type": "tool.requested", "expert": "数据库", "detail": map[string]any{"purpose": "查锁"}}},
			{Type: "investigation.updated", Payload: map[string]any{"status": "succeeded", "expert": "数据库", "task_ref": "investigation_1", "result": map[string]any{"facts": []string{"没有阻塞"}}}},
		} {
			event.ExecutionID, event.ActorID, event.ScopeID = execution, task.CreatedBy, scope
			event.Timestamp, event.Sequence = time.Now(), int64(8+i)
			if err := events.AppendEvent(ctx, event); err != nil {
				t.Fatal(err)
			}
		}
		updated, updateErr := service.DebugProgress(user, scope, id, "actor", next.Cursor)
		if updateErr != nil || len(updated.Steps) != 3 || updated.Steps[0].Type != "investigation.requested" || updated.Steps[1].Text != "数据库 · 查锁" || updated.Steps[2].Type != "investigation.completed" || updated.Steps[2].CallID != updated.Steps[0].CallID || !strings.Contains(updated.Steps[2].Output, "没有阻塞") {
			t.Fatalf("delegated trace: %+v %v", updated, updateErr)
		}
		body, _ := json.Marshal(p)
		if err != nil || p.Status != "running" || len(p.Steps) != 5 || p.Steps[4].Text != "数据库\n正常" || strings.Contains(string(body), "private") || p.Steps[1].CallID != "db1" || !strings.Contains(p.Steps[1].Input, "db") || !strings.Contains(p.Steps[2].Output, "ready") || p.Steps[2].Duration == nil || *p.Steps[2].Duration != 23 {
			t.Errorf("live progress: %s %v", body, err)
		}
		return inspection.ExecutionResult{Content: "报告完成", ResultLevel: inspection.ResultInfo, ExecutionIDs: []string{execution}, TargetStates: []inspection.TargetState{{ResourceID: target, Status: "succeeded", ExecutionID: execution, EvidenceIDs: []string{"e1"}}}}, nil
	})
	if claimed, err := inspection.NewWorker(store, runner, "worker", time.Minute).Process(ctx, job); err != nil || !claimed {
		t.Fatalf("worker: %v %v", claimed, err)
	}
	p, err := service.DebugProgress(user, scope, id, "actor", "")
	if err != nil || p.Status != "succeeded" || p.Event == nil || p.Event.Content != "报告完成" || p.Event.Trigger != "debug" || p.Event.ActorID != "actor" || p.Event.ID != id || p.Event.NotificationStatus != "" || len(p.Steps) != 7 {
		t.Fatalf("final: %+v %v", p, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM inspection_events)+(SELECT count(*) FROM inspection_run_notifications)").Scan(&count); err != nil || count != 0 {
		t.Fatalf("debug leaked: %v %v", count, err)
	}
}
