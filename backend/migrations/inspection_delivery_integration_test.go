//go:build integration

package migrations

import (
	"testing"
	"time"

	"opsseek/backend/inspection"
)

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
	rule, err := s.CreateNotificationRule(ctx, inspection.NotificationRule{Name: "rule", ScopeID: scope, Status: "active", Conditions: []inspection.RuleCondition{}, ActiveDays: []string{}, ActiveDates: []string{}, ChannelTemplates: []inspection.RuleChannelTemplate{{ChannelID: ch, SubjectTemplate: "{{task}}", BodyTemplate: "message", BodyFormat: "plain"}}})
	must(err)
	rule.Name = "changed"
	_, err = s.UpdateNotificationRule(ctx, rule)
	must(err)
	page, err := s.ListNotificationRulesPage(ctx, scope, "message", 1, 10)
	must(err)
	if len(page.Items) != 1 || page.Items[0].Name != "changed" || len(page.Items[0].ChannelTemplates) != 1 {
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
 INSERT INTO inspection_run_notifications(run_id,scope_id,channel_id) SELECT r.id,$1,$2 FROM r RETURNING id`, scope, ch).Scan(&ids[i]))
	}
	for _, id := range ids {
		go func() { _, ok, err := s.ClaimNotification(ctx, id, "worker", time.Minute); results <- result{ok, err} }()
	}
	first, second := <-results, <-results
	must(first.err)
	must(second.err)
	if first.claimed == second.claimed {
		t.Fatal("expected exactly one delivery")
	}
	var delayed string
	must(pool.QueryRow(ctx, "SELECT id FROM inspection_run_notifications WHERE status='queued' AND attempt=0 AND available_at>now()").Scan(&delayed))
	if err := s.ReserveChannelTest(ctx, ch); err != inspection.ErrChannelLimit {
		t.Fatalf("test quota: %v", err)
	}
	_, err = pool.Exec(ctx, "UPDATE notification_channel_limits SET window_started_at=now()-interval '2 minutes'")
	must(err)
	_, err = pool.Exec(ctx, "UPDATE inspection_run_notifications SET available_at=now() WHERE id=$1", delayed)
	must(err)
	job, ok, err := s.ClaimNotification(ctx, delayed, "worker", time.Minute)
	must(err)
	if !ok || job.Attempt != 1 {
		t.Fatal(job)
	}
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
