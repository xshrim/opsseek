ALTER TABLE inspection_runs ADD COLUMN report_attempt integer CHECK (report_attempt > 0);
ALTER TABLE inspection_attempts
 ADD COLUMN target_states jsonb NOT NULL DEFAULT '[]',
 ADD COLUMN execution_ids text[] NOT NULL DEFAULT '{}',
 ADD COLUMN evidence_ids text[] NOT NULL DEFAULT '{}',
 ADD COLUMN tool_call_count integer NOT NULL DEFAULT 0,
 ADD COLUMN total_tokens bigint NOT NULL DEFAULT 0,
 ADD COLUMN result_level text NOT NULL DEFAULT '',
 ADD COLUMN unchecked text[] NOT NULL DEFAULT '{}';
