DROP VIEW inspection_events;
DROP INDEX inspection_events_scope_created_idx, inspection_events_scope_level_cursor_idx;
ALTER TABLE inspection_runs
    DROP COLUMN unchecked,
    ADD COLUMN notification_level text NOT NULL DEFAULT '' CHECK (notification_level IN ('','normal','notice','warning','critical')),
    ADD COLUMN notification_content text NOT NULL DEFAULT '';
ALTER TABLE inspection_attempts ADD COLUMN events jsonb NOT NULL DEFAULT '[]';
ALTER TABLE inspection_attempts ALTER COLUMN events DROP DEFAULT;

CREATE TABLE inspection_batch_reports (
    run_id text NOT NULL,
    execution_id text NOT NULL,
    result jsonb NOT NULL,
    CONSTRAINT inspection_batch_reports_result_check CHECK ((jsonb_typeof(result) = 'object'::text))
);

CREATE TABLE inspection_events (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    run_id text NOT NULL,
    task_id text,
    scope_id text NOT NULL,
    level text NOT NULL,
    title text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT inspection_events_level_check CHECK ((level = ANY (ARRAY['critical'::text, 'warning'::text, 'notice'::text, 'info'::text]))),
    CONSTRAINT inspection_events_title_check CHECK (((length(btrim(title)) >= 1) AND (length(title) <= 500)))
);
ALTER TABLE ONLY inspection_batch_reports
    ADD CONSTRAINT inspection_batch_reports_pkey PRIMARY KEY (run_id, execution_id);

ALTER TABLE ONLY inspection_events
    ADD CONSTRAINT inspection_events_pkey PRIMARY KEY (id);

ALTER TABLE ONLY inspection_events
    ADD CONSTRAINT inspection_events_run_id_level_title_key UNIQUE (run_id, level, title);
CREATE INDEX inspection_events_level_created_idx ON inspection_events USING btree (level, created_at DESC);

CREATE INDEX inspection_events_scope_created_idx ON inspection_events USING btree (scope_id, created_at DESC, id DESC);

CREATE INDEX inspection_events_scope_level_cursor_idx ON inspection_events USING btree (scope_id, level, created_at DESC, id DESC);
ALTER TABLE ONLY inspection_batch_reports
    ADD CONSTRAINT inspection_batch_reports_run_id_fkey FOREIGN KEY (run_id) REFERENCES inspection_runs(id) ON DELETE CASCADE;

ALTER TABLE ONLY inspection_events
    ADD CONSTRAINT inspection_events_run_id_fkey FOREIGN KEY (run_id) REFERENCES inspection_runs(id) ON DELETE CASCADE;

ALTER TABLE ONLY inspection_events
    ADD CONSTRAINT inspection_events_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY inspection_events
    ADD CONSTRAINT inspection_events_task_id_fkey FOREIGN KEY (task_id) REFERENCES inspection_tasks(id) ON DELETE RESTRICT;
