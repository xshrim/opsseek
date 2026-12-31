-- Refuse to discard an active specialized grant on rollback.
DELETE FROM roles WHERE builtin AND name ~ '^(Platform|Team|Project)Notification(Channel|Rule)Manager$';
INSERT INTO role_permissions(role_id,permission)
SELECT role_id,'notification:manage' FROM role_permissions
WHERE permission IN ('notification:channel:manage','notification:rule:manage')
GROUP BY role_id HAVING count(*)=2;
DELETE FROM role_permissions WHERE permission IN (
  'notification:channel:manage','notification:channel:use','notification:rule:manage','notification:delivery:read'
);
UPDATE authorization_revision SET revision=revision+1 WHERE id=true;
DROP FUNCTION notification_channel_allows(notification_channels,text);
-- Older binaries inherit every active channel.
UPDATE notification_channels SET status='disabled' WHERE share_mode<>'all' AND status='active';
ALTER TABLE notification_channels DROP COLUMN share_mode, DROP COLUMN shared_scope_ids;
INSERT INTO resource_role_permissions(role_id,permission)
SELECT id,p FROM resource_roles CROSS JOIN unnest(ARRAY['notification:read','notification:manage','notification:test','notification:retry']) p
WHERE builtin AND (name='ResourceAdmin' OR (name='ResourceViewer' AND p='notification:read'));
