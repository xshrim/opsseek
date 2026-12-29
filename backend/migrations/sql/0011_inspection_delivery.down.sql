DROP INDEX inspection_notification_rules_scope_idx;
ALTER TABLE inspection_notification_rules
 ADD COLUMN priority integer NOT NULL DEFAULT 0 CHECK(priority BETWEEN -1000 AND 1000),
 ADD COLUMN condition_match text NOT NULL DEFAULT 'all' CHECK(condition_match IN ('all','any')),
 ADD COLUMN subject_template text NOT NULL DEFAULT '{{task}}' CHECK(length(btrim(subject_template))>=1 AND length(subject_template)<=500),
 ADD COLUMN body_template text NOT NULL DEFAULT '{{content}}' CHECK(length(btrim(body_template))>=1 AND length(body_template)<=20000);
ALTER TABLE inspection_notification_rules ALTER COLUMN subject_template DROP DEFAULT, ALTER COLUMN body_template DROP DEFAULT;
CREATE INDEX inspection_notification_rules_scope_idx ON inspection_notification_rules(scope_id,priority DESC) WHERE deleted_at IS NULL;
ALTER TABLE notification_channel_limits RENAME TO notification_channel_test_limits;
