CREATE TABLE task_queue (
  kind text NOT NULL,
  task_id text NOT NULL,
  token text NOT NULL DEFAULT '',
  available_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (kind, task_id)
);
CREATE INDEX task_queue_available_idx ON task_queue (kind, available_at, task_id);

ALTER TABLE ai_workflow_runs DROP CONSTRAINT ai_workflow_runs_status_check;
ALTER TABLE ai_workflow_runs ADD CONSTRAINT ai_workflow_runs_status_check
 CHECK (status IN ('pending','queued','running','waiting_approval','succeeded','failed','cancelled'));
