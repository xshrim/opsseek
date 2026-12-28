ALTER TABLE inspection_tasks
    ADD COLUMN target_labels jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD CONSTRAINT inspection_tasks_target_labels_check CHECK (jsonb_typeof(target_labels) = 'object');
