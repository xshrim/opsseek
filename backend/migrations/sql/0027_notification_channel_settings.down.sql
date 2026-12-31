ALTER TABLE notification_channels DROP COLUMN labels;
ALTER TABLE notification_channels RENAME COLUMN legacy_rate_limit_per_minute TO rate_limit_per_minute;
-- A second-based timestamp could otherwise block the rest of the current minute.
DELETE FROM notification_channel_limits;
