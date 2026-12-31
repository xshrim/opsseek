-- Retain the current visibility of existing channels on rollback.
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
     AND EXISTS (SELECT 1 FROM chain WHERE parent_id IS NULL)
     AND (target=ch.scope_id OR ch.share_mode='all'
       OR (ch.share_mode='selected' AND EXISTS (
          SELECT 1 FROM chain WHERE id=ANY(ch.shared_scope_ids)
            AND id<>ch.scope_id AND resource_scope_contains(ch.scope_id,id)
       )));
$$;
