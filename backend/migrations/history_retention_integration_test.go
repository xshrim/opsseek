//go:build integration

package migrations

import (
	"opsseek/backend/retention"
	"testing"
)

func TestHistoryRetentionBoundaries(t *testing.T) {
	ctx, pool := t.Context(), integrationPool(t)
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`
 INSERT INTO inspection_runs(id,scope_id,trigger,window_start,status,task_snapshot,execution_ids,completed_at)
 SELECT v.id,s.id,v.kind,now(),v.status,'{}',ARRAY['inspection:'||v.id||':1:report:1'],now()-v.age
 FROM scopes s CROSS JOIN (VALUES ('dbg','debug','succeeded',interval '50 days'),('live','debug','running',interval '50 days'),
 ('formal','schedule','failed',interval '50 days'),('recent','debug','succeeded',interval '1 day')) v(id,kind,status,age)
 WHERE s.scope_type='platform';
 INSERT INTO inspection_jobs(run_id,status,completed_at,lease_owner) SELECT id,
 CASE WHEN status='running' THEN 'leased' ELSE status END,completed_at,'worker' FROM inspection_runs;
 INSERT INTO engine_executions(execution_id,scope_id,actor_id,purpose,status)
 SELECT execution_ids[1],scope_id,'actor','inspection',status FROM inspection_runs;
 INSERT INTO engine_execution_events(execution_id,scope_id,sequence,type,occurred_at)
 SELECT execution_id,scope_id,n,CASE WHEN n=3 THEN 'execution.completed' ELSE 'assistant.delta' END,now()-interval '50 days'
 FROM engine_executions CROSS JOIN generate_series(1,3) n;
 INSERT INTO notification_channels(id,scope_id,name,kind,config_version,credential_version)
 SELECT 'ch',id,'test','webhook',7,6 FROM scopes WHERE scope_type='platform';
 INSERT INTO notification_channel_versions(channel_id,scope_id,version,provider_config_hash,created_at)
 SELECT id,scope_id,n,repeat('a',64),now()-CASE WHEN n=6 THEN interval '1 day' ELSE interval '50 days' END
 FROM notification_channels CROSS JOIN (VALUES(1),(3),(5),(6)) x(n);
 INSERT INTO inspection_run_notifications(run_id,scope_id,channel_id,config_version)
 SELECT 'formal',scope_id,'ch',4 FROM notification_channels;
 `)
	p := retention.Policy{Mode: "off", Batch: 1, DebugDays: 7, JobDays: 30, CredentialDays: 30}
	run := func(mode string) retention.Summary {
		t.Helper()
		p.Mode = mode
		got, err := retention.Run(ctx, pool, p)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if run("off") != nil {
		t.Fatal("retention not disabled")
	}
	preview := run("preview")
	if len(preview) != 3 || !preview["debug_events"].More {
		t.Fatal(preview)
	}
	for _, count := range preview {
		if count.Candidates != 1 || count.Deleted != 0 {
			t.Fatal(preview)
		}
	}
	if run("preview") != nil {
		t.Fatal("duplicate preview")
	}
	applied := run("apply")
	if len(applied) != 3 || run("apply") != nil {
		t.Fatal(applied)
	}
	for _, count := range applied {
		if count.Deleted != 1 {
			t.Fatal(applied)
		}
	}
	var ok bool
	err := pool.QueryRow(ctx, `SELECT
 (SELECT array_agg(version ORDER BY version) FROM notification_channel_versions)=ARRAY[3,5,6]
 AND (SELECT count(*) FROM inspection_runs)=4
 AND (SELECT count(*) FROM engine_executions)=4
 AND (SELECT count(*) FROM engine_execution_events)=11
 AND (SELECT count(*) FROM engine_execution_events WHERE execution_id='inspection:dbg:1:report:1' AND type='assistant.delta')=1
 AND (SELECT count(*) FROM inspection_jobs)=3 AND NOT EXISTS(SELECT 1 FROM inspection_jobs WHERE run_id='dbg')
 AND (SELECT count(*) FROM history_retention_runs)=2`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("retention boundary violated %v %v", ok, err)
	}
}
