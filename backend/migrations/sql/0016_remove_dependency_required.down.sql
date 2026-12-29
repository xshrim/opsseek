-- Restore the original default. Per-binding flags cannot be recovered.
ALTER TABLE application_dependencies ADD COLUMN required boolean DEFAULT true NOT NULL;
