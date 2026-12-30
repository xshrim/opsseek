DROP INDEX inspection_notifications_event_idx;
ALTER TABLE inspection_run_notifications
  DROP COLUMN delivery_attempts, DROP COLUMN channel_kind, DROP COLUMN channel_name,
  DROP COLUMN rule_conditions, DROP COLUMN rule_name;
ALTER TABLE inspection_runs DROP COLUMN notification_skip_reason;
ALTER TABLE inspection_tasks DROP COLUMN notification_policy;
