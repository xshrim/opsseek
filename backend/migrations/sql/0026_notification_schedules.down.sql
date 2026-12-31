-- An older worker cannot honor exceptions or numbered days. Keep affected
-- rules stopped rather than delivering at unintended times.
UPDATE inspection_notification_rules
   SET status='disabled', updated_at=now()
 WHERE status='active' AND (exception_schedule <> '{}' OR active_days ?| ARRAY['weekly','monthly']);

ALTER TABLE inspection_notification_rules
    DROP COLUMN exception_schedule,
    DROP COLUMN active_day_numbers;
