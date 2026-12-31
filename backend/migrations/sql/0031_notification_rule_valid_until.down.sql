-- Keep time-limited routes from becoming permanent on downgrade.
UPDATE inspection_notification_rules
SET status = 'disabled', updated_at = now(), delivery_updated_at = now()
WHERE valid_until IS NOT NULL AND status = 'active';

ALTER TABLE inspection_notification_rules
    DROP COLUMN valid_until;
