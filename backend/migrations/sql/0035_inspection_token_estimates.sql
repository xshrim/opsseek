ALTER TABLE inspection_runs ADD COLUMN estimated boolean NOT NULL DEFAULT false;
ALTER TABLE inspection_attempts ADD COLUMN estimated boolean NOT NULL DEFAULT false;
