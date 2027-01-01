-- Materialize the former single interval before retiring the fallback.
UPDATE inspection_notification_rules
SET active_ranges=jsonb_build_array(jsonb_build_object('start',active_start,'end',active_end))
WHERE active_ranges='[]'::jsonb AND active_start<>'' AND active_end<>'';

ALTER TABLE inspection_notification_rules
    DROP COLUMN active_start, DROP COLUMN active_end,
    ADD COLUMN revision bigint NOT NULL DEFAULT 1 CHECK (revision>0);

-- config_version fences deliveries. Only a real provider edit stores a new payload.
ALTER TABLE notification_channels ADD COLUMN credential_version integer NOT NULL DEFAULT 1;
UPDATE notification_channels SET credential_version=config_version;
ALTER TABLE notification_channels ADD CONSTRAINT notification_credential_version_check
    CHECK (credential_version BETWEEN 1 AND config_version);
