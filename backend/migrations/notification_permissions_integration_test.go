//go:build integration

package migrations

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"opsseek/backend/authorization"
	"opsseek/backend/inspection"
	"opsseek/backend/notification"
	"opsseek/backend/secret"
)

func TestNotificationPermissionsAndInheritance(t *testing.T) {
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
		sql, err := migrationFiles.ReadFile("sql/" + name + ".sql")
		must(err)
		_, err = pool.Exec(ctx, string(sql))
		must(err)
	}
	migrate("0041_notification_open_ended_validity.down")
	migrate("0032_notification_rule_valid_from.down")
	migrate("0031_notification_rule_valid_until.down")
	migrate("0030_notification_rule_labels.down")
	migrate("0026_notification_schedules.down")
	migrate("0025_notification_channel_inheritance.down")
	migrate("0024_notification_permissions.down")
	migrate("0024_notification_permissions")
	var root string
	must(pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform'").Scan(&root))
	_, err := pool.Exec(ctx, `INSERT INTO scopes(id,scope_type,parent_scope_id) VALUES('team','team',$1),('other','team',$1),('project','project','team')`, root)
	must(err)
	cipher, err := secret.NewLocalEncryptor(make([]byte, 32))
	must(err)
	store := inspection.NewStore(pool)
	svc := inspection.NewService(store, nil).WithNotificationSecurity(cipher, notification.DefaultProviderRegistry())
	grant := func(p authorization.Permission, ids ...string) authorization.ScopeFilter {
		return authorization.ScopeFilter{Permission: p, ScopeIDs: ids}
	}
	primary := func(p authorization.Permission, ids ...string) context.Context {
		return authorization.WithScopeFilter(ctx, grant(p, ids...))
	}
	admin := primary(authorization.NotificationChannelManage, root, "team", "other", "project")
	config := map[string]string{"url": "http://example.invalid/notify"}
	ch, err := svc.CreateConfiguredChannel(admin, inspection.NotificationChannel{ScopeID: root, Name: "channel", Kind: "webhook"}, config)
	must(err)
	// A local channel from 0024 becomes inheritable on upgrade.
	if _, err = store.GetAccessibleConfiguredChannel(ctx, ch.ID, "project"); !errors.Is(err, inspection.ErrNotFound) {
		t.Fatalf("expected a local channel before upgrade, got %v", err)
	}
	migrate("0029_notification_channel_minute_limits.down")
	migrate("0027_notification_channel_settings.down")
	var legacyID string
	must(pool.QueryRow(ctx, "INSERT INTO notification_channels(scope_id,name,kind,rate_limit_per_minute,deleted_at) VALUES($1,'legacy quota','webhook',123,now()) RETURNING id", root).Scan(&legacyID))
	_, err = pool.Exec(ctx, "DELETE FROM schema_migrations WHERE version IN (25,26,27,29,30,31,32,41)")
	must(err)
	must(Apply(ctx, pool))
	upgraded, err := store.GetConfiguredChannel(ctx, ch.ID, root)
	must(err)
	if upgraded.Channel.RateLimitPerMinute != 1000 || upgraded.Channel.Labels == nil || len(upgraded.Channel.Labels) != 0 {
		t.Fatal("expected 1000 per minute and empty labels after upgrade")
	}
	var preservedRate int
	must(pool.QueryRow(ctx, "SELECT rate_limit_per_minute FROM notification_channels WHERE id=$1", legacyID).Scan(&preservedRate))
	if preservedRate != 123 {
		t.Fatalf("custom quota changed to %d", preservedRate)
	}
	read := primary(authorization.NotificationRead, root, "team", "project", "other")
	checkVisible := func(scope string, want int) {
		t.Helper()
		items, err := svc.ListChannelsPage(read, scope, "", 0, 0)
		must(err)
		if len(items.Items) != want {
			t.Fatalf("%s got %d channels", scope, len(items.Items))
		}
		for _, item := range items.Items {
			if item.Config != nil || item.Inherited != (scope != root && scope != item.ScopeID) {
				t.Fatal("unexpected configuration or inheritance flag in summary")
			}
		}
	}
	checkVisible(root, 1)
	checkVisible("team", 1)
	checkVisible("project", 1)
	checkVisible("other", 1)
	teamChannel, err := svc.CreateConfiguredChannel(admin, inspection.NotificationChannel{ScopeID: "team", Name: "team channel", Kind: "webhook", Labels: map[string]string{" env ": " prod ", "oncall": ""}}, config)
	must(err)
	checkVisible(root, 2)
	rootOnly := primary(authorization.NotificationRead, root)
	local, err := svc.ListChannelsPage(rootOnly, root, "", 1, 10)
	must(err)
	if local.Total != 1 || local.Items[0].ID != ch.ID {
		t.Fatal("descendant channel outside read grant")
	}
	for _, owner := range []string{root, "team"} {
		reader := authorization.WithCapabilityFilter(read, grant(authorization.NotificationChannelManage, owner))
		list, err := svc.ListChannelsPage(reader, root, "env=prod", 1, 1)
		must(err)
		if list.Total != 1 || list.Items[0].Inherited || list.Items[0].ID != teamChannel.ID {
			t.Fatal("expected team channel in platform workspace")
		}
		config := list.Items[0].Config
		if (owner == "team" && config["url"] != "configured") || (owner == root && config != nil) {
			t.Fatal("channel configuration must follow owner-scope permission")
		}
	}
	tagged, err := svc.ListChannelsPage(read, "project", "env=prod oncall", 1, 10)
	must(err)
	if len(tagged.Items) != 1 || tagged.Items[0].ID != teamChannel.ID || tagged.Items[0].Config != nil || tagged.Items[0].Labels["env"] != "prod" {
		t.Fatal("expected searchable labels without credentials")
	}
	withTLS, err := svc.UpdateConfiguredChannel(admin, teamChannel.ID, inspection.NotificationChannelPatch{ScopeID: "team", Revision: teamChannel.Revision, Config: map[string]string{"url": "https://example.invalid/notify", "tls_insecure": "true"}})
	must(err)
	if withTLS.ConfigVersion == teamChannel.ConfigVersion || withTLS.Config["tls_insecure"] != "true" || withTLS.Config["url"] != "configured" || withTLS.RateLimitPerMinute != 1000 {
		t.Fatal("unexpected public settings after TLS update")
	}
	newRate := 2345
	unchanged, err := svc.UpdateConfiguredChannel(admin, teamChannel.ID, inspection.NotificationChannelPatch{ScopeID: "team", Revision: withTLS.Revision, RateLimitPerMinute: &newRate})
	must(err)
	if _, err := svc.UpdateConfiguredChannel(admin, teamChannel.ID, inspection.NotificationChannelPatch{ScopeID: "team", Revision: withTLS.Revision, Config: config, ClearTLS: true}); !errors.Is(err, inspection.ErrConflict) {
		t.Fatal("stale channel edit", err)
	}
	if unchanged.Revision != withTLS.Revision+1 || unchanged.RateLimitPerMinute != newRate || len(unchanged.Labels) != 2 || unchanged.Config["tls_insecure"] != "true" {
		t.Fatal("quota update must preserve labels and TLS settings")
	}
	if _, err := svc.UpdateConfiguredChannel(admin, teamChannel.ID, inspection.NotificationChannelPatch{ScopeID: "team", Revision: unchanged.Revision, Config: config}); !inspection.IsInvalid(err) {
		t.Fatal("HTTP must reject previously configured TLS settings", err)
	}
	cleared, err := svc.UpdateConfiguredChannel(admin, teamChannel.ID, inspection.NotificationChannelPatch{ScopeID: "team", Revision: unchanged.Revision, Config: config, ClearTLS: true, Labels: &map[string]string{}})
	must(err)
	if cleared.Config["tls_https"] != "false" || cleared.Config["tls_insecure"] != "" || cleared.RateLimitPerMinute != newRate {
		t.Fatal("clearing TLS changed the quota or left the override enabled")
	}
	tagged, err = svc.ListChannelsPage(read, "project", "oncall", 1, 10)
	must(err)
	if len(tagged.Items) != 0 {
		t.Fatal("cleared labels still visible")
	}
	// An unreferenced channel can change status without duplicating provider config.
	before := cleared.ConfigVersion
	revision := cleared.Revision
	for _, status := range []string{"disabled", "active"} {
		changed, err := svc.UpdateConfiguredChannel(admin, teamChannel.ID, inspection.NotificationChannelPatch{ScopeID: "team", Revision: revision, Status: &status})
		must(err)
		if changed.ConfigVersion != before+1 {
			t.Fatal("status did not invalidate queued sends")
		}
		before = changed.ConfigVersion
		revision = changed.Revision
	}
	var versions int
	must(pool.QueryRow(ctx, "SELECT count(*) FROM notification_channel_versions WHERE channel_id=$1", teamChannel.ID).Scan(&versions))
	if versions != cleared.ConfigVersion {
		t.Fatalf("status created redundant configs: %d", versions)
	}
	checkVisible("team", 2)
	checkVisible("project", 2)
	checkVisible("other", 1)
	for _, outside := range []string{root, "other"} {
		if _, err = store.GetAccessibleConfiguredChannel(ctx, teamChannel.ID, outside); !errors.Is(err, inspection.ErrNotFound) {
			t.Fatalf("unexpected team channel access in %s: %v", outside, err)
		}
	}
	if _, err = svc.UpdateConfiguredChannel(read, ch.ID, inspection.NotificationChannelPatch{ScopeID: root}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatal(err)
	}
	input := inspection.NotificationRule{ScopeID: "team", Name: "notice", ValidFrom: "2000-01-01", ValidUntil: "2099-12-31", Labels: map[string]string{" team ": " dba ", "夜间": ""}, ActiveDays: []string{"everyday"}, Targets: []inspection.NotificationTarget{{ChannelID: ch.ID, Enabled: true, SubjectTemplate: "scheduled", BodyTemplate: "{{.content}}"}}}
	input.Targets[0].Tags = map[string]string{"{{.task}}-level": "{{.level}}"}
	manager := primary(authorization.NotificationRuleManage, "team")
	if _, err = svc.CreateNotificationRule(manager, input); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatal(err)
	}
	manager = authorization.WithCapabilityFilter(manager, grant(authorization.NotificationChannelUse, "team"))
	rule, err := svc.CreateNotificationRule(manager, input)
	must(err)
	teamManager := authorization.WithCapabilityFilter(read, grant(authorization.NotificationRuleManage, "team"))
	rootManager := authorization.WithCapabilityFilter(read, grant(authorization.NotificationRuleManage, root))
	for _, tc := range []struct {
		reader           context.Context
		workspace, query string
	}{
		{rootOnly, root, ""},
		{read, "other", ""},
		{rootManager, root, "scheduled"},
		{teamManager, "project", "scheduled"},
	} {
		hidden, err := svc.ListNotificationRulesPage(tc.reader, tc.workspace, tc.query, 1, 10)
		must(err)
		if hidden.Total != 0 || len(hidden.Items) > 0 {
			t.Fatalf("unexpected rule match in %s for %q", tc.workspace, tc.query)
		}
	}
	summary, err := svc.ListNotificationRulesPage(rootManager, root, "team=dba", 1, 10)
	must(err)
	if summary.Total != 1 || summary.Items[0].Inherited || len(summary.Items[0].Targets) != 0 || summary.Items[0].TargetCount != 1 {
		t.Fatal("expected read-only team rule summary")
	}
	detail, err := svc.ListNotificationRulesPage(teamManager, root, "scheduled", 1, 10)
	must(err)
	if detail.Total != 1 || detail.Items[0].Inherited || detail.Items[0].ID != rule.ID || len(detail.Items[0].Targets) != 1 {
		t.Fatal("expected editable team rule in platform workspace")
	}
	page, err := svc.ListNotificationRulesPage(teamManager, "project", "team=dba 夜间", 1, 10)
	must(err)
	if len(page.Items) != 1 || !page.Items[0].Inherited || page.Items[0].ValidFrom != input.ValidFrom || page.Items[0].ValidUntil != input.ValidUntil || page.Items[0].Labels["team"] != "dba" || page.Items[0].TargetCount != 1 || len(page.Items[0].Targets) != 0 {
		t.Fatal("unexpected inherited target summary")
	}
	finishRun := func() string {
		t.Helper()
		var run, jobID string
		must(pool.QueryRow(ctx, `INSERT INTO inspection_runs(scope_id,window_start,trigger,task_snapshot)
 VALUES('project',now(),'schedule','{"name":"task","scope":"project","revision":1}') RETURNING id`).Scan(&run))
		must(pool.QueryRow(ctx, `INSERT INTO inspection_jobs(run_id) VALUES($1) RETURNING id`, run).Scan(&jobID))
		work, ok, err := store.ClaimJob(ctx, jobID, "worker", time.Minute)
		must(err)
		if !ok {
			t.Fatal("inspection was not claimed")
		}
		must(store.StartRun(ctx, work))
		must(store.CompleteRun(ctx, work, inspection.ExecutionResult{Content: "report", ResultLevel: inspection.ResultInfo}, nil))
		dispatched, err := store.DispatchNotification(ctx)
		must(err)
		if !dispatched {
			t.Fatal("scheduled report was not dispatched")
		}
		return run
	}
	week := []int{1, 2, 3, 4, 5, 6, 7}
	except := inspection.NotificationSchedule{Days: []string{"monthly"}}
	for n := 1; n <= 31; n++ {
		except.DayNumbers = append(except.DayNumbers, n)
	}
	_, err = svc.UpdateNotificationRule(manager, rule.ID, inspection.NotificationRulePatch{ScopeID: "team", ActiveDays: &[]string{"weekly"}, ActiveDayNumbers: &week, ExceptionSchedule: &except})
	must(err)
	if _, err = svc.UpdateNotificationRule(manager, rule.ID, inspection.NotificationRulePatch{ScopeID: "team", Revision: &rule.Revision, Name: &input.Name}); !errors.Is(err, inspection.ErrConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	saved, err := store.GetNotificationRule(ctx, "team", rule.ID)
	must(err)
	if saved.ValidFrom != input.ValidFrom || saved.ValidUntil != input.ValidUntil || len(saved.ActiveDayNumbers) != 7 || len(saved.ExceptionSchedule.DayNumbers) != 31 {
		t.Fatalf("missing schedule after update: %+v", saved)
	}
	var skipped string
	var sent int
	must(pool.QueryRow(ctx, `SELECT notification_skip_reason,(SELECT count(*) FROM inspection_run_notifications WHERE run_id=$1) FROM inspection_runs WHERE id=$1`, finishRun()).Scan(&skipped, &sent))
	if sent != 0 || skipped != "事件落在通知规则的例外时段内。" {
		t.Fatal(sent, skipped)
	}
	future := "2099-12-30"
	_, err = svc.UpdateNotificationRule(manager, rule.ID, inspection.NotificationRulePatch{ScopeID: "team", ValidFrom: &future, ValidUntil: new(string)})
	must(err)
	must(pool.QueryRow(ctx, `SELECT notification_skip_reason,(SELECT count(*) FROM inspection_run_notifications WHERE run_id=$1) FROM inspection_runs WHERE id=$1`, finishRun()).Scan(&skipped, &sent))
	if sent != 0 || skipped != "事件尚未进入通知规则的有效期限。" {
		t.Fatal(sent, skipped)
	}
	expired := "2000-01-01"
	_, err = svc.UpdateNotificationRule(manager, rule.ID, inspection.NotificationRulePatch{ScopeID: "team", ValidFrom: &expired, ValidUntil: &expired, ExceptionSchedule: &inspection.NotificationSchedule{}})
	must(err)
	must(pool.QueryRow(ctx, `SELECT notification_skip_reason,(SELECT count(*) FROM inspection_run_notifications WHERE run_id=$1) FROM inspection_runs WHERE id=$1`, finishRun()).Scan(&skipped, &sent))
	if sent != 0 || skipped != "事件已超出通知规则的有效期限。" {
		t.Fatal(sent, skipped)
	}
	_, err = svc.UpdateNotificationRule(manager, rule.ID, inspection.NotificationRulePatch{ScopeID: "team", ValidUntil: new(string)})
	must(err)
	openRule, err := store.GetNotificationRule(ctx, "team", rule.ID)
	must(err)
	if openRule.ValidFrom != expired || openRule.ValidUntil != "" {
		t.Fatal("clearing the end date must preserve the start date")
	}
	run := finishRun()
	allDeliveries := primary(authorization.NotificationDeliveryRead, root, "team", "project")
	checkDelivery := func(status string) {
		t.Helper()
		items, _, err := svc.ListNotificationRecordsPage(allDeliveries, root, rule.ID, 10, nil)
		must(err)
		if len(items) != 1 || items[0].RunID != run || items[0].Status != status || items[0].ErrorMessage != "" {
			t.Fatalf("expected %s delivery without an error, got %+v", status, items)
		}
	}
	checkDelivery("queued")
	var id string
	must(pool.QueryRow(ctx, `UPDATE inspection_run_notifications SET max_attempts=1,interruptions=2 WHERE run_id=$1 RETURNING id`, run).Scan(&id))
	job, ok, err := store.ClaimNotification(ctx, id, "worker", time.Minute)
	must(err)
	if !ok || job.Tags["task-level"] != "info" {
		t.Fatal("missing notification or rendered tags", job.Tags)
	}
	name := "renamed"
	renamed, err := svc.UpdateConfiguredChannel(admin, ch.ID, inspection.NotificationChannelPatch{ScopeID: root, Revision: ch.Revision, Name: &name, Labels: &map[string]string{"env": "prod"}, Config: map[string]string{"url": ""}})
	must(err)
	if renamed.ConfigVersion != ch.ConfigVersion || renamed.Labels["env"] != "prod" {
		t.Fatal("metadata invalidated the queued delivery")
	}
	must(store.StartNotificationAttempt(ctx, job, "worker", "channel", "webhook", nil))
	must(store.FinishNotification(ctx, job, "worker", context.DeadlineExceeded))
	if _, err := svc.UpdateNotificationRule(read, rule.ID, inspection.NotificationRulePatch{ScopeID: "team", Labels: &map[string]string{}}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("reader changed labels: %v", err)
	}
	renamedRule, err := svc.UpdateNotificationRule(manager, rule.ID, inspection.NotificationRulePatch{ScopeID: "team", Name: &name, Labels: &map[string]string{}, Targets: &input.Targets, ActiveDayNumbers: &week})
	must(err)
	if len(renamedRule.Labels) != 0 || renamedRule.TargetCount != 1 {
		t.Fatal("label removal lost the route")
	}
	page, err = svc.ListNotificationRulesPage(read, "project", "team=dba", 1, 10)
	must(err)
	if page.Total != 0 {
		t.Fatal("removed label still matches")
	}
	childRecords, _, err := svc.ListNotificationRecordsPage(allDeliveries, root, rule.ID, 10, nil)
	must(err)
	if len(childRecords) != 1 || childRecords[0].ScopeID != "project" || childRecords[0].Message != "" {
		t.Fatal("expected only the project delivery summary under the team rule")
	}
	deliveries := primary(authorization.NotificationDeliveryRead, "team")
	records, _, err := svc.ListNotificationRecordsPage(deliveries, "team", rule.ID, 10, nil)
	must(err)
	if len(records) != 0 {
		t.Fatal("unexpected descendant record")
	}
	deliveries = primary(authorization.NotificationDeliveryRead, "team", "project")
	records, _, err = svc.ListNotificationRecordsPage(deliveries, "team", rule.ID, 10, nil)
	must(err)
	if len(records) != 1 || records[0].Message != "" || records[0].Subject != "" || records[0].RetryAttempt != 0 {
		t.Fatal("expected only a delivery summary")
	}
	deliveries = authorization.WithCapabilityFilter(deliveries, grant(authorization.InspectionManage, "project"))
	deliveries = authorization.WithCapabilityFilter(deliveries, grant(authorization.NotificationRetry, "project"))
	records, _, err = svc.ListNotificationRecordsPage(deliveries, "team", rule.ID, 10, nil)
	must(err)
	if len(records) != 1 || records[0].Message != "report" || records[0].RetryAttempt != 1 || records[0].ErrorMessage == "" {
		t.Fatalf("unexpected record %+v", records)
	}
	events := primary(authorization.InspectionManage, "team", "project")
	if _, err = svc.EventNotifications(events, "project", run, 1, 10); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatal(err)
	}
	events = authorization.WithCapabilityFilter(events, grant(authorization.NotificationDeliveryRead, "project"))
	history, err := svc.EventNotifications(events, "project", run, 1, 10)
	must(err)
	if len(history.Items) != 1 || len(history.Items[0].Attempts) != 1 {
		t.Fatal("missing history")
	}
	retry := authorization.WithCapabilityFilter(primary(authorization.NotificationRetry, "project"), grant(authorization.NotificationDeliveryRead, "project"))
	must(svc.RetryNotification(retry, "project", id, 1))
	if err = svc.RetryNotification(retry, "project", id, 1); !errors.Is(err, inspection.ErrConflict) {
		t.Fatal(err)
	}
	job, ok, err = store.ClaimNotification(ctx, id, "worker", time.Minute)
	must(err)
	if !ok || job.Attempt != 2 || job.MaxAttempts != 2 || job.Interruptions != 2 || job.Tags["task-level"] != "info" {
		t.Fatalf("unexpected retry budget %+v", job)
	}
	must(store.StartNotificationAttempt(ctx, job, "worker", "channel", "webhook", nil))
	must(store.FinishNotification(ctx, job, "worker", nil))
	checkDelivery("succeeded")
	history, err = svc.EventNotifications(events, "project", run, 1, 10)
	must(err)
	if len(history.Items[0].Attempts) != 2 || history.Items[0].Status != "succeeded" {
		t.Fatal("missing retry history")
	}
	// A template change, unlike a label edit, invalidates a prior failed delivery.
	must(pool.QueryRow(ctx, `UPDATE inspection_run_notifications SET max_attempts=1,interruptions=2 WHERE run_id=$1 RETURNING id`, finishRun()).Scan(&id))
	job, ok, err = store.ClaimNotification(ctx, id, "worker", time.Minute)
	must(err)
	if !ok {
		t.Fatal("not claimed")
	}
	must(store.StartNotificationAttempt(ctx, job, "worker", "channel", "webhook", nil))
	must(store.FinishNotification(ctx, job, "worker", context.DeadlineExceeded))
	renamedRule.Targets[0].SubjectTemplate = "new subject"
	_, err = svc.UpdateNotificationRule(manager, rule.ID, inspection.NotificationRulePatch{ScopeID: "team", Targets: &renamedRule.Targets})
	must(err)
	if err = svc.RetryNotification(retry, "project", id, 1); !errors.Is(err, inspection.ErrConflict) {
		t.Fatalf("delivery remained retryable after a template change: %v", err)
	}
	disabled := "disabled"
	_, err = svc.UpdateConfiguredChannel(admin, ch.ID, inspection.NotificationChannelPatch{ScopeID: root, Revision: renamed.Revision, Status: &disabled})
	if !errors.Is(err, inspection.ErrConflict) {
		t.Fatalf("expected a reference conflict for the inherited channel, got %v", err)
	}
	_, err = svc.UpdateNotificationRule(manager, rule.ID, inspection.NotificationRulePatch{ScopeID: "team", Status: &disabled})
	must(err)
	var count int
	must(pool.QueryRow(ctx, "SELECT count(*) FROM inspection_run_notifications WHERE run_id=$1", finishRun()).Scan(&count))
	if count != 0 {
		t.Fatal("expected zero deliveries after disabling the inherited rule")
	}
	migrate("0025_notification_channel_inheritance.down")
	checkVisible("project", 2)
	migrate("0025_notification_channel_inheritance")
	_, err = pool.Exec(ctx, "UPDATE scopes SET status='disabled' WHERE id='team'")
	must(err)
	checkVisible("project", 0)
	checkVisible(root, 1)
	disabledRules, err := svc.ListNotificationRulesPage(read, root, "", 1, 10)
	must(err)
	if disabledRules.Total != 0 {
		t.Fatal("disabled subtree should be excluded")
	}
	if _, err = store.GetAccessibleConfiguredChannel(ctx, ch.ID, "project"); !errors.Is(err, inspection.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestNotificationOpenEndedValidityMigration(t *testing.T) {
	ctx := t.Context()
	pool := integrationPool(t)
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	migrate := func(suffix string) error {
		t.Helper()
		sql, err := migrationFiles.ReadFile("sql/0041_notification_open_ended_validity" + suffix + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		_, err = pool.Exec(ctx, string(sql))
		return err
	}
	if err := migrate(".down"); err != nil {
		t.Fatal(err)
	}
	var id, owner string
	if err := pool.QueryRow(ctx, `INSERT INTO inspection_notification_rules(scope_id,name,valid_from,valid_until)
 SELECT id,'bounded','2028-02-29','2028-03-05' FROM scopes WHERE scope_type='platform' RETURNING id,scope_id`).Scan(&id, &owner); err != nil {
		t.Fatal(err)
	}
	if err := migrate(""); err != nil {
		t.Fatal(err)
	}
	store := inspection.NewStore(pool)
	old, err := store.GetNotificationRule(ctx, owner, id)
	if err != nil || old.ValidFrom != "2028-02-29" || old.ValidUntil != "2028-03-05" {
		t.Fatalf("upgrade changed existing dates: %v %v", old, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE inspection_notification_rules SET valid_until='2028-02-28' WHERE id=$1`, id); err == nil {
		t.Fatal("reversed bounds accepted")
	}
	if _, err := pool.Exec(ctx, `UPDATE inspection_notification_rules SET valid_until=NULL WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err := migrate(".down"); err == nil {
		t.Fatal("rollback must reject open-ended rules")
	}
	open, err := store.GetNotificationRule(ctx, owner, id)
	if err != nil || open.ValidFrom != old.ValidFrom || open.ValidUntil != "" {
		t.Fatalf("rollback changed open-ended validity: %v %v", open, err)
	}
}

func TestNotificationScheduleMigration(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	exec := func(query string) {
		t.Helper()
		if _, err := pool.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	migrate := func(suffix string) {
		t.Helper()
		sql, err := migrationFiles.ReadFile("sql/0026_notification_schedules" + suffix + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		exec(string(sql))
	}
	migrate(".down")
	exec(`INSERT INTO inspection_notification_rules(scope_id,name,active_days)
 SELECT id,'legacy','["workday"]' FROM scopes WHERE scope_type='platform'`)
	migrate("")
	var preserved bool
	if err := pool.QueryRow(ctx, `SELECT status='active' AND active_days='["workday"]' AND active_day_numbers='{}' AND exception_schedule='{}'
 FROM inspection_notification_rules WHERE name='legacy'`).Scan(&preserved); err != nil || !preserved {
		t.Fatalf("legacy schedule was changed on upgrade: %v", err)
	}
	exec(`INSERT INTO inspection_notification_rules(scope_id,name,active_days,active_day_numbers,exception_schedule)
 SELECT scope_id,'weekly','["weekly"]','{1,3}','{}' FROM inspection_notification_rules WHERE name='legacy';
 INSERT INTO inspection_notification_rules(scope_id,name,exception_schedule)
 SELECT scope_id,'except','{"days":["everyday"]}' FROM inspection_notification_rules WHERE name='legacy'`)
	migrate(".down")
	var stopped int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM inspection_notification_rules
 WHERE name IN ('weekly','except') AND status='disabled'`).Scan(&stopped); err != nil || stopped != 2 {
		t.Fatalf("rollback stopped %d unsupported rules: %v", stopped, err)
	}
}

func TestNotificationChannelConnectionTest(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Apply(ctx, pool))
	var scope string
	must(pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform'").Scan(&scope))
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("X-OpsSeek-Signature") == "" {
			t.Error("expected a signed webhook")
		}
		if requests.Add(1) == 3 || r.URL.Path != "/saved" {
			http.Error(w, "private provider error", 500)
			return
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	cipher, err := secret.NewLocalEncryptor(make([]byte, 32))
	must(err)
	store := inspection.NewStore(pool)
	svc := inspection.NewService(store, nil).WithNotificationSecurity(cipher, notification.DefaultProviderRegistry())
	grant := func(p authorization.Permission) authorization.ScopeFilter {
		return authorization.ScopeFilter{Permission: p, ScopeIDs: []string{scope}}
	}
	admin := authorization.WithScopeFilter(ctx, grant(authorization.NotificationChannelManage))
	tester := authorization.WithScopeFilter(ctx, grant(authorization.NotificationTest))
	editor := authorization.WithCapabilityFilter(tester, grant(authorization.NotificationChannelManage))
	ch, err := svc.CreateConfiguredChannel(admin, inspection.NotificationChannel{ScopeID: scope, Name: "test", Kind: "webhook"}, map[string]string{"url": server.URL + "/saved", "signing_secret": "test-only"})
	must(err)
	read := func() *inspection.ChannelConnectionTest {
		t.Helper()
		channels, err := svc.ListChannelsPage(authorization.WithScopeFilter(ctx, grant(authorization.NotificationRead)), scope, "", 0, 0)
		must(err)
		return channels.Items[0].LastConnectionTest
	}
	if read() != nil {
		t.Fatal("new channel already tested")
	}
	must(svc.TestConfiguredChannel(tester, scope, ch.ID))
	result := read()
	if result == nil || result.Status != "succeeded" || result.CheckedAt.IsZero() || result.LatencyMS < 0 {
		t.Fatalf("missing saved test: %+v", result)
	}
	draft := inspection.NotificationChannelDraft{ScopeID: scope, ChannelID: ch.ID, Kind: ch.Kind, Revision: ch.Revision}
	if err := svc.TestChannelDraft(tester, draft); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatal("missing management grant", err)
	}
	must(svc.TestChannelDraft(editor, draft))
	if *read() != *result {
		t.Fatal("draft replaced saved connection test")
	}
	if err := svc.TestConfiguredChannel(tester, scope, ch.ID); !inspection.IsInvalid(err) {
		t.Fatal("expected failure", err)
	}
	failed := read()
	if failed.Status != "failed" || strings.Contains(failed.Message, "private") || requests.Load() != 3 {
		t.Fatal(failed, requests.Load())
	}
	must(store.RecordChannelTest(ctx, ch, *result))
	if read().Status != "failed" {
		t.Fatal("stale result replaced newer test")
	}
	name := "renamed"
	renamed, err := svc.UpdateConfiguredChannel(admin, ch.ID, inspection.NotificationChannelPatch{ScopeID: scope, Revision: ch.Revision, Name: &name})
	must(err)
	if read().Status != "failed" {
		t.Fatal("rename cleared test")
	}
	if err := svc.TestChannelDraft(editor, draft); !errors.Is(err, inspection.ErrConflict) {
		t.Fatal("stale draft", err)
	}
	_, err = svc.UpdateConfiguredChannel(admin, ch.ID, inspection.NotificationChannelPatch{ScopeID: scope, Revision: renamed.Revision, Config: map[string]string{"url": server.URL + "/changed"}})
	must(err)
	must(store.RecordChannelTest(ctx, ch, *result))
	if read() != nil {
		t.Fatal("old configuration test visible after change")
	}
}
