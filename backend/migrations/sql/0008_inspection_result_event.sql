DROP TABLE inspection_events, inspection_batch_reports;
ALTER TABLE inspection_attempts DROP COLUMN events;
ALTER TABLE inspection_runs
    DROP COLUMN notification_level,
    DROP COLUMN notification_content,
    ADD COLUMN unchecked text[] NOT NULL DEFAULT '{}';

CREATE VIEW inspection_events AS
SELECT id, task_id, task_snapshot->>'name' AS task_name,
       (task_snapshot->>'revision')::bigint AS task_revision,
       COALESCE(NULLIF(task_snapshot->'labels','null'::jsonb),'{}'::jsonb) AS task_labels,
       scope_id, trigger, completed_at AS created_at,
       result_level AS level, unchecked, report_markdown AS content,
       notification_requested AS notify, notification_reason AS reason
FROM inspection_runs
WHERE status='succeeded' AND trigger<>'debug';

CREATE INDEX inspection_events_scope_created_idx ON inspection_runs (scope_id, completed_at DESC, id DESC)
    WHERE status='succeeded' AND trigger<>'debug';
CREATE INDEX inspection_events_scope_level_cursor_idx ON inspection_runs (scope_id, result_level, completed_at DESC, id DESC)
    WHERE status='succeeded' AND trigger<>'debug';
