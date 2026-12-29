ALTER TABLE inspection_runs DROP COLUMN window_end;
ALTER TABLE inspection_jobs DROP COLUMN idempotency_key;
ALTER TABLE inspection_run_targets DROP CONSTRAINT inspection_run_targets_status_check,
 ADD CONSTRAINT inspection_run_targets_status_check CHECK(status IN ('pending','succeeded','failed','not_checked','cancelled','forbidden'));
ALTER TABLE inspection_attempts DROP COLUMN report_markdown;
