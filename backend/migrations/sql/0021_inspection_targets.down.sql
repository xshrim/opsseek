-- Refuse a lossy downgrade when multiple targets use one channel.
ALTER TABLE inspection_run_notifications
 ADD CONSTRAINT inspection_run_notifications_run_rule_channel_unique UNIQUE(run_id,rule_id,channel_id),
 DROP COLUMN target_position, DROP COLUMN recipient_position, DROP COLUMN recipients,
 DROP COLUMN config_version, DROP COLUMN lease_generation, DROP COLUMN interruptions;
ALTER TABLE inspection_notification_rule_channels
 DROP CONSTRAINT inspection_notification_rule_channels_pkey,
 ADD PRIMARY KEY(rule_id,channel_id),
 DROP COLUMN position, DROP COLUMN enabled, DROP COLUMN recipients;
ALTER TABLE inspection_notification_rules ALTER COLUMN active_days SET DEFAULT '["workday","non_workday","holiday","specific_date"]';
UPDATE inspection_notification_rules SET active_days='["workday","non_workday","holiday","specific_date"]' WHERE active_days ? 'everyday';
UPDATE inspection_notification_rule_channels SET
 subject_template=regexp_replace(subject_template,'[{][{][.]([a-z_]+)[}][}]','{{\1}}','g'),
 body_template=regexp_replace(body_template,'[{][{][.]([a-z_]+)[}][}]','{{\1}}','g');
DROP VIEW inspection_events;
DROP VIEW inspection_results;
CREATE VIEW inspection_results AS
SELECT id, COALESCE(task_id,task_snapshot->>'debug_task_id','') AS tid, task_snapshot->>'name' AS task,
       COALESCE(NULLIF(task_snapshot->'labels','null'::jsonb),'{}'::jsonb) AS labels,
       scope_id AS sid, COALESCE(task_snapshot->>'scope','') AS scope,
       COALESCE(task_snapshot->>'sname','') AS sname, trigger,
       COALESCE(CASE WHEN trigger='schedule' THEN task_snapshot->>'updated_by' ELSE triggered_by END,'') AS uid,
       COALESCE(task_snapshot->>'actor','') AS actor, completed_at AS ctime,
       GREATEST(0, floor(extract(epoch FROM completed_at-started_at)*1000)::bigint) AS duration,
       status, result_level AS level, unchecked, report_markdown AS content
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
