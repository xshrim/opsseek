CREATE TABLE history_retention_runs (
    day date NOT NULL,
    mode text NOT NULL CHECK (mode IN ('preview','apply')),
    started_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    summary jsonb NOT NULL,
    PRIMARY KEY (day,mode)
);
CREATE INDEX inspection_finished_jobs ON inspection_jobs(completed_at,id) WHERE status='succeeded';
CREATE INDEX inspection_debug_finished ON inspection_runs(completed_at,id) WHERE trigger='debug';
CREATE INDEX inspection_delivery_version ON inspection_run_notifications(channel_id,config_version);
