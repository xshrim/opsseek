ALTER TABLE application_dependencies ADD COLUMN direction text NOT NULL DEFAULT 'forward'
    CHECK (direction IN ('forward', 'reverse', 'both'));
ALTER TABLE application_relations ADD COLUMN direction text NOT NULL DEFAULT 'forward'
    CHECK (direction IN ('forward', 'reverse', 'both'));
