//go:build integration

package migrations

import (
	"context"
	"errors"
	"testing"
	"time"

	"opsseek/backend/authorization"
	"opsseek/backend/inspection"
)

func TestNotificationUpgradeAndPartialRouting(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Apply(ctx, pool))
	migrate := func(name string) {
		t.Helper()
		sql, err := migrationFiles.ReadFile("sql/" + name + ".sql")
		must(err)
		_, err = pool.Exec(ctx, string(sql))
		must(err)
	}
	migrate("0040_notification_channel_connection_test.down")
	migrate("0039_notification_target_tags.down")
	migrate("0038_history_retention.down")
	migrate("0037_inspection_collaboration.down")
	migrate("0036_notification_recovery.down")
	migrate("0035_inspection_token_estimates.down")
	migrate("0034_notification_outbox.down")
	migrate("0033_notification_versions.down")
	var scope, rule string
	must(pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform'").Scan(&scope))
	must(pool.QueryRow(ctx, `INSERT INTO inspection_notification_rules(scope_id,name,active_start,active_end) VALUES($1,'night','22:00','02:00') RETURNING id`, scope).Scan(&rule))
	migrate("0033_notification_versions")
	migrate("0034_notification_outbox")
	migrate("0035_inspection_token_estimates")
	migrate("0036_notification_recovery")
	migrate("0037_inspection_collaboration")
	migrate("0038_history_retention")
	migrate("0039_notification_target_tags")
	migrate("0040_notification_channel_connection_test")
	store := inspection.NewStore(pool)
	saved, err := store.GetNotificationRule(ctx, scope, rule)
	must(err)
	if len(saved.ActiveRanges) != 1 || saved.ActiveRanges[0].Start != "22:00" || saved.ActiveRanges[0].End != "02:00" {
		t.Fatalf("lost schedule %+v", saved)
	}
	saved.ActiveRanges = nil
	for _, name := range []string{"valid", "moved", "collision"} {
		var channel string
		must(pool.QueryRow(ctx, "INSERT INTO notification_channels(scope_id,name,kind) VALUES($1,$2,'webhook') RETURNING id", scope, name).Scan(&channel))
		tags := map[string]string{"task": "{{.task}}"}
		if name == "collision" {
			tags = map[string]string{"scheduled": "a", "{{.task}}": "b"}
		}
		saved.Targets = append(saved.Targets, inspection.NotificationTarget{Enabled: true, ChannelID: channel, BodyFormat: "plain", SubjectTemplate: "test", BodyTemplate: "{{.content}}", Tags: tags})
	}
	_, err = store.UpdateNotificationRule(ctx, saved)
	must(err)
	if _, err = store.UpdateNotificationRuleMetadata(ctx, saved); err != inspection.ErrConflict {
		t.Fatalf("stale update: %v", err)
	}
	var run string
	must(pool.QueryRow(ctx, `INSERT INTO inspection_runs(scope_id,window_start,trigger,status,completed_at,task_snapshot,content)
 VALUES($1,now(),'schedule','succeeded',now(),'{"name":"scheduled"}','result') RETURNING id`, scope).Scan(&run))
	_, err = pool.Exec(ctx, "INSERT INTO inspection_notification_outbox(run_id) VALUES($1)", run)
	must(err)
	_, err = pool.Exec(ctx, "INSERT INTO scopes(id,scope_type,parent_scope_id) VALUES('child','team',$1)", scope)
	must(err)
	_, err = pool.Exec(ctx, "UPDATE notification_channels SET scope_id='child' WHERE name='moved'")
	must(err)
	claimed, err := store.DispatchNotification(ctx)
	must(err)
	if !claimed {
		t.Fatal("missing event")
	}
	var queued, failed int
	must(pool.QueryRow(ctx, `SELECT
 count(*) FILTER (WHERE channel_name='valid' AND status='queued' AND tags='{"task":"scheduled"}'),
 count(*) FILTER (WHERE channel_name='collision' AND status='failed' AND error_message LIKE '通知标签%' AND tags='{}')
 FROM inspection_run_notifications WHERE run_id=$1`, run).Scan(&queued, &failed))
	if queued != 1 || failed != 1 {
		t.Fatalf("tag rendering should fail only the affected target, queued=%d failed=%d", queued, failed)
	}
	_, err = pool.Exec(ctx, "UPDATE inspection_run_notifications SET status='succeeded' WHERE run_id=$1 AND status='queued'", run)
	must(err)
	var status string
	var skipped int
	must(pool.QueryRow(ctx, `SELECT notification_status,(SELECT count(*) FROM inspection_run_notifications
 WHERE run_id=$1 AND status='skipped' AND attempt=0 AND error_message<>'' AND message='' AND tags='{}') FROM inspection_events WHERE id=$1`, run).Scan(&status, &skipped))
	if skipped != 1 || status != "partial_failed" {
		t.Fatalf("skipped=%d status=%s", skipped, status)
	}

	// Exhaustion is a notification failure. The successful report remains accessible.
	must(pool.QueryRow(ctx, `INSERT INTO inspection_runs(scope_id,window_start,trigger,status,completed_at,task_snapshot,content)
 VALUES($1,now(),'schedule','succeeded',now(),'{"name":"retry"}','retained') RETURNING id`, scope).Scan(&run))
	_, err = pool.Exec(ctx, "INSERT INTO inspection_notification_outbox(run_id,attempts) VALUES($1,5)", run)
	must(err)
	_, err = pool.Exec(ctx, "ALTER TABLE inspection_run_notifications ADD CONSTRAINT reject_route CHECK(false) NOT VALID")
	must(err)
	if ok, err := store.DispatchNotification(ctx); !ok || err == nil {
		t.Fatal("expected terminal notification failure")
	}
	var retained bool
	must(pool.QueryRow(ctx, `SELECT notification_status='failed' AND content='retained' AND status='succeeded' FROM inspection_events WHERE id=$1`, run).Scan(&retained))
	if !retained {
		t.Fatal("delivery failure changed report")
	}
	if ok, err := store.DispatchNotification(ctx); ok || err != nil {
		t.Fatal("exhausted notification was retried")
	}
	svc := inspection.NewService(store, nil)
	grant := func(p authorization.Permission) authorization.ScopeFilter {
		return authorization.ScopeFilter{Permission: p, ScopeIDs: []string{scope}}
	}
	viewer := authorization.WithScopeFilter(ctx, grant(authorization.InspectionManage))
	viewer = authorization.WithCapabilityFilter(viewer, grant(authorization.NotificationDeliveryRead))
	if err = svc.RedispatchNotification(viewer, scope, run); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatal(err)
	}
	operator := authorization.WithCapabilityFilter(viewer, grant(authorization.NotificationRetry))
	history, err := svc.EventNotifications(operator, scope, run, 1, 10)
	must(err)
	if !history.CanRedispatch {
		t.Fatal("missing redispatch permission")
	}
	must(svc.RedispatchNotification(operator, scope, run))
	if err = svc.RedispatchNotification(operator, scope, run); !errors.Is(err, inspection.ErrConflict) {
		t.Fatal("duplicate redispatch", err)
	}
	_, err = pool.Exec(ctx, "ALTER TABLE inspection_run_notifications DROP CONSTRAINT reject_route")
	must(err)

	// Block creation after the claim until the caller's deadline has elapsed.
	blocker, err := pool.Begin(ctx)
	must(err)
	defer blocker.Rollback(ctx)
	_, err = blocker.Exec(ctx, "LOCK TABLE inspection_run_notifications IN ACCESS EXCLUSIVE MODE")
	must(err)
	short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if ok, err := store.DispatchNotification(short); !ok || err == nil || short.Err() == nil {
		t.Fatal("expected dispatch timeout", ok, err)
	}
	must(blocker.Rollback(ctx))
	var deferred bool
	must(pool.QueryRow(ctx, `SELECT attempts=1 AND available_at>clock_timestamp() FROM inspection_notification_outbox WHERE run_id=$1`, run).Scan(&deferred))
	if !deferred {
		t.Fatal("timeout bypassed retry backoff")
	}
	_, err = pool.Exec(ctx, "UPDATE inspection_notification_outbox SET available_at=now() WHERE run_id=$1", run)
	must(err)
	if ok, err := store.DispatchNotification(ctx); !ok || err != nil {
		t.Fatal(ok, err)
	}
	history, err = svc.EventNotifications(operator, scope, run, 1, 10)
	must(err)
	if history.CanRedispatch || history.Total != 3 || history.SkipReason != "" {
		t.Fatalf("recovered notification: %+v", history)
	}
	if err = svc.RedispatchNotification(operator, scope, run); !errors.Is(err, inspection.ErrConflict) {
		t.Fatal("redispatched after success", err)
	}

}

func TestDispatchMultipleBatchesAndRecipients(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var run string
	if err := pool.QueryRow(ctx, `WITH channel AS (
 INSERT INTO notification_channels(scope_id,name,kind)
 SELECT id,'bulk','webhook' FROM scopes WHERE scope_type='platform' RETURNING id,scope_id
 ), rules AS (
 INSERT INTO inspection_notification_rules(scope_id,name) SELECT scope_id,'rule-'||n FROM channel CROSS JOIN generate_series(1,33) n RETURNING id
 ), targets AS (
 INSERT INTO inspection_notification_rule_channels(rule_id,channel_id,subject_template,body_template,recipients)
 SELECT r.id,c.id,'subject','{{.content}}',ARRAY['a','b','@team'] FROM rules r CROSS JOIN channel c
 ), event AS (
 INSERT INTO inspection_runs(scope_id,window_start,trigger,status,completed_at,task_snapshot,content)
 SELECT scope_id,now(),'schedule','succeeded',clock_timestamp(),'{"name":"scheduled"}','report' FROM channel RETURNING id
 ) INSERT INTO inspection_notification_outbox(run_id) SELECT id FROM event RETURNING run_id`).Scan(&run); err != nil {
		t.Fatal(err)
	}
	if claimed, err := inspection.NewStore(pool).DispatchNotification(ctx); !claimed || err != nil {
		t.Fatal(claimed, err)
	}
	var queued, missing, total int
	if err := pool.QueryRow(ctx, `SELECT count(*),
 count(*) FILTER(WHERE status='queued' AND message='report' AND cardinality(recipients)=1 AND recipients[1]=(ARRAY['a','b'])[recipient_position]),
 count(*) FILTER(WHERE status='failed' AND recipient_position=3 AND cardinality(recipients)=0 AND error_message LIKE '%团队负责人%')
 FROM inspection_run_notifications WHERE run_id=$1`, run).Scan(&total, &queued, &missing); err != nil {
		t.Fatal(err)
	}
	if total != 99 || queued != 66 || missing != 33 {
		t.Fatalf("total=%d queued=%d missing=%d", total, queued, missing)
	}
}
