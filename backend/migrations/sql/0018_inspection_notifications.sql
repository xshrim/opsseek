ALTER TABLE inspection_tasks ADD COLUMN notification_policy text NOT NULL DEFAULT 'auto'
  CHECK (notification_policy IN ('auto','always','never'));
ALTER TABLE inspection_runs ADD COLUMN notification_skip_reason text NOT NULL DEFAULT '';
ALTER TABLE inspection_run_notifications
  ADD COLUMN rule_name text NOT NULL DEFAULT '',
  ADD COLUMN rule_conditions jsonb NOT NULL DEFAULT '[]',
  ADD COLUMN channel_name text NOT NULL DEFAULT '',
  ADD COLUMN channel_kind text NOT NULL DEFAULT '',
  ADD COLUMN delivery_attempts jsonb NOT NULL DEFAULT '[]';
CREATE INDEX inspection_notifications_event_idx ON inspection_run_notifications(run_id,created_at DESC,id DESC);
