ALTER TABLE inspection_notification_rules
    DROP CONSTRAINT inspection_notification_rules_active_ranges_check;

ALTER TABLE inspection_notification_rules
    DROP COLUMN active_ranges;
