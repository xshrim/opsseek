CREATE INDEX inspection_runs_scope_cursor_idx
  ON inspection_runs (scope_id, window_start DESC, id DESC);

CREATE INDEX inspection_runs_task_scope_cursor_idx
  ON inspection_runs (scope_id, task_id, window_start DESC, id DESC);

CREATE INDEX inspection_run_notifications_rule_cursor_idx
  ON inspection_run_notifications (rule_id, created_at DESC, id DESC);
