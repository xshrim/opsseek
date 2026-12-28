ALTER TABLE inspection_tasks
    ADD COLUMN revision bigint NOT NULL DEFAULT 1,
    ADD CONSTRAINT inspection_model_required CHECK (status = 'draft' OR (btrim(provider_id) <> '' AND btrim(model_name) <> ''));

ALTER TABLE inspection_runs
    ADD COLUMN triggered_by text,
    DROP CONSTRAINT inspection_runs_trigger_check,
    ADD CONSTRAINT inspection_runs_trigger_check CHECK (trigger IN ('schedule', 'manual', 'debug'));

CREATE TABLE inspection_attempts (
    run_id text NOT NULL REFERENCES inspection_runs(id) ON DELETE CASCADE,
    attempt integer NOT NULL CHECK (attempt > 0),
    report_markdown text NOT NULL,
    events jsonb NOT NULL,
    error_code text NOT NULL,
    completed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (run_id, attempt)
);

CREATE INDEX inspection_execution_run_idx ON engine_executions (scope_id, split_part(execution_id, ':', 2))
    WHERE purpose = 'inspection';
