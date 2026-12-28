DROP VIEW inspection_events;
DROP VIEW inspection_results;
CREATE VIEW inspection_events AS
SELECT id, task_id AS tid, task_snapshot->>'name' AS task,
       COALESCE(NULLIF(task_snapshot->'labels','null'::jsonb),'{}'::jsonb) AS labels,
       scope_id AS sid, COALESCE(task_snapshot->>'scope','') AS scope,
       COALESCE(task_snapshot->>'sname','') AS sname, trigger,
       COALESCE(CASE WHEN trigger='schedule' THEN task_snapshot->>'updated_by' ELSE triggered_by END,'') AS uid,
       COALESCE(task_snapshot->>'actor','') AS actor, completed_at AS ctime,
       GREATEST(0, floor(extract(epoch FROM completed_at-started_at)*1000)::bigint) AS duration,
       status, result_level AS level, unchecked, report_markdown AS content,
       notification_requested AS notify, notification_reason AS reason
FROM inspection_runs
WHERE status='succeeded' AND trigger<>'debug';
