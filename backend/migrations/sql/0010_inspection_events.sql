ALTER TABLE inspection_alerts RENAME TO inspection_events;
ALTER TABLE inspection_events RENAME COLUMN severity TO level;

ALTER TABLE inspection_events
  RENAME CONSTRAINT inspection_alerts_pkey TO inspection_events_pkey;
ALTER TABLE inspection_events
  RENAME CONSTRAINT inspection_alerts_run_id_severity_title_key TO inspection_events_run_id_level_title_key;
ALTER TABLE inspection_events
  RENAME CONSTRAINT inspection_alerts_title_check TO inspection_events_title_check;
ALTER TABLE inspection_events
  DROP CONSTRAINT inspection_alerts_severity_check;
UPDATE inspection_events SET level = 'notice' WHERE level = 'reminder';
ALTER TABLE inspection_events
  ADD CONSTRAINT inspection_events_level_check
  CHECK (level = ANY (ARRAY['critical'::text, 'warning'::text, 'notice'::text, 'info'::text]));
ALTER TABLE inspection_events
  RENAME CONSTRAINT inspection_alerts_run_id_fkey TO inspection_events_run_id_fkey;
ALTER TABLE inspection_events
  RENAME CONSTRAINT inspection_alerts_task_id_fkey TO inspection_events_task_id_fkey;
ALTER TABLE inspection_events
  RENAME CONSTRAINT inspection_alerts_scope_id_fkey TO inspection_events_scope_id_fkey;

ALTER INDEX inspection_alerts_scope_created_idx RENAME TO inspection_events_scope_created_idx;
ALTER INDEX inspection_alerts_severity_created_idx RENAME TO inspection_events_level_created_idx;

ALTER TABLE inspection_runs DROP CONSTRAINT inspection_runs_result_level_check;
UPDATE inspection_runs SET result_level = 'notice' WHERE result_level = 'reminder';
ALTER TABLE inspection_runs
  ADD CONSTRAINT inspection_runs_result_level_check
  CHECK (result_level = ANY (ARRAY['normal'::text, 'notice'::text, 'warning'::text, 'critical'::text]));
