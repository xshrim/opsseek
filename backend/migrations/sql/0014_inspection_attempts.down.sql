ALTER TABLE inspection_attempts DROP COLUMN target_states, DROP COLUMN execution_ids,
 DROP COLUMN evidence_ids, DROP COLUMN tool_call_count, DROP COLUMN total_tokens,
 DROP COLUMN result_level, DROP COLUMN unchecked;
ALTER TABLE inspection_runs DROP COLUMN report_attempt;
