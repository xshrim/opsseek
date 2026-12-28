ALTER TABLE inspection_tasks
    ADD COLUMN provider_id text NOT NULL DEFAULT '',
    ADD COLUMN model_name text NOT NULL DEFAULT '',
    ADD CONSTRAINT inspection_model_pair CHECK ((provider_id = '') = (model_name = ''));
