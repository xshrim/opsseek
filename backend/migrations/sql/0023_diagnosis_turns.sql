ALTER TABLE diagnosis_runs
    DROP CONSTRAINT diagnosis_runs_status_check,
    ADD CONSTRAINT diagnosis_runs_status_check CHECK (status IN ('queued','running','succeeded','failed','cancelled')),
    ALTER COLUMN started_at DROP NOT NULL,
    ALTER COLUMN started_at DROP DEFAULT,
    ADD COLUMN target_ids text[] NOT NULL DEFAULT '{}',
    ADD COLUMN attempt integer NOT NULL DEFAULT 0,
    ADD COLUMN answer_message_id text REFERENCES diagnosis_messages(id) ON DELETE SET NULL;
CREATE UNIQUE INDEX diagnosis_one_running ON diagnosis_runs(session_id) WHERE status='running';
CREATE INDEX diagnosis_pending ON diagnosis_runs(session_id,sequence) WHERE status IN ('running','queued');

ALTER TABLE diagnosis_reports DROP CONSTRAINT diagnosis_reports_session_id_key,
    ADD COLUMN run_id text UNIQUE REFERENCES diagnosis_runs(id) ON DELETE CASCADE;
CREATE INDEX diagnosis_session_reports ON diagnosis_reports(session_id,created_at DESC);
ALTER TABLE diagnosis_events ADD COLUMN run_id text REFERENCES diagnosis_runs(id) ON DELETE CASCADE;
CREATE INDEX diagnosis_run_events ON diagnosis_events(run_id,id);

ALTER TABLE diagnosis_evidence ADD COLUMN attempt integer NOT NULL DEFAULT 0;
