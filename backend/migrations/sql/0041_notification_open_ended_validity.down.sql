-- Reject rollback while an open-ended start is in use. Dropping that start
-- would allow delivery before the date selected by the rule owner.
ALTER TABLE inspection_notification_rules
    DROP CONSTRAINT notification_rule_valid_period,
    ADD CONSTRAINT notification_rule_valid_period
        CHECK (valid_from IS NULL OR (valid_until IS NOT NULL AND valid_from <= valid_until));
