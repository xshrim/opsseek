//go:build integration

package migrations

import (
	"testing"
	"time"

	"opsseek/backend/inspection"
)

func TestInspectionRuleDeliveryStatus(t *testing.T) {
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
	migrate("0022_inspection_details.down")
	migrate("0021_inspection_targets.down")
	migrate("0020_inspection_rule_delivery.down")
	var scope, run string
	must(pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform'").Scan(&scope))
	must(pool.QueryRow(ctx, `INSERT INTO inspection_runs(scope_id,window_start,trigger,status,completed_at,task_snapshot,report_markdown)
		VALUES($1,now(),'manual','succeeded',now(),'{"name":"日报","notification_policy":"never"}','旧正文') RETURNING id`, scope).Scan(&run))
	migrate("0020_inspection_rule_delivery")
	migrate("0021_inspection_targets")
	migrate("0022_inspection_details")
	var preserved bool
	must(pool.QueryRow(ctx, `SELECT content='旧正文' AND evidence='' AND knowledge='' AND reason=''
		FROM inspection_events WHERE id=$1`, run).Scan(&preserved))
	if !preserved {
		t.Fatal("inspection report lost during migration")
	}
	check := func(want string) {
		t.Helper()
		var got string
		must(pool.QueryRow(ctx, `SELECT notification_status FROM inspection_events
			WHERE id=$1 AND task='日报'`, run).Scan(&got))
		if got != want {
			t.Fatalf("notification status %s, want %s", got, want)
		}
	}
	check("skipped")
	exec := func(sql string) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, run)
		must(err)
	}
	exec("UPDATE inspection_runs SET trigger='schedule' WHERE id=$1")
	check("unmatched")
	exec(`WITH channels AS (
		INSERT INTO notification_channels(scope_id,name,kind)
		SELECT scope_id, ch.name, 'webhook' FROM inspection_runs CROSS JOIN (VALUES ('one'),('two')) ch(name)
		WHERE id=$1 RETURNING id,scope_id,name
	) INSERT INTO inspection_run_notifications(run_id,scope_id,channel_id,channel_name)
		SELECT $1,scope_id,id,name FROM channels`)
	check("pending")
	exec("UPDATE inspection_run_notifications SET attempt=1 WHERE run_id=$1")
	check("sending")
	exec("UPDATE inspection_run_notifications SET status='failed' WHERE run_id=$1 AND channel_name='one'")
	check("sending")
	exec("UPDATE inspection_run_notifications SET status='succeeded' WHERE run_id=$1 AND channel_name='two'")
	check("partial_failed")
	exec("UPDATE inspection_run_notifications SET status='succeeded' WHERE run_id=$1")
	check("sent")
	exec("UPDATE inspection_run_notifications SET status='failed' WHERE run_id=$1")
	check("failed")
}

func TestInspectionInfoLevelMigration(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Apply(ctx, pool))
	migrate := func(suffix string) {
		t.Helper()
		sql, err := migrationFiles.ReadFile("sql/0019_inspection_info_level" + suffix + ".sql")
		must(err)
		_, err = pool.Exec(ctx, string(sql))
		must(err)
	}
	migrate(".down")
	var scope, run, rule string
	must(pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform'").Scan(&scope))
	must(pool.QueryRow(ctx, `INSERT INTO inspection_runs(scope_id,window_start,trigger,status,completed_at,task_snapshot)
		VALUES($1,now(),'schedule','succeeded',now(),'{"name":"normal"}') RETURNING id`, scope).Scan(&run))
	_, err := pool.Exec(ctx, `INSERT INTO inspection_attempts(run_id,attempt,error_code,result_level)
		VALUES($1,1,'','normal'),($1,2,'','')`, run)
	must(err)
	must(pool.QueryRow(ctx, `INSERT INTO inspection_notification_rules(scope_id,name,conditions)
		VALUES($1,'normal','[{"field":"level","values":["warning","normal"]},{"field":"labels","values":["normal"]}]')
		RETURNING id`, scope).Scan(&rule))
	check := func(level string) {
		t.Helper()
		var ok bool
		must(pool.QueryRow(ctx, `SELECT e.level=$3 AND e.task='normal'
			AND (SELECT result_level FROM inspection_attempts WHERE run_id=$1 AND attempt=1)=$3
			AND (SELECT result_level FROM inspection_attempts WHERE run_id=$1 AND attempt=2)=''
			AND r.conditions#>>'{0,values,0}'='warning' AND r.conditions#>>'{0,values,1}'=$3
			AND r.conditions#>>'{1,values,0}'='normal'
			FROM inspection_events e CROSS JOIN inspection_notification_rules r WHERE e.id=$1 AND r.id=$2`,
			run, rule, level).Scan(&ok))
		if !ok {
			t.Fatalf("unexpected migrated data for level %q", level)
		}
	}
	check("normal")
	migrate("")
	check("info")
	migrate(".down")
	check("normal")
}

func TestInspectionDeliveryAndHistoryRoundTrip(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Apply(ctx, pool))
	for _, name := range []string{"0014_inspection_attempts.down", "0012_inspection_history.down", "0011_inspection_delivery.down", "0011_inspection_delivery", "0012_inspection_history", "0014_inspection_attempts"} {
		b, err := migrationFiles.ReadFile("sql/" + name + ".sql")
		must(err)
		_, err = pool.Exec(ctx, string(b))
		must(err)
	}
	var scope, ch string
	must(pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform'").Scan(&scope))
	must(pool.QueryRow(ctx, `INSERT INTO notification_channels(scope_id,name,kind,rate_limit_per_minute) VALUES($1,'quota','webhook',1) RETURNING id`, scope).Scan(&ch))
	s := inspection.NewStore(pool)
	rule, err := s.CreateNotificationRule(ctx, inspection.NotificationRule{Name: "rule", ScopeID: scope, Status: "active", Conditions: []inspection.RuleCondition{}, ActiveDays: []string{}, ActiveDates: []string{}, Targets: []inspection.NotificationTarget{{ChannelID: ch, Enabled: true, SubjectTemplate: "{{.task}}", BodyTemplate: "message", BodyFormat: "plain"}}})
	must(err)
	rule.Name = "changed"
	_, err = s.UpdateNotificationRule(ctx, rule)
	must(err)
	page, err := s.ListNotificationRulesPage(ctx, scope, "message", 1, 10)
	must(err)
	if len(page.Items) != 1 || page.Items[0].Name != "changed" || len(page.Items[0].Targets) != 1 {
		t.Fatal(page)
	}
	type result struct {
		claimed bool
		err     error
	}
	results := make(chan result, 2)
	var ids [2]string
	for i := range ids {
		must(pool.QueryRow(ctx, `WITH r AS (INSERT INTO inspection_runs(scope_id,window_start,trigger,task_snapshot) VALUES($1,now(),'schedule','{}') RETURNING id)
 INSERT INTO inspection_run_notifications(run_id,scope_id,channel_id,config_version) SELECT r.id,$1,$2,1 FROM r RETURNING id`, scope, ch).Scan(&ids[i]))
	}
	// Avoid starting the race on a minute boundary.
	_, err = pool.Exec(ctx, "SELECT pg_sleep(greatest(0,60.02-extract(second FROM clock_timestamp()))) WHERE extract(second FROM clock_timestamp())>58")
	must(err)
	for _, id := range ids {
		go func() {
			j, ok, err := s.ClaimNotification(ctx, id, "worker", time.Minute)
			if ok {
				err = s.StartNotificationAttempt(ctx, j, "worker", "quota", "webhook", nil)
				if err == inspection.ErrChannelLimit {
					ok = false
					err = nil
				}
			}
			results <- result{ok, err}
		}()
	}
	first, second := <-results, <-results
	must(first.err)
	must(second.err)
	if first.claimed == second.claimed {
		t.Fatal("expected exactly one delivery")
	}
	var delayed string
	must(pool.QueryRow(ctx, "SELECT id FROM inspection_run_notifications WHERE status='queued' AND attempt=0 AND available_at>now() AND available_at=date_trunc('minute',now())+interval '1 minute'").Scan(&delayed))
	api := inspection.NewStore(pool)
	if err := api.ReserveChannelTest(ctx, ch); err != inspection.ErrChannelLimit {
		t.Fatalf("test quota: %v", err)
	}
	var other string
	must(pool.QueryRow(ctx, `INSERT INTO notification_channels(scope_id,name,kind) VALUES($1,'other','webhook') RETURNING id`, scope).Scan(&other))
	must(api.ReserveChannelTest(ctx, other))
	must(api.ReserveChannelTest(ctx, other))
	must(api.ReserveChannelDraftTest(ctx, scope, "webhook"))
	_, err = pool.Exec(ctx, "UPDATE notification_draft_test_limits SET attempts=1000 WHERE scope_id=$1", scope)
	must(err)
	if err := s.ReserveChannelDraftTest(ctx, scope, "webhook"); err != inspection.ErrChannelLimit {
		t.Fatalf("draft quota: %v", err)
	}
	must(s.ReserveChannelDraftTest(ctx, scope, "mail"))
	_, err = pool.Exec(ctx, "UPDATE notification_draft_test_limits SET window_started_at=window_started_at-interval '1 minute'")
	must(err)
	must(api.ReserveChannelDraftTest(ctx, scope, "webhook"))
	_, err = pool.Exec(ctx, "UPDATE notification_channel_limits SET window_started_at=window_started_at-interval '1 minute' WHERE channel_id=$1", ch)
	must(err)
	_, err = pool.Exec(ctx, "UPDATE inspection_run_notifications SET available_at=now() WHERE id=$1", delayed)
	must(err)
	job, ok, err := s.ClaimNotification(ctx, delayed, "worker", time.Minute)
	must(err)
	if !ok || job.Attempt != 1 {
		t.Fatal(job)
	}
	must(s.StartNotificationAttempt(ctx, job, "worker", "quota", "webhook", nil))
	must(s.FinishNotification(ctx, job, "worker", &inspection.WebhookError{Status: 429, RetryAfter: 2 * time.Minute}))
	var seconds int
	must(pool.QueryRow(ctx, "SELECT extract(epoch FROM available_at-updated_at)::int FROM inspection_run_notifications WHERE id=$1 AND status='queued'", job.ID).Scan(&seconds))
	if seconds != 120 {
		t.Fatal(seconds)
	}
	if _, ok, err := s.ClaimNotification(ctx, job.ID, "early", time.Minute); err != nil || ok {
		t.Fatal(ok, err)
	}
}
