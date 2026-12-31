-- Dropping the lower bound must not enable delivery before the selected date.
UPDATE inspection_notification_rules
SET status = 'disabled', updated_at = now(), delivery_updated_at = now()
WHERE valid_from IS NOT NULL AND status = 'active';

ALTER TABLE inspection_notification_rules
    DROP CONSTRAINT notification_rule_valid_period,
    DROP COLUMN valid_from;
