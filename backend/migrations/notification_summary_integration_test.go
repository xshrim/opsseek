//go:build integration

package migrations

import (
	"errors"
	"testing"

	"opsseek/backend/authorization"
	"opsseek/backend/inspection"
)

func TestNotificationSummaryScopesAndOutcomes(t *testing.T) {
	ctx, pool := t.Context(), integrationPool(t)
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var root string
	if err := pool.QueryRow(ctx, "SELECT id FROM scopes WHERE scope_type='platform'").Scan(&root); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(ctx, `
	INSERT INTO scopes(id,scope_type,parent_scope_id)
	SELECT team,'team',id FROM scopes CROSS JOIN (VALUES ('team'),('other')) AS t(team) WHERE scope_type='platform';
	INSERT INTO scopes(id,scope_type,parent_scope_id) VALUES ('project','project','team');
	INSERT INTO notification_channels(id,scope_id,name,kind,last_connection_test)
	SELECT 'common',id,'common','webhook','{"status":"succeeded"}' FROM scopes WHERE scope_type='platform';
	INSERT INTO notification_channels(id,scope_id,name,kind,status,last_connection_test) VALUES
	('local','team','local','webhook','active','{"status":"failed"}'),
	('paused','team','paused','webhook','disabled','{"status":"failed"}'),
	('pending','project','pending','webhook','active',NULL),
	('private','other','private','webhook','active',NULL);
	INSERT INTO inspection_notification_rules(scope_id,name,status)
	SELECT 'project','rule-'||n,CASE WHEN n<=22 THEN 'active' ELSE 'disabled' END FROM generate_series(1,25) n;
	INSERT INTO inspection_notification_rules(scope_id,name,deleted_at) VALUES ('other','outside',NULL),('team','removed',now());
	INSERT INTO inspection_runs(id,scope_id,trigger,window_start,task_snapshot)
	SELECT id,scope_id,'schedule',now(),'{}' FROM (VALUES
	('success','project'),('failure','team'),('skipped','team'),('pending','project'),('expired','project'),('outside','other')) x(id,scope_id);
	INSERT INTO inspection_run_notifications(run_id,scope_id,channel_id,status,attempt,completed_at,config_version)
	SELECT r.id,r.scope_id,'common',d.status,d.attempt,now()-d.age,1
	FROM inspection_runs r JOIN (VALUES
	('success','succeeded',3,interval '23 hours'),('failure','failed',1,interval '1 minute'),
	('skipped','skipped',0,interval '1 hour'),('pending','queued',1,NULL),
	('expired','succeeded',1,interval '25 hours'),('outside','failed',1,interval '1 minute')
	) d(id,status,attempt,age) ON d.id=r.id;`)
	if err != nil {
		t.Fatal(err)
	}
	svc := inspection.NewService(inspection.NewStore(pool), nil)
	read := authorization.WithScopeFilter(ctx, authorization.ScopeFilter{Permission: authorization.NotificationRead, ScopeIDs: []string{root, "team", "project"}})
	if _, err := svc.NotificationSummary(read, "other"); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatal("allowed unrelated workspace", err)
	}
	summary, err := svc.NotificationSummary(read, "team")
	if err != nil || summary.Deliveries != nil || summary.Channels != 4 || summary.ActiveChannels != 3 || summary.TestedChannels != 2 || summary.HealthyChannels != 1 || summary.Rules != 25 || summary.ActiveRules != 22 {
		t.Fatalf("unexpected notification summary: %+v %v", summary, err)
	}
	for _, tc := range []struct {
		workspace      string
		grants         []string
		total, success int64
	}{
		{root, []string{root, "team", "project", "other"}, 2, 1},
		{"team", []string{"team", "project", "other"}, 2, 1},
		{"team", []string{"team"}, 1, 0},
		{"project", []string{"team", "project"}, 1, 1},
		{root, []string{root}, 0, 0},
	} {
		access := authorization.WithCapabilityFilter(read, authorization.ScopeFilter{Permission: authorization.NotificationDeliveryRead, ScopeIDs: tc.grants})
		result, err := svc.NotificationSummary(access, tc.workspace)
		if err != nil || result.Deliveries == nil || result.Deliveries.Completed != tc.total || result.Deliveries.Succeeded != tc.success {
			t.Fatalf("unexpected deliveries in %s with grants %v: %+v %v", tc.workspace, tc.grants, result.Deliveries, err)
		}
	}
}
