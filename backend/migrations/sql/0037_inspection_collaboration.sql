ALTER TABLE inspection_tasks ADD COLUMN collaboration smallint NOT NULL DEFAULT 2 CHECK (collaboration BETWEEN 1 AND 5);
