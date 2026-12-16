DROP INDEX inspection_events_scope_created_idx;
CREATE INDEX inspection_events_scope_created_idx
  ON inspection_events (scope_id, created_at DESC, id DESC);

CREATE INDEX inspection_events_scope_level_cursor_idx
  ON inspection_events (scope_id, level, created_at DESC, id DESC);
