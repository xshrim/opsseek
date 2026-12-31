-- Preserve existing delivery policies. New channels require explicit sharing.
ALTER TABLE notification_channels
    ADD COLUMN share_mode text NOT NULL DEFAULT 'all',
    ADD COLUMN shared_scope_ids text[] NOT NULL DEFAULT '{}',
    ADD CONSTRAINT notification_channel_sharing CHECK (
      (share_mode IN ('local','all') AND cardinality(shared_scope_ids)=0)
      OR (share_mode='selected' AND cardinality(shared_scope_ids) BETWEEN 1 AND 500)
    );
ALTER TABLE notification_channels ALTER COLUMN share_mode SET DEFAULT 'local';

-- A selected team includes its projects. Both the owner and the selected
-- branch must still be ancestors of the requested scope.
CREATE FUNCTION notification_channel_allows(ch notification_channels, target text)
RETURNS boolean LANGUAGE sql STABLE AS $$
  WITH RECURSIVE chain(id,parent_id) AS (
    SELECT id,parent_scope_id FROM scopes
      WHERE id=target AND status='active' AND deleted_at IS NULL
    UNION
    SELECT s.id,s.parent_scope_id FROM scopes s JOIN chain c ON s.id=c.parent_id
      WHERE s.status='active' AND s.deleted_at IS NULL
  )
  SELECT EXISTS (SELECT 1 FROM chain WHERE id=ch.scope_id)
     AND EXISTS (SELECT 1 FROM chain WHERE parent_id IS NULL)
     AND (target=ch.scope_id OR ch.share_mode='all'
       OR (ch.share_mode='selected' AND EXISTS (
          SELECT 1 FROM chain WHERE id=ANY(ch.shared_scope_ids)
            AND id<>ch.scope_id AND resource_scope_contains(ch.scope_id,id)
       )));
$$;

INSERT INTO role_permissions(role_id,permission)
SELECT role_id,'notification:delivery:read' FROM role_permissions WHERE permission='notification:read';
INSERT INTO role_permissions(role_id,permission)
SELECT role_id,p FROM role_permissions CROSS JOIN unnest(ARRAY[
    'notification:channel:manage','notification:channel:use','notification:rule:manage']) AS p
WHERE permission='notification:manage';
DELETE FROM role_permissions WHERE permission='notification:manage';

-- Dedicated roles can be granted independently, including via groups.
WITH added AS (
  INSERT INTO roles(name,scope_type)
  SELECT initcap(scope)||'Notification'||domain||'Manager',scope
  FROM unnest(ARRAY['platform','team','project']) scope
  CROSS JOIN unnest(ARRAY['Channel','Rule']) domain
  RETURNING id,name
)
INSERT INTO role_permissions(role_id,permission)
SELECT id,p FROM added CROSS JOIN LATERAL unnest(
  ARRAY['organization:read','notification:read'] ||
  CASE WHEN name LIKE '%ChannelManager'
    THEN ARRAY['notification:channel:manage','notification:test']
    ELSE ARRAY['notification:rule:manage','notification:channel:use','notification:delivery:read']
  END
) p;
UPDATE authorization_revision SET revision=revision+1 WHERE id=true;

-- A grant on a single resource is not a notification scope grant.
DELETE FROM resource_role_permissions p USING resource_roles r
WHERE p.role_id=r.id AND r.builtin AND r.name IN ('ResourceAdmin','ResourceViewer')
AND p.permission IN ('notification:read','notification:manage','notification:test','notification:retry');
