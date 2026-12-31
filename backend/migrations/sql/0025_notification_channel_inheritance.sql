-- A channel is available at its owner and all active descendants.
CREATE OR REPLACE FUNCTION notification_channel_allows(ch notification_channels, target text)
RETURNS boolean LANGUAGE sql STABLE AS $$
  WITH RECURSIVE chain(id,parent_id) AS (
    SELECT id,parent_scope_id FROM scopes
      WHERE id=target AND status='active' AND deleted_at IS NULL
    UNION
    SELECT s.id,s.parent_scope_id FROM scopes s JOIN chain c ON s.id=c.parent_id
      WHERE s.status='active' AND s.deleted_at IS NULL
  )
  SELECT EXISTS (SELECT 1 FROM chain WHERE id=ch.scope_id)
     AND EXISTS (SELECT 1 FROM chain WHERE parent_id IS NULL);
$$;

ALTER TABLE notification_channels DROP COLUMN share_mode, DROP COLUMN shared_scope_ids;
