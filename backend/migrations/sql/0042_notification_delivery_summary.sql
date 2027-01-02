CREATE INDEX inspection_notifications_scope_completed_idx
    ON inspection_run_notifications (scope_id, completed_at DESC) INCLUDE (status)
    WHERE status IN ('succeeded', 'failed');
