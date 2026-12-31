ALTER TABLE inspection_notification_rules
    ADD COLUMN labels jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(labels) = 'object'),
    ADD COLUMN delivery_updated_at timestamptz;

-- Preserve retry eligibility for deliveries created before this migration.
UPDATE inspection_notification_rules SET delivery_updated_at = updated_at;
ALTER TABLE inspection_notification_rules
    ALTER COLUMN delivery_updated_at SET DEFAULT now(),
    ALTER COLUMN delivery_updated_at SET NOT NULL;
