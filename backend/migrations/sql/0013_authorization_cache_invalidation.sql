-- Scope filters depend on identities, organization hierarchy and role grants.
-- Model tests, catalog metadata and resource observations do not change grants.
DROP TRIGGER engine_scope_bindings_authorization_revision ON engine_scope_bindings;
DROP TRIGGER engines_authorization_revision ON engines;
DROP TRIGGER experts_authorization_revision ON experts;
DROP TRIGGER expert_groups_authorization_revision ON expert_groups;
DROP TRIGGER provider_scope_bindings_authorization_revision ON provider_scope_bindings;
DROP TRIGGER providers_authorization_revision ON providers;
DROP TRIGGER resource_relations_authorization_revision ON resource_relations;
DROP TRIGGER resources_authorization_revision ON resources;
DROP TRIGGER scope_defaults_authorization_revision ON scope_defaults;
DROP TRIGGER skill_scope_defaults_authorization_revision ON skill_scope_defaults;
DROP TRIGGER skill_versions_authorization_revision ON skill_versions;
DROP TRIGGER skills_authorization_revision ON skills;

DROP TRIGGER users_authorization_revision ON users;
CREATE TRIGGER users_authorization_revision_write AFTER INSERT OR DELETE ON users
FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();
CREATE TRIGGER users_authorization_revision_update AFTER UPDATE ON users
FOR EACH ROW WHEN (ROW(OLD.status,OLD.deleted_at) IS DISTINCT FROM ROW(NEW.status,NEW.deleted_at))
EXECUTE FUNCTION bump_authorization_revision();

DROP TRIGGER groups_authorization_revision ON groups;
CREATE TRIGGER groups_authorization_revision_write AFTER INSERT OR DELETE ON groups
FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();
CREATE TRIGGER groups_authorization_revision_update AFTER UPDATE ON groups
FOR EACH ROW WHEN (ROW(OLD.status,OLD.deleted_at) IS DISTINCT FROM ROW(NEW.status,NEW.deleted_at))
EXECUTE FUNCTION bump_authorization_revision();

DROP TRIGGER scopes_authorization_revision ON scopes;
CREATE TRIGGER scopes_authorization_revision_write AFTER INSERT OR DELETE ON scopes
FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();
CREATE TRIGGER scopes_authorization_revision_update AFTER UPDATE ON scopes
FOR EACH ROW WHEN (ROW(OLD.parent_scope_id,OLD.status,OLD.deleted_at) IS DISTINCT FROM ROW(NEW.parent_scope_id,NEW.status,NEW.deleted_at))
EXECUTE FUNCTION bump_authorization_revision();
