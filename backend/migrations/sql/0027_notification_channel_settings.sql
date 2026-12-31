-- Preserve previous per-channel settings only for rollback.
ALTER TABLE notification_channels RENAME COLUMN rate_limit_per_minute TO legacy_rate_limit_per_minute;
ALTER TABLE notification_channels
    ADD COLUMN labels jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(labels) = 'object');
