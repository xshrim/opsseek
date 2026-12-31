ALTER TABLE inspection_notification_rules
    ADD COLUMN valid_from date,
    ADD CONSTRAINT notification_rule_valid_period
        CHECK (valid_from IS NULL OR (valid_until IS NOT NULL AND valid_from <= valid_until));
