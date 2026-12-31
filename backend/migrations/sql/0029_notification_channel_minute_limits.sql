ALTER TABLE notification_channels
    ADD COLUMN rate_limit_per_minute integer NOT NULL DEFAULT 1000 CHECK (rate_limit_per_minute > 0);
-- 30 was also the placeholder used for channels created while the limit was hidden.
UPDATE notification_channels SET rate_limit_per_minute = legacy_rate_limit_per_minute
 WHERE legacy_rate_limit_per_minute <> 30;

DELETE FROM notification_channel_limits;
DELETE FROM notification_draft_test_limits;
