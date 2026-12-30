ALTER TABLE inspection_notification_rules
    ADD COLUMN active_ranges jsonb DEFAULT '[]'::jsonb NOT NULL;

ALTER TABLE inspection_notification_rules
    ADD CONSTRAINT inspection_notification_rules_active_ranges_check
    CHECK (jsonb_typeof(active_ranges) = 'array'::text);
