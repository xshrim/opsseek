DROP VIEW inspection_events;
DROP VIEW inspection_results;
ALTER TABLE inspection_tasks ADD COLUMN notification_policy text NOT NULL DEFAULT 'auto'
  CHECK (notification_policy IN ('auto','always','never'));
ALTER TABLE inspection_runs ADD COLUMN notification_requested boolean NOT NULL DEFAULT false,
  ADD COLUMN notification_reason text NOT NULL DEFAULT '';

CREATE VIEW inspection_results AS
SELECT id, COALESCE(task_id,task_snapshot->>'debug_task_id','') AS tid, task_snapshot->>'name' AS task,
       COALESCE(NULLIF(task_snapshot->'labels','null'::jsonb),'{}'::jsonb) AS labels,
       scope_id AS sid, COALESCE(task_snapshot->>'scope','') AS scope,
       COALESCE(task_snapshot->>'sname','') AS sname, trigger,
       COALESCE(CASE WHEN trigger='schedule' THEN task_snapshot->>'updated_by' ELSE triggered_by END,'') AS uid,
       COALESCE(task_snapshot->>'actor','') AS actor, completed_at AS ctime,
       GREATEST(0, floor(extract(epoch FROM completed_at-started_at)*1000)::bigint) AS duration,
       status, result_level AS level, unchecked, report_markdown AS content,
       notification_requested AS notify, notification_reason AS reason
FROM inspection_runs
WHERE status='succeeded';

CREATE VIEW inspection_events AS SELECT * FROM inspection_results WHERE trigger<>'debug';
