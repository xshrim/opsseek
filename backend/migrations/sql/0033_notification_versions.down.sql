-- Older readers look up the exact delivery generation.
INSERT INTO notification_channel_versions(scope_id,channel_id,version,provider_config_ciphertext,provider_config_hash,key_version)
SELECT c.scope_id,c.id,c.config_version,v.provider_config_ciphertext,v.provider_config_hash,v.key_version
FROM notification_channels c JOIN notification_channel_versions v
ON v.channel_id=c.id AND v.version=c.credential_version
WHERE c.config_version<>c.credential_version ON CONFLICT(channel_id,version) DO NOTHING;
ALTER TABLE notification_channels DROP COLUMN credential_version;

-- The previous release already prefers active_ranges, including multiple intervals.
ALTER TABLE inspection_notification_rules DROP COLUMN revision,
    ADD COLUMN active_start text NOT NULL DEFAULT '',
    ADD COLUMN active_end text NOT NULL DEFAULT '',
    ADD CONSTRAINT inspection_notification_rules_active_window_check CHECK (
      (active_start='' AND active_end='') OR
      (active_start ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$' AND active_end ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'));
