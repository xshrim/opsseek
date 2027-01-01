ALTER TABLE notification_channels ADD COLUMN revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0);
-- Keep lifetime interruption history across explicitly authorized retries.
ALTER TABLE inspection_run_notifications ADD COLUMN interruption_base integer NOT NULL DEFAULT 0;
