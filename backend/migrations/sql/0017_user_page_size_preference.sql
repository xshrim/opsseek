ALTER TABLE users
    ADD COLUMN page_size integer NOT NULL DEFAULT 20,
    ADD CONSTRAINT users_page_size_check CHECK (page_size IN (10, 20, 50, 100));
