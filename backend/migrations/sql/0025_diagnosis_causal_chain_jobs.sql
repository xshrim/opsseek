ALTER TABLE diagnosis_runs
    ADD COLUMN causal_chain_status text NOT NULL DEFAULT 'not_started',
    ADD COLUMN causal_chain_attempt integer NOT NULL DEFAULT 0,
    ADD COLUMN causal_chain_lease_owner text NOT NULL DEFAULT '',
    ADD COLUMN causal_chain_lease_until timestamptz,
    ADD CONSTRAINT diagnosis_runs_causal_chain_status_check
        CHECK (causal_chain_status IN ('not_started','queued','running','succeeded','failed')),
    ADD CONSTRAINT diagnosis_runs_causal_chain_attempt_check
        CHECK (causal_chain_attempt BETWEEN 0 AND 3);

UPDATE diagnosis_runs r
SET causal_chain_status = CASE
    WHEN EXISTS (SELECT 1 FROM diagnosis_causal_chains c WHERE c.run_id=r.id) THEN 'succeeded'
    WHEN EXISTS (SELECT 1 FROM diagnosis_reports p WHERE p.run_id=r.id) THEN 'queued'
    ELSE 'not_started'
END;

CREATE INDEX diagnosis_causal_chain_jobs
    ON diagnosis_runs(causal_chain_status,causal_chain_lease_until,id)
    WHERE causal_chain_status IN ('queued','running');
