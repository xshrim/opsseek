DROP INDEX inspection_execution_run_idx;
DROP TABLE inspection_attempts;
ALTER TABLE inspection_runs
    DROP COLUMN triggered_by,
    DROP CONSTRAINT inspection_runs_trigger_check,
    ADD CONSTRAINT inspection_runs_trigger_check CHECK (trigger IN ('schedule', 'manual', 'debug', 'retry'));
ALTER TABLE inspection_tasks
    DROP CONSTRAINT inspection_model_required,
    DROP COLUMN revision;
