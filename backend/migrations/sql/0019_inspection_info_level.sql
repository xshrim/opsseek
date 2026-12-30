ALTER TABLE inspection_runs DROP CONSTRAINT inspection_runs_result_level_check;
UPDATE inspection_runs SET result_level='info' WHERE result_level='normal';
UPDATE inspection_attempts SET result_level='info' WHERE result_level='normal';
ALTER TABLE inspection_runs ALTER COLUMN result_level SET DEFAULT 'info';
ALTER TABLE inspection_runs ADD CONSTRAINT inspection_runs_result_level_check
  CHECK (result_level IN ('info','notice','warning','critical'));

-- Only rewrite level comparisons. Labels and other fields may use the same literal.
UPDATE inspection_notification_rules
SET conditions = (
  SELECT jsonb_agg(
    CASE WHEN cond @> '{"field":"level","values":["normal"]}' THEN
      jsonb_set(cond, '{values}', (
        SELECT jsonb_agg(CASE WHEN val = '"normal"' THEN '"info"'::jsonb ELSE val END ORDER BY idx)
        FROM jsonb_array_elements(cond->'values') WITH ORDINALITY AS vals(val, idx)
      ))
    ELSE cond END ORDER BY pos)
  FROM jsonb_array_elements(conditions) WITH ORDINALITY AS items(cond, pos)
)
WHERE conditions @> '[{"field":"level","values":["normal"]}]';
