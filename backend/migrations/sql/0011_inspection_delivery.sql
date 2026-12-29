ALTER TABLE notification_channel_test_limits RENAME TO notification_channel_limits;
ALTER TABLE inspection_notification_rules
 DROP COLUMN priority, DROP COLUMN condition_match,
 DROP COLUMN subject_template, DROP COLUMN body_template;
CREATE INDEX inspection_notification_rules_scope_idx ON inspection_notification_rules(scope_id,created_at,id) WHERE deleted_at IS NULL;
