// Package retention removes only transient history. Each batch and its audit
// record commit together. A preview uses the same predicates and locks.
package retention

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Policy struct {
	Mode                                      string
	Batch, DebugDays, CredentialDays, JobDays int
}

type Count struct {
	Days       int  `json:"retention_days"`
	Candidates int  `json:"candidates"`
	Deleted    int  `json:"deleted"`
	More       bool `json:"more"`
}
type Summary map[string]Count

// Only disposable progress on terminal debug runs. Keep the execution,
// model accounting, tool audit, evidence, capability references and report.
const debugEvents = `
SELECT e.execution_id,e.sequence FROM inspection_runs r
JOIN engine_executions x ON x.execution_id=ANY(r.execution_ids)
 AND x.scope_id=r.scope_id AND x.purpose='inspection'
 AND x.status IN ('succeeded','failed','cancelled')
 AND split_part(x.execution_id,':',1)='inspection' AND split_part(x.execution_id,':',2)=r.id
JOIN engine_execution_events e ON e.execution_id=x.execution_id AND e.scope_id=x.scope_id
WHERE r.trigger='debug' AND r.status IN ('succeeded','failed','cancelled')
 AND r.completed_at < $1 AND e.occurred_at < $1
 AND e.type IN ('assistant.delta','assistant.progress','investigation.progress','tool.completed','knowledge.completed')
ORDER BY r.completed_at,r.id,e.execution_id,e.sequence LIMIT $2 FOR UPDATE OF r,x,e SKIP LOCKED`

// The clock starts when the next credential replaces this one. A delivery
// generation between two credential changes still refers to the earlier one.
const credentials = `
SELECT v.id FROM notification_channels c
JOIN notification_channel_versions v ON v.channel_id=c.id AND v.scope_id=c.scope_id
JOIN LATERAL (SELECT version,created_at FROM notification_channel_versions n
 WHERE n.channel_id=c.id AND n.version>v.version AND n.version<=c.credential_version
 ORDER BY version LIMIT 1) replacement ON true
WHERE v.version<c.credential_version AND replacement.created_at < $1 AND v.created_at < $1
 AND EXISTS (SELECT 1 FROM notification_channel_versions current
 WHERE current.channel_id=c.id AND current.version=c.credential_version)
 AND NOT EXISTS (SELECT 1 FROM inspection_run_notifications d WHERE d.channel_id=c.id
 AND d.config_version>=v.version AND d.config_version<replacement.version)
ORDER BY v.created_at,v.id LIMIT $2 FOR UPDATE OF c,v SKIP LOCKED`

const jobs = `
SELECT j.id FROM inspection_jobs j JOIN inspection_runs r ON r.id=j.run_id
WHERE j.status='succeeded' AND j.completed_at < $1 AND j.lease_expires_at IS NULL
 AND r.status='succeeded' AND r.completed_at < $1
ORDER BY j.completed_at,j.id LIMIT $2 FOR UPDATE OF j,r SKIP LOCKED`

// Run processes at most one batch per UTC day and mode across all schedulers.
// No summary is returned when disabled, locked or already processed.
func Run(ctx context.Context, pool *pgxpool.Pool, p Policy) (Summary, error) {
	if p.Mode == "" || p.Mode == "off" {
		return nil, nil
	}
	if (p.Mode != "preview" && p.Mode != "apply") || p.Batch < 1 || p.Batch > 5000 || min(p.DebugDays, p.JobDays, p.CredentialDays) < 1 || max(p.DebugDays, p.JobDays, p.CredentialDays) > 3650 {
		return nil, errors.New("invalid history retention policy")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var locked bool
	if err = tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('opsseek.history.retention'))`).Scan(&locked); err != nil || !locked {
		return nil, err
	}
	var now time.Time
	var done bool
	if err = tx.QueryRow(ctx, `SELECT now(),EXISTS(SELECT 1 FROM history_retention_runs WHERE day=(now() AT TIME ZONE 'UTC')::date AND mode=$1)`, p.Mode).Scan(&now, &done); err != nil || done {
		return nil, err
	}
	summary := Summary{}
	for _, item := range []struct {
		name, selectSQL, deleteSQL string
		days                       int
	}{
		{"debug_events", debugEvents, `DELETE FROM engine_execution_events e USING batch b WHERE e.execution_id=b.execution_id AND e.sequence=b.sequence`, p.DebugDays},
		{"credentials", credentials, `DELETE FROM notification_channel_versions v USING batch b WHERE v.id=b.id`, p.CredentialDays},
		{"jobs", jobs, `DELETE FROM inspection_jobs j USING batch b WHERE j.id=b.id`, p.JobDays},
	} {
		// All SQL fragments are constants. Read one extra row to indicate backlog.
		query := `WITH candidates AS MATERIALIZED (` + item.selectSQL + `),
 batch AS (SELECT * FROM candidates LIMIT $3), removed AS (` + item.deleteSQL + ` AND $4::boolean RETURNING 1)
 SELECT (SELECT count(*) FROM batch),(SELECT count(*) FROM removed),(SELECT count(*) FROM candidates)>$3`
		count := Count{Days: item.days}
		cutoff := now.UTC().AddDate(0, 0, -item.days)
		if err = tx.QueryRow(ctx, query, cutoff, p.Batch+1, p.Batch, p.Mode == "apply").Scan(&count.Candidates, &count.Deleted, &count.More); err != nil {
			return nil, fmt.Errorf("history retention %s: %w", item.name, err)
		}
		summary[item.name] = count
	}
	if _, err = tx.Exec(ctx, `INSERT INTO history_retention_runs(day,mode,summary) VALUES((now() AT TIME ZONE 'UTC')::date,$1,$2)`, p.Mode, summary); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return summary, nil
}
