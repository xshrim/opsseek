ALTER TABLE inspection_tasks
    DROP CONSTRAINT inspection_model_pair,
    DROP COLUMN model_name,
    DROP COLUMN provider_id;
