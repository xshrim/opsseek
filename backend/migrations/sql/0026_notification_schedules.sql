-- ISO weekdays (1 = Monday) or calendar days of the month. An empty
-- exception object keeps all existing delivery windows unchanged.
ALTER TABLE inspection_notification_rules
    ADD COLUMN active_day_numbers integer[] NOT NULL DEFAULT '{}',
    ADD COLUMN exception_schedule jsonb NOT NULL DEFAULT '{}',
    ADD CONSTRAINT notification_day_numbers_check CHECK (cardinality(active_day_numbers) <= 31),
    ADD CONSTRAINT notification_exception_schedule_check CHECK (jsonb_typeof(exception_schedule) = 'object');
