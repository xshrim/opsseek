//go:build integration

package migrations

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/expert"
	"opsseek/backend/inspection"
	"opsseek/backend/skill"
)

func TestCapabilityVersionLifecycle(t *testing.T) {
	pool := integrationPool(t)
	ctx := context.Background()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var scope string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM scopes WHERE scope_type='platform' LIMIT 1`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	skills := skill.NewService(skill.NewStore(pool), skill.NewCatalog(pool), nil)
	doc := func(body string) []skill.FileInput {
		return []skill.FileInput{{Path: "SKILL.md", Content: []byte("---\nname: sample\ndescription: 测试技能\nmetadata:\n  version: 0.1.0\n---\n" + body)}}
	}
	versions, err := skills.Import(ctx, "", skill.ImportInput{ScopeID: scope, Filename: "SKILL.md", Content: doc("初始内容")[0].Content, Selections: []skill.ImportSelection{{Root: "."}}})
	if err != nil {
		t.Fatal(err)
	}
	v := versions[0]
	if _, err = skills.Publish(ctx, "", v.SkillID, v.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err = skills.UpdateVersion(ctx, "", skill.VersionPatch{SkillID: v.SkillID, VersionID: v.ID, Files: doc("已发布版本不可编辑")}); err == nil {
		t.Fatal("edited a published version")
	}
	copy, err := skills.Copy(ctx, "", v.ID, scope, "independent-copy")
	if err != nil {
		t.Fatal(err)
	}
	if refs, err := skills.References(ctx, v.SkillID, v.ID); err != nil || len(refs) != 0 {
		t.Fatalf("copy locked original: %v %v", refs, err)
	}
	second := doc("第二版")
	second[0].Content = []byte(strings.Replace(string(second[0].Content), "0.1.0", "0.2.0", 1))
	v2, err := skills.CreateVersion(ctx, "", skill.CreateVersionInput{SkillID: v.SkillID, Files: second})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = skills.Publish(ctx, "", v.SkillID, v2.ID, ""); err != nil {
		t.Fatal(err)
	}
	denied := authorization.WithScopeFilter(ctx, authorization.ScopeFilter{})
	if err = skills.DeleteVersion(denied, v.SkillID, v2.ID); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("delete permission: %v", err)
	}
	var session string
	if err = pool.QueryRow(ctx, `INSERT INTO diagnosis_sessions(scope_id,title,status) VALUES($1::text,'引用测试','queued') RETURNING id::text`, scope).Scan(&session); err != nil {
		t.Fatal(err)
	}
	var pinned string
	if err = pool.QueryRow(ctx, `INSERT INTO diagnosis_messages(session_id,role,content,metadata) VALUES($1::text,'user','测试',jsonb_build_object('skill_id',$2::text)) RETURNING metadata->>'skill_version_id'`, session, v.SkillID).Scan(&pinned); err != nil || pinned != v2.ID {
		t.Fatalf("latest pin %q %v", pinned, err)
	}
	privateCtx := authorization.WithScopeFilter(ctx, authorization.ScopeFilter{ScopeIDs: []string{scope}, SubjectID: "another-user"})
	refs, err := skills.References(privateCtx, v.SkillID, v2.ID)
	if err != nil || len(refs) != 1 || refs[0].ID != "" || refs[0].Name == "引用测试" {
		t.Fatalf("private session disclosed: %v %v", refs, err)
	}
	var followup string
	if err = pool.QueryRow(ctx, `INSERT INTO diagnosis_messages(session_id,role,content) VALUES($1::text,'user','继续') RETURNING id::text`, session).Scan(&followup); err != nil {
		t.Fatal(err)
	}
	var pinnedVersion string
	if err = pool.QueryRow(ctx, `UPDATE diagnosis_messages SET metadata=metadata||jsonb_build_object('skill_id',$2::text,'skill_version_id',$3::text) WHERE id=$1::text RETURNING metadata->>'skill_version_id'`, followup, v.SkillID, v2.ID).Scan(&pinnedVersion); err != nil || pinnedVersion != v2.ID {
		t.Fatalf("execution version lost in followup: %v %v", pinnedVersion, err)
	}
	if err = skills.DeleteVersion(ctx, v.SkillID, v2.ID); err == nil {
		t.Fatal("deleted configured version")
	}
	if _, err = skills.UpdateVersion(ctx, "", skill.VersionPatch{SkillID: v.SkillID, VersionID: v2.ID, Files: doc("不能覆盖")}); err == nil {
		t.Fatal("edited configured version")
	}
	if _, err = pool.Exec(ctx, `DELETE FROM diagnosis_sessions WHERE id=$1::text`, session); err != nil {
		t.Fatal(err)
	}
	plan, err := skills.ResolvePlan(ctx, scope, v.SkillID, v2.ID)
	if err != nil {
		t.Fatal(err)
	}
	events := engine.NewPostgresStore(pool)
	activation := engine.Event{ExecutionID: "lifecycle", Sequence: 1, Type: "execution.skill.skipped", Timestamp: time.Now(), Payload: map[string]any{"skill_id": v.SkillID, "skill_version_id": v2.ID, "content_sha256": plan.ContentSHA256}}
	if err = events.AppendEvent(ctx, activation); err != nil {
		t.Fatal(err)
	}
	if refs, _ := skills.References(ctx, v.SkillID, v2.ID); len(refs) != 0 {
		t.Fatal("skipped candidate counted as use")
	}
	activation.Type = "execution.skill.activated"
	activation.Sequence = 2
	if err = events.AppendEvent(ctx, activation); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `DELETE FROM engine_execution_events WHERE execution_id='lifecycle'`); err != nil {
		t.Fatal(err)
	}
	if err = skills.DeleteVersion(ctx, v.SkillID, v2.ID); err == nil {
		t.Fatal("event retention lost execution reference")
	}
	if err = skills.Delete(ctx, v.SkillID); err == nil {
		t.Fatal("deleted skill with used version")
	}
	if err = skills.DeleteVersion(ctx, v.SkillID, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = skills.GetVersion(ctx, v.ID); err == nil {
		t.Fatal("deleted version remains readable")
	}
	if _, err = skills.GetVersion(ctx, copy.ID); err != nil {
		t.Fatal("deleting source lost independent copy", err)
	}
	copiedFiles := []skill.FileInput{{Path: "SKILL.md", Content: []byte(strings.Replace(string(doc("独立副本仍可修改")[0].Content), "name: sample", "name: independent-copy", 1))}}
	if _, err = skills.UpdateVersion(ctx, "", skill.VersionPatch{SkillID: copy.SkillID, VersionID: copy.ID, SourceVersionID: copy.SourceVersionID, Files: copiedFiles}); err != nil {
		t.Fatal("source deletion locked copy", err)
	}
	list, err := skills.ListSkills(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.ID == v.SkillID && s.ReferenceCount != 1 {
			t.Fatalf("reference count = %d", s.ReferenceCount)
		}
	}
	if _, err = skills.Publish(ctx, "", copy.SkillID, copy.ID, ""); err != nil {
		t.Fatal(err)
	}
	before, err := skills.ResolvePlan(ctx, scope, copy.SkillID, copy.ID)
	if err != nil {
		t.Fatal(err)
	}
	staleHash := strings.Repeat("0", len(before.ContentSHA256))
	if err = events.AppendEvent(ctx, engine.Event{ExecutionID: "stale", Sequence: 1, Type: "execution.skill.activated", Timestamp: time.Now(), Payload: map[string]any{"skill_id": copy.SkillID, "skill_version_id": copy.ID, "content_sha256": staleHash}}); err == nil {
		t.Fatal("accepted stale content")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO capability_uses(kind,object_id,version_id,execution_id) VALUES('skill',$1,$2,'concurrent')`, copy.SkillID, copy.ID); err != nil {
		t.Fatal(err)
	}
	deleted := make(chan error, 1)
	go func() { deleted <- skills.DeleteVersion(ctx, copy.SkillID, copy.ID) }()
	select {
	case err := <-deleted:
		t.Fatalf("delete raced past reference transaction: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-deleted:
		if err == nil {
			t.Fatal("concurrent reference lost")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("delete remained blocked")
	}

	catalog := expert.NewExpertCatalog(pool)
	experts := expert.NewService(expert.NewVersionStore(pool), catalog)
	e, err := experts.CreateExpert(ctx, expert.ExpertInput{ScopeID: scope, ID: "lifecycle", Name: "测试专家", Tags: []string{}, Config: map[string]any{"version": 1, "description": "初始", "enabled": true}})
	if err != nil {
		t.Fatal(err)
	}
	evs, err := experts.ListVersions(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	ev := evs[0]
	if _, err = experts.PublishVersion(ctx, e.ID, ev.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = experts.UpdateVersion(ctx, e.ID, ev.ID, map[string]any{"version": 1, "description": "修改", "enabled": true}); err != nil {
		t.Fatalf("unused published expert could not be updated: %v", err)
	}
	group, err := experts.CreateExpertGroup(ctx, expert.ExpertGroupInput{ScopeID: scope, ID: "group", Name: "测试组", Tags: []string{}, Config: map[string]any{"version": 1, "description": "汇总", "enabled": true}})
	if err != nil {
		t.Fatal(err)
	}
	members := []expert.ExpertGroupMember{{ExpertID: e.ID, ExpertVersionID: ev.ID, Responsibility: "检查"}}
	gv, err := experts.CreateExpertGroupVersion(ctx, "", group.ID, map[string]any{"version": 1, "description": "汇总", "enabled": true}, members)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = experts.PublishExpertGroupVersion(ctx, group.ID, gv.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = experts.UpdateVersion(ctx, e.ID, ev.ID, map[string]any{"version": 1, "description": "不能改", "enabled": true}); err == nil {
		t.Fatal("edited expert used by group")
	}
	if err = experts.Delete(denied, "expert_group", group.ID, gv.ID); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("group deletion permission: %v", err)
	}
	if _, err = experts.UpdateGroupVersion(denied, group.ID, gv.ID, map[string]any{"version": 1, "description": "越权", "enabled": true}, members); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("group update permission: %v", err)
	}
	if err = experts.Delete(ctx, "expert_group", group.ID, gv.ID); err != nil {
		t.Fatal(err)
	}
	if err = experts.Delete(ctx, "expert", e.ID, ev.ID); err != nil {
		t.Fatal(err)
	}
	if err = experts.Delete(ctx, "expert", e.ID, ""); err != nil {
		t.Fatal(err)
	}
}

func TestInspectionDeletePreservesRuns(t *testing.T) {
	pool := integrationPool(t)
	ctx := context.Background()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var scope string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM scopes WHERE scope_type='platform' LIMIT 1`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	store := inspection.NewStore(pool)
	task, err := store.CreateTask(ctx, inspection.Task{ScopeID: scope, Name: "任务", Description: "测试", Cron: "* * * * *", Status: inspection.TaskActive, ProviderID: "channel", ModelName: "model", TimeoutSeconds: 60, MaxTokens: 1000, MaxToolCalls: 2}, "")
	if err != nil {
		t.Fatal(err)
	}
	var target string
	if err := pool.QueryRow(ctx, `INSERT INTO resources(scope_id,kind,name) VALUES($1,'PostgreSQL','inspection-history') RETURNING id`, scope).Scan(&target); err != nil {
		t.Fatal(err)
	}
	task.TargetResourceIDs = []string{target}
	task, err = store.UpdateTask(ctx, task, "")
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.CreateManualRun(ctx, task, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var jobID string
	if err := pool.QueryRow(ctx, `SELECT id FROM inspection_jobs WHERE run_id=$1`, first).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	job, ok, err := store.ClaimJob(ctx, jobID, "worker", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim %v %v", ok, err)
	}
	task.Retries = 1
	third, err := store.CreateManualRun(ctx, task, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	var lost string
	if err = pool.QueryRow(ctx, "SELECT id FROM inspection_jobs WHERE run_id=$1", third).Scan(&lost); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.ClaimJob(ctx, lost, "lost", time.Minute); err != nil || !ok {
		t.Fatal(err)
	}
	second, err := store.CreateManualRun(ctx, task, time.Now().Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	deleter := store.(interface {
		DeleteTask(context.Context, string, string) error
	})
	if err = deleter.DeleteTask(ctx, scope, task.ID); err != nil {
		t.Fatal(err)
	}
	if tasks, err := store.ListTasksPage(ctx, scope, inspection.TaskFilter{}, 1, 10); err != nil || len(tasks.Items) != 0 || tasks.Total != 0 {
		t.Fatalf("deleted task visible %v %v", tasks, err)
	}
	if run, _, _, err := store.GetRun(ctx, second); err != nil || run.Status != inspection.RunCancelled || len(run.TargetStates) != 1 || run.TargetStates[0].Status != "cancelled" {
		t.Fatalf("queued run not cancelled %v %v", run, err)
	}
	if _, err = pool.Exec(ctx, "UPDATE inspection_jobs SET lease_expires_at=now()-interval '1 minute' WHERE id=$1", lost); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.ClaimJob(ctx, lost, "new", time.Minute); err != nil || ok {
		t.Fatalf("resumed deleted task %v %v", ok, err)
	}
	var lostCount int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM inspection_attempts WHERE run_id=$1 AND attempt=1 AND error_code='lease_expired'", third).Scan(&lostCount); err != nil || lostCount != 1 {
		t.Fatal(lostCount, err)
	}
	if run, _, _, err := store.GetRun(ctx, third); err != nil || run.Status != inspection.RunCancelled {
		t.Fatal(run, err)
	}
	if err = store.CompleteRun(ctx, job, inspection.ExecutionResult{ReportMarkdown: "已完成", ResultLevel: inspection.ResultNormal,
		NotificationRequested: true, NotificationReason: "按需通知",
		TargetStates: []inspection.TargetState{{ResourceID: target, Status: "succeeded", ExecutionID: "test-execution", EvidenceIDs: []string{"test-evidence"}}}}, nil); err != nil {
		t.Fatal(err)
	}
	if run, _, _, err := store.GetRun(ctx, first); err != nil || run.ReportMarkdown != "已完成" || run.Status != inspection.RunSucceeded || !run.NotificationRequested || run.NotificationReason != "按需通知" {
		t.Fatalf("lost report %v %v", run, err)
	}
	var delivered bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM inspection_run_notifications WHERE run_id=$1)", first).Scan(&delivered); err != nil || delivered {
		t.Fatalf("manual run queued a notification: %v %v", delivered, err)
	}
	if _, err = store.CreateManualRun(ctx, task, time.Now()); err == nil {
		t.Fatal("deleted task ran again")
	}
	if created, err := store.ScheduleDue(ctx, time.Now().Add(time.Hour)); err != nil || created != 0 {
		t.Fatalf("deleted task scheduled again: %d, %v", created, err)
	}
}
