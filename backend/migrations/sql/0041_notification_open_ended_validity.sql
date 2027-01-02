ALTER TABLE inspection_notification_rules
    DROP CONSTRAINT notification_rule_valid_period,
    ADD CONSTRAINT notification_rule_valid_period
        CHECK (valid_from IS NULL OR valid_until IS NULL OR valid_from <= valid_until);
