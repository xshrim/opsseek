-- Direct grants depend on the resource's scope and visibility, not its configuration.
CREATE TRIGGER resources_authorization_revision_update AFTER UPDATE ON resources
FOR EACH ROW WHEN (ROW(OLD.scope_id,OLD.deleted_at) IS DISTINCT FROM ROW(NEW.scope_id,NEW.deleted_at))
EXECUTE FUNCTION bump_authorization_revision();
CREATE TRIGGER resources_authorization_revision_delete AFTER DELETE ON resources
FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();
