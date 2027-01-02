ALTER TABLE inspection_notification_rule_channels
  ADD COLUMN tags jsonb NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE inspection_run_notifications
  ADD COLUMN tags jsonb NOT NULL DEFAULT '{}'::jsonb;
