ALTER TABLE inspection_runs ADD COLUMN window_end timestamptz;
UPDATE inspection_runs SET window_end=window_start+interval '1 minute';
ALTER TABLE inspection_runs ALTER COLUMN window_end SET NOT NULL;
ALTER TABLE inspection_jobs ADD COLUMN idempotency_key text;
UPDATE inspection_jobs SET idempotency_key=run_id;
ALTER TABLE inspection_jobs ALTER COLUMN idempotency_key SET NOT NULL,
 ADD UNIQUE(idempotency_key), ADD CHECK(length(btrim(idempotency_key)) BETWEEN 1 AND 200);
ALTER TABLE inspection_run_targets DROP CONSTRAINT inspection_run_targets_status_check,
 ADD CONSTRAINT inspection_run_targets_status_check CHECK(status IN ('pending','running','succeeded','failed','not_checked','cancelled','forbidden'));
ALTER TABLE inspection_attempts ADD COLUMN report_markdown text NOT NULL DEFAULT '';
ALTER TABLE inspection_attempts ALTER COLUMN report_markdown DROP DEFAULT;
