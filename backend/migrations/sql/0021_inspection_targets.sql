ALTER TABLE inspection_notification_rule_channels
 DROP CONSTRAINT inspection_notification_rule_channels_pkey,
 ADD COLUMN position integer NOT NULL DEFAULT 1 CHECK (position>0),
 ADD COLUMN enabled boolean NOT NULL DEFAULT true,
 ADD COLUMN recipients text[] NOT NULL DEFAULT '{}';
WITH numbered AS (
 SELECT rule_id,channel_id,row_number() OVER (PARTITION BY rule_id ORDER BY channel_id) AS pos
 FROM inspection_notification_rule_channels
)
UPDATE inspection_notification_rule_channels r SET position=n.pos
FROM numbered n WHERE r.rule_id=n.rule_id AND r.channel_id=n.channel_id;
ALTER TABLE inspection_notification_rule_channels ADD PRIMARY KEY (rule_id,position);

ALTER TABLE inspection_run_notifications
 DROP CONSTRAINT inspection_run_notifications_run_rule_channel_unique,
 ADD COLUMN target_position integer NOT NULL DEFAULT 1,
 ADD COLUMN recipient_position integer NOT NULL DEFAULT 1,
 ADD COLUMN recipients text[] NOT NULL DEFAULT '{}',
 ADD COLUMN config_version integer NOT NULL DEFAULT 0,
 ADD COLUMN lease_generation integer NOT NULL DEFAULT 0,
 ADD COLUMN interruptions integer NOT NULL DEFAULT 0;
UPDATE inspection_run_notifications n SET target_position=r.position
FROM inspection_notification_rule_channels r WHERE n.rule_id=r.rule_id AND n.channel_id=r.channel_id;
ALTER TABLE inspection_run_notifications ADD UNIQUE(run_id,rule_id,channel_id,target_position,recipient_position);
UPDATE inspection_run_notifications SET status='failed',completed_at=now(),error_message='旧通知缺少通道版本，请重新巡检'
 WHERE status IN ('queued','leased');
ALTER TABLE inspection_notification_rules ALTER COLUMN active_days SET DEFAULT '["everyday"]';
UPDATE inspection_notification_rules SET active_days='["everyday"]'
 WHERE active_days='[]' OR active_days @> '["workday","non_workday","holiday"]';
UPDATE inspection_notification_rules SET active_days=(active_days-'holiday') || CASE WHEN active_days ? 'specific_date' THEN '[]' ELSE '["specific_date"]' END::jsonb WHERE active_days ? 'holiday';
UPDATE inspection_notification_rules SET status='disabled'
 WHERE conditions @> '[{"field":"reason"}]' OR conditions @> '[{"field":"notify"}]'
 OR (active_days ? 'specific_date' AND active_dates='[]')
 OR EXISTS (SELECT 1 FROM inspection_notification_rule_channels c WHERE c.rule_id=inspection_notification_rules.id AND (c.subject_template||c.body_template) ~ '[{][{][[:space:]]*(reason|notify)[[:space:]]*[}][}]');
UPDATE inspection_notification_rule_channels SET
 subject_template=regexp_replace(subject_template,'[{][{][[:space:]]*([a-z_]+)[[:space:]]*[}][}]','{{.\1}}','g'),
 body_template=regexp_replace(body_template,'[{][{][[:space:]]*([a-z_]+)[[:space:]]*[}][}]','{{.\1}}','g');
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
