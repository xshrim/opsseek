ALTER TABLE inspection_runs RENAME COLUMN report_markdown TO content;
ALTER TABLE inspection_runs ADD COLUMN evidence text NOT NULL DEFAULT '', ADD COLUMN knowledge text NOT NULL DEFAULT '', ADD COLUMN reason text NOT NULL DEFAULT '';

DROP VIEW inspection_events;
DROP VIEW inspection_results;
CREATE VIEW inspection_results AS
SELECT id, COALESCE(task_id,task_snapshot->>'debug_task_id','') AS tid, task_snapshot->>'name' AS task,
       COALESCE(NULLIF(task_snapshot->'labels','null'::jsonb),'{}'::jsonb) AS labels,
       scope_id AS sid, COALESCE(task_snapshot->>'scope','') AS scope,
       COALESCE(task_snapshot->>'sname','') AS sname,
       COALESCE(task_snapshot->>'pid','') AS pid, COALESCE(task_snapshot->>'project','') AS project,
       COALESCE(task_snapshot->>'gid','') AS gid, COALESCE(task_snapshot->>'team','') AS team, trigger,
       COALESCE(CASE WHEN trigger='schedule' THEN task_snapshot->>'updated_by' ELSE triggered_by END,'') AS uid,
       COALESCE(task_snapshot->>'actor','') AS actor, completed_at AS ctime,
       GREATEST(0, floor(extract(epoch FROM completed_at-started_at)*1000)::bigint) AS duration,
       status, result_level AS level, unchecked, content, evidence, knowledge, reason
FROM inspection_runs
WHERE status='succeeded';

CREATE VIEW inspection_events AS
SELECT r.*,
       CASE WHEN r.trigger <> 'schedule' THEN 'skipped'
            ELSE (SELECT CASE
                    WHEN count(*) = 0 THEN 'unmatched'
                    WHEN bool_and(n.status='queued' AND n.attempt=0) THEN 'pending'
                    WHEN bool_or(n.status IN ('queued','leased')) THEN 'sending'
                    WHEN bool_and(n.status='succeeded') THEN 'sent'
                    WHEN bool_and(n.status='failed') THEN 'failed'
                    ELSE 'partial_failed'
                  END
                  FROM inspection_run_notifications n WHERE n.run_id=r.id)
       END AS notification_status
FROM inspection_results r WHERE r.trigger<>'debug';
