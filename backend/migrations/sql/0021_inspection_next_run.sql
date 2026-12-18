ALTER TABLE inspection_tasks
  ADD COLUMN next_run_at timestamptz;

CREATE INDEX inspection_tasks_due_idx
  ON inspection_tasks (next_run_at, id)
  WHERE status = 'active' AND deleted_at IS NULL;
