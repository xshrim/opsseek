-- Current schema and builtin seed data. This project ships one initialization SQL file.
CREATE EXTENSION IF NOT EXISTS pgcrypto WITH SCHEMA public;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'vector') THEN
        RAISE EXCEPTION 'pgvector must be installed before OpsSeek migrations';
    END IF;
END
$$;

SET LOCAL check_function_bodies = false;

CREATE FUNCTION ai_workflow_runs_touch() RETURNS trigger
    LANGUAGE plpgsql
    AS $$ BEGIN NEW.updated_at = now(); RETURN NEW; END $$;

CREATE FUNCTION assert_capability_mutable(p_kind text, p_id text, p_version text DEFAULT NULL::text) RETURNS void
    LANGUAGE plpgsql
    AS $$
DECLARE
    builtin boolean;
BEGIN
    PERFORM pg_advisory_xact_lock(5715157343627166540);
    IF p_kind='skill' THEN SELECT source='built-in' INTO builtin FROM skills WHERE id=p_id;
    ELSIF p_kind='expert' THEN SELECT source='built-in' INTO builtin FROM experts WHERE id=p_id;
    ELSE SELECT source='built-in' INTO builtin FROM expert_groups WHERE id=p_id; END IF;
    IF builtin THEN RAISE EXCEPTION 'built-in capabilities are read-only' USING ERRCODE='23514'; END IF;
    IF EXISTS(SELECT 1 FROM capability_references(p_kind,p_id,p_version)) THEN RAISE EXCEPTION 'capability is referenced'; END IF;
END;
$$;

CREATE FUNCTION bump_authorization_revision() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    UPDATE authorization_revision SET revision = revision + 1 WHERE id = true;
    RETURN COALESCE(NEW, OLD);
END;
$$;

CREATE FUNCTION capability_bindings(data jsonb) RETURNS TABLE(kind text, object_id text, version_id text)
    LANGUAGE plpgsql IMMUTABLE
    AS $$
BEGIN
    RETURN QUERY SELECT 'skill', data->>'skill_id', NULLIF(data->>'skill_version_id','') WHERE NULLIF(data->>'skill_id','') IS NOT NULL
    UNION ALL SELECT 'expert', data->>'expert_id', NULLIF(data->>'expert_version_id','') WHERE NULLIF(data->>'expert_id','') IS NOT NULL
    UNION ALL SELECT 'expert_group', data->>'expert_group_id', NULLIF(data->>'expert_group_version_id','') WHERE NULLIF(data->>'expert_group_id','') IS NOT NULL
    UNION ALL SELECT 'skill', b->>'skill_id', NULLIF(b->>'skill_version_id','') FROM jsonb_array_elements(COALESCE(data->'skill_bindings','[]')) b
    UNION ALL SELECT binding.* FROM jsonb_array_elements(COALESCE(data->'nodes','[]')) n CROSS JOIN LATERAL capability_bindings(n->'config') binding;
END;
$$;

CREATE FUNCTION capability_references(p_kind text, p_id text, p_version text DEFAULT NULL::text) RETURNS TABLE(kind text, id text, name text)
    LANGUAGE sql STABLE
    AS $$
    SELECT DISTINCT r.kind,r.id,r.name FROM capability_reference_sources r
     WHERE r.target_kind=p_kind AND r.object_id=p_id::text
       AND (p_version IS NULL OR r.version_id IS NULL OR r.version_id=p_version::text);
$$;

CREATE FUNCTION guard_capability_delete() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    kind text := TG_ARGV[0];
    owner_id text;
    version_id text;
BEGIN
    IF OLD.deleted_at IS NOT NULL THEN RAISE EXCEPTION 'deleted capability cannot be changed' USING ERRCODE='23514'; END IF;
    IF NEW.deleted_at IS DISTINCT FROM OLD.deleted_at THEN
        IF TG_NARGS=2 THEN
            owner_id := (to_jsonb(OLD)->>TG_ARGV[1])::text;
            version_id := OLD.id;
        ELSE owner_id:=OLD.id; END IF;
        PERFORM assert_capability_mutable(kind,owner_id,version_id);
    END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION lock_capability_catalog() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(5715157343627166540);
    RETURN NULL;
END;
$$;

CREATE FUNCTION notify_observation() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    PERFORM pg_notify('opsseek_observation', TG_ARGV[0] || ':' || COALESCE(NEW.scope_id, OLD.scope_id, ''));
    RETURN NULL;
END;
$$;

CREATE FUNCTION pin_capability_bindings(data jsonb) RETURNS jsonb
    LANGUAGE plpgsql
    AS $$
DECLARE
    kind text;
    b record;
BEGIN
    FOREACH kind IN ARRAY ARRAY['skill','expert','expert_group'] LOOP
        IF NULLIF(data->>(kind||'_id'),'') IS NOT NULL THEN
            data:=jsonb_set(data,ARRAY[kind||'_version_id'],to_jsonb(resolve_capability_version(kind,data->>(kind||'_id'),data->>(kind||'_version_id'))));
        END IF;
    END LOOP;
    FOR b IN SELECT * FROM capability_bindings(data) LOOP
        PERFORM resolve_capability_version(b.kind,b.object_id,b.version_id);
    END LOOP;
    RETURN data;
END;
$$;

CREATE FUNCTION prevent_disabling_referenced_notification_channel() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.status='disabled' AND OLD.status<>'disabled' AND EXISTS (
        SELECT 1 FROM inspection_notification_rule_channels route
        JOIN inspection_notification_rules rule ON rule.id=route.rule_id
        WHERE route.channel_id=OLD.id AND rule.deleted_at IS NULL
    ) THEN
        RAISE EXCEPTION 'notification channel is referenced' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION prevent_expert_group_version_changes() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.config IS DISTINCT FROM OLD.config THEN
        PERFORM assert_capability_mutable('expert_group', OLD.group_id, OLD.id);
        NEW.revision := OLD.revision + 1;
    END IF;
    IF ROW(NEW.group_id, NEW.version, NEW.created_by, NEW.created_at)
       IS DISTINCT FROM ROW(OLD.group_id, OLD.version, OLD.created_by, OLD.created_at)
       OR NOT (NEW.status = OLD.status OR (OLD.status = 'draft' AND NEW.status IN ('published', 'disabled')) OR (OLD.status = 'published' AND NEW.status = 'disabled'))
       OR (OLD.status <> 'draft' AND NEW.published_at IS DISTINCT FROM OLD.published_at)
    THEN
        RAISE EXCEPTION 'expert group versions are immutable';
    END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION prevent_expert_version_changes() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.config IS DISTINCT FROM OLD.config THEN
        PERFORM assert_capability_mutable('expert', OLD.expert_id, OLD.id);
        NEW.revision := OLD.revision + 1;
    END IF;
    IF ROW(NEW.expert_id, NEW.version, NEW.created_by, NEW.created_at)
       IS DISTINCT FROM ROW(OLD.expert_id, OLD.version, OLD.created_by, OLD.created_at)
       OR NOT (NEW.status = OLD.status OR (OLD.status = 'draft' AND NEW.status IN ('published', 'disabled')) OR (OLD.status = 'published' AND NEW.status = 'disabled'))
       OR (OLD.status <> 'draft' AND NEW.published_at IS DISTINCT FROM OLD.published_at)
    THEN
        RAISE EXCEPTION 'expert versions are immutable';
    END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION protect_audit_rows() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'DELETE' AND current_setting('opsk.audit_retention', true) = 'enabled' THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION '% is not allowed on append-only table %', TG_OP, TG_TABLE_NAME;
END;
$$;

CREATE FUNCTION prune_audit_events(p_cutoff timestamp with time zone, p_export_reference text, p_requested_by text) RETURNS bigint
    LANGUAGE plpgsql
    AS $$
DECLARE
    removed bigint;
BEGIN
    IF p_cutoff IS NULL OR p_cutoff >= now() - interval '30 days' THEN
        RAISE EXCEPTION 'audit cutoff must be at least 30 days old';
    END IF;
    IF length(btrim(COALESCE(p_export_reference, ''))) NOT BETWEEN 1 AND 512 THEN
        RAISE EXCEPTION 'export reference is required';
    END IF;
    IF length(btrim(COALESCE(p_requested_by, ''))) NOT BETWEEN 1 AND 255 THEN
        RAISE EXCEPTION 'requested by is required';
    END IF;

    PERFORM pg_advisory_xact_lock(5715441255318348116);
    PERFORM set_config('opsk.audit_retention', 'enabled', true);
    DELETE FROM audit_events WHERE created_at < p_cutoff;
    GET DIAGNOSTICS removed = ROW_COUNT;
    INSERT INTO audit_retention_runs (cutoff, export_reference, requested_by, deleted_count)
    VALUES (p_cutoff, btrim(p_export_reference), btrim(p_requested_by), removed);
    RETURN removed;
END;
$$;

COMMENT ON FUNCTION prune_audit_events(p_cutoff timestamp with time zone, p_export_reference text, p_requested_by text) IS 'Delete exported audit events older than the retention cutoff and append an immutable retention record.';

CREATE FUNCTION resolve_capability_version(p_kind text, p_id text, p_version text) RETURNS text
    LANGUAGE plpgsql
    AS $$
DECLARE
    chosen text;
BEGIN
    IF p_kind='skill' THEN
        SELECT v.id INTO chosen FROM skills s JOIN skill_versions v ON v.skill_id=s.id
        WHERE s.id=p_id::text AND s.deleted_at IS NULL AND v.deleted_at IS NULL AND s.status='active' AND v.status='published'
          AND (NULLIF(p_version,'') IS NULL OR v.id=p_version::text)
        ORDER BY v.version DESC LIMIT 1;
    ELSIF p_kind='expert' THEN
        SELECT v.id INTO chosen FROM experts s JOIN expert_versions v ON v.expert_id=s.id
        WHERE s.id=p_id::text AND s.deleted_at IS NULL AND v.deleted_at IS NULL AND s.status='active' AND v.status='published'
          AND (NULLIF(p_version,'') IS NULL OR v.id=p_version::text) ORDER BY v.version DESC LIMIT 1;
    ELSE
        SELECT v.id INTO chosen FROM expert_groups s JOIN expert_group_versions v ON v.group_id=s.id
        WHERE s.id=p_id::text AND s.deleted_at IS NULL AND v.deleted_at IS NULL AND s.status='active' AND v.status='published'
          AND (NULLIF(p_version,'') IS NULL OR v.id=p_version::text) ORDER BY v.version DESC LIMIT 1;
    END IF;
    IF chosen IS NULL THEN RAISE EXCEPTION 'capability version is unavailable' USING ERRCODE='23514'; END IF;
    RETURN chosen;
END;
$$;

CREATE FUNCTION resource_scope_contains(ancestor_id text, descendant_id text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    WITH RECURSIVE chain(id) AS (
        SELECT descendant_id
        UNION
        SELECT scopes.parent_scope_id
          FROM scopes
          JOIN chain ON chain.id = scopes.id
         WHERE scopes.parent_scope_id IS NOT NULL
    )
    SELECT EXISTS (SELECT 1 FROM chain WHERE id = ancestor_id);
$$;

CREATE FUNCTION set_knowledge_source_metadata() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    provider_id text;
    model_name text;
    source_type text;
    base_url text;
    dataset_id text;
    document_count integer;
    documents jsonb;
BEGIN
    IF NEW.kind <> 'KnowledgeBase' THEN
        NEW.knowledge_source_hash := '';
        NEW.knowledge_embedding_provider_id := '';
        NEW.knowledge_embedding_model := '';
        NEW.knowledge_document_count := 0;
        RETURN NEW;
    END IF;

    source_type := COALESCE(NEW.config->>'source_type', 'local');
    provider_id := COALESCE(NEW.config->>'embedding_provider_id', '');
    model_name := COALESCE(NEW.config->>'embedding_model', '');
    base_url := COALESCE(NEW.config->>'base_url', '');
    dataset_id := COALESCE(NEW.config->>'dataset_id', '');
    documents := COALESCE(NEW.config->'documents', '[]'::jsonb);
    document_count := CASE WHEN source_type = 'local' AND jsonb_typeof(documents) = 'array' THEN jsonb_array_length(documents) ELSE 0 END;

    NEW.knowledge_embedding_provider_id := provider_id;
    NEW.knowledge_embedding_model := model_name;
    NEW.knowledge_document_count := document_count;
    NEW.knowledge_source_hash := encode(digest(
        jsonb_build_object('source_type', source_type, 'base_url', base_url, 'dataset_id', dataset_id, 'provider', provider_id, 'model', model_name, 'documents', documents)::text,
        'sha256'
    ), 'hex');
    RETURN NEW;
END;
$$;

CREATE FUNCTION validate_application_runtime() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE app_runtime text; resource_kind text;
BEGIN
  SELECT runtime_kind INTO app_runtime FROM applications WHERE id = NEW.application_id AND deleted_at IS NULL;
  SELECT kind INTO resource_kind FROM resources WHERE id = NEW.target_resource_id AND deleted_at IS NULL;
  IF app_runtime IS NULL THEN
    RAISE EXCEPTION 'application runtime kind is missing' USING ERRCODE = '23514';
  END IF;
  IF NEW.runtime_kind <> app_runtime
     OR (app_runtime = 'virtual_machine' AND resource_kind <> 'Host')
     OR (app_runtime = 'containerized' AND resource_kind <> 'Docker')
     OR (app_runtime = 'cloud_native' AND resource_kind <> 'Kubernetes') THEN
    RAISE EXCEPTION 'application instance resource kind does not match application runtime kind' USING ERRCODE = '23514';
  END IF;
  IF app_runtime = 'virtual_machine' AND COALESCE(NEW.selector->>'process_command_line', '') = '' THEN
    RAISE EXCEPTION 'Host instances require selector.process_command_line' USING ERRCODE = '23514';
  END IF;
  IF app_runtime = 'containerized' AND COALESCE(NEW.selector->>'container_name', '') = '' THEN
    RAISE EXCEPTION 'Docker instances require selector.container_name' USING ERRCODE = '23514';
  END IF;
  IF app_runtime = 'cloud_native' AND (COALESCE(NEW.selector->>'namespace', '') = '' OR COALESCE(NEW.selector->>'workload_kind', '') = '' OR COALESCE(NEW.selector->>'workload_name', '') = '') THEN
    RAISE EXCEPTION 'Kubernetes instances require namespace, workload_kind and workload_name' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END;
$$;

CREATE FUNCTION validate_application_target() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE project_scope text; target_scope text;
BEGIN
  SELECT p.scope_id INTO project_scope FROM applications a JOIN projects p ON p.id=a.project_id WHERE a.id=NEW.application_id AND a.deleted_at IS NULL;
  SELECT scope_id INTO target_scope FROM resources WHERE id=NEW.target_resource_id AND deleted_at IS NULL;
  IF project_scope IS NULL OR target_scope IS NULL OR NOT resource_scope_contains(target_scope, project_scope) THEN
    RAISE EXCEPTION 'application target resource is outside project scope' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
END; $$;

CREATE FUNCTION validate_capability_references() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    b record;
    data jsonb;
    capability_kind text;
    inherited_default boolean;
BEGIN
    IF TG_TABLE_NAME='diagnosis_messages' THEN
        IF TG_OP='INSERT' THEN
            NEW.metadata:=NEW.metadata||jsonb_build_object(
                'skill_version_default',NULLIF(NEW.metadata->>'skill_id','') IS NOT NULL AND NULLIF(NEW.metadata->>'skill_version_id','') IS NULL,
                'expert_version_default',NULLIF(NEW.metadata->>'expert_id','') IS NOT NULL AND NULLIF(NEW.metadata->>'expert_version_id','') IS NULL,
                'expert_group_version_default',NULLIF(NEW.metadata->>'expert_group_id','') IS NOT NULL AND NULLIF(NEW.metadata->>'expert_group_version_id','') IS NULL);
            NEW.metadata:=pin_capability_bindings(NEW.metadata);
        ELSIF NEW.metadata IS DISTINCT FROM OLD.metadata THEN
            FOREACH capability_kind IN ARRAY ARRAY['skill','expert','expert_group'] LOOP
                IF NULLIF(OLD.metadata->>(capability_kind||'_id'),'') IS NULL AND NULLIF(NEW.metadata->>(capability_kind||'_id'),'') IS NOT NULL THEN
                    SELECT COALESCE((m.metadata->>(capability_kind||'_version_default'))::boolean,false) INTO inherited_default
                    FROM diagnosis_messages m WHERE m.session_id=NEW.session_id AND m.role='user'
                      AND m.id<>NEW.id AND m.created_at<=NEW.created_at AND NULLIF(m.metadata->>(capability_kind||'_id'),'') IS NOT NULL
                    ORDER BY m.created_at DESC,m.id DESC LIMIT 1;
                    NEW.metadata:=jsonb_set(NEW.metadata,ARRAY[capability_kind||'_version_default'],to_jsonb(COALESCE(inherited_default,false)));
                END IF;
            END LOOP;
            NEW.metadata:=pin_capability_bindings(NEW.metadata);
        END IF;
    ELSIF TG_TABLE_NAME='inspection_tasks' THEN
        IF NEW.deleted_at IS NOT NULL THEN RETURN NEW; END IF;
        IF NEW.status='active' THEN
            PERFORM resolve_capability_version('skill',NEW.skill_id::text,NEW.skill_version_id::text) WHERE NEW.skill_id IS NOT NULL;
            PERFORM resolve_capability_version('expert',NEW.expert_id::text,NEW.expert_version_id::text) WHERE NEW.expert_id IS NOT NULL;
            PERFORM resolve_capability_version('expert_group',NEW.expert_group_id::text,NEW.expert_group_version_id::text) WHERE NEW.expert_group_id IS NOT NULL;
        END IF;
        data:=pin_capability_bindings(to_jsonb(NEW));
        NEW.skill_version_id:=(data->>'skill_version_id')::text;
        NEW.expert_version_id:=(data->>'expert_version_id')::text;
        NEW.expert_group_version_id:=(data->>'expert_group_version_id')::text;
    ELSIF TG_TABLE_NAME='inspection_runs' THEN
        NEW.task_snapshot:=pin_capability_bindings(NEW.task_snapshot);
    ELSIF TG_TABLE_NAME='skill_scope_defaults' THEN
        PERFORM resolve_capability_version('skill',NEW.skill_id::text,NEW.skill_version_id::text);
    ELSIF TG_TABLE_NAME='expert_group_members' THEN
        PERFORM resolve_capability_version('expert',NEW.expert_id::text,NEW.expert_version_id::text);
    ELSE
        IF TG_TABLE_NAME='resources' THEN
            IF NEW.kind<>'Workflow' THEN RETURN NEW; END IF;
        ELSIF TG_TABLE_NAME='expert_group_versions' THEN
            IF NOT EXISTS(SELECT 1 FROM expert_groups WHERE id=NEW.group_id AND deleted_at IS NULL) THEN
                RAISE EXCEPTION 'capability is unavailable' USING ERRCODE='23514';
            END IF;
        ELSE
            IF NOT EXISTS(SELECT 1 FROM experts WHERE id=NEW.expert_id AND deleted_at IS NULL) THEN
                RAISE EXCEPTION 'capability is unavailable' USING ERRCODE='23514';
            END IF;
        END IF;
        FOR b IN SELECT * FROM capability_bindings(NEW.config) LOOP
            PERFORM resolve_capability_version(b.kind,b.object_id,b.version_id);
        END LOOP;
    END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION validate_engine_scope_binding() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE engine_scope text; engine_status text;
BEGIN
    SELECT scope_id, status INTO engine_scope, engine_status
      FROM engines WHERE id = NEW.engine_id AND deleted_at IS NULL;
    IF engine_scope IS NULL OR engine_status <> 'active' OR NOT resource_scope_contains(engine_scope, NEW.scope_id) THEN
        RAISE EXCEPTION 'Engine is unavailable from scope' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END $$;

CREATE FUNCTION validate_expert_group_member() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    version_id text;
    owner_id text;
BEGIN
    version_id := CASE WHEN TG_OP='DELETE' THEN OLD.group_version_id ELSE NEW.group_version_id END;
    SELECT group_id INTO owner_id FROM expert_group_versions WHERE id=version_id;
    PERFORM assert_capability_mutable('expert_group', owner_id, version_id);
    UPDATE expert_group_versions SET revision=revision+1 WHERE id=version_id;
    IF TG_OP='DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION validate_llm_scope_default() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE endpoint_scope text; endpoint_kind text; endpoint_status text;
BEGIN
  SELECT scope_id, kind, status INTO endpoint_scope, endpoint_kind, endpoint_status
    FROM resources WHERE id = NEW.ai_endpoint_resource_id AND deleted_at IS NULL;
  IF endpoint_kind IS DISTINCT FROM 'AIEndpoint' OR endpoint_status IS DISTINCT FROM 'active'
     OR NOT resource_scope_contains(endpoint_scope, NEW.scope_id) THEN
    RAISE EXCEPTION 'default AIEndpoint is unavailable from scope' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END; $$;

CREATE FUNCTION validate_organization_scope() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    actual_scope_type text;
    actual_parent text;
    expected_parent text;
BEGIN
    SELECT scope_type, parent_scope_id
      INTO actual_scope_type, actual_parent
      FROM scopes
     WHERE id = NEW.scope_id
       AND deleted_at IS NULL;

    IF TG_TABLE_NAME = 'platforms' THEN
        IF actual_scope_type <> 'platform' OR actual_parent IS NOT NULL THEN
            RAISE EXCEPTION 'platform must reference a platform root scope' USING ERRCODE = '23514';
        END IF;
    ELSIF TG_TABLE_NAME = 'teams' THEN
        SELECT scope_id INTO expected_parent FROM platforms WHERE id = NEW.platform_id AND deleted_at IS NULL;
        IF actual_scope_type <> 'team' OR actual_parent IS DISTINCT FROM expected_parent THEN
            RAISE EXCEPTION 'team scope does not match platform' USING ERRCODE = '23514';
        END IF;
    ELSIF TG_TABLE_NAME = 'projects' THEN
        SELECT scope_id INTO expected_parent FROM teams WHERE id = NEW.team_id AND platform_id = NEW.platform_id AND deleted_at IS NULL;
        IF actual_scope_type <> 'project' OR actual_parent IS DISTINCT FROM expected_parent THEN
            RAISE EXCEPTION 'project scope does not match team and platform' USING ERRCODE = '23514';
        END IF;
    END IF;

    RETURN NEW;
END;
$$;

CREATE FUNCTION validate_provider_scope_binding() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE provider_scope text; provider_status text;
BEGIN
    SELECT scope_id, status INTO provider_scope, provider_status
      FROM providers WHERE id = NEW.provider_id AND deleted_at IS NULL;
    IF provider_scope IS NULL OR provider_status <> 'active' OR NOT resource_scope_contains(provider_scope, NEW.scope_id) THEN
        RAISE EXCEPTION 'Provider is unavailable from scope' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END $$;

CREATE FUNCTION validate_resource_relation() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    source_scope text;
    target_scope text;
    cycle_found boolean;
BEGIN
    IF NEW.source_resource_id = NEW.target_resource_id THEN
        RAISE EXCEPTION 'resource relation cannot point to itself' USING ERRCODE = '23514';
    END IF;
    SELECT scope_id INTO source_scope FROM resources WHERE id = NEW.source_resource_id AND deleted_at IS NULL;
    SELECT scope_id INTO target_scope FROM resources WHERE id = NEW.target_resource_id AND deleted_at IS NULL;
    IF source_scope IS NULL OR target_scope IS NULL OR NOT resource_scope_contains(target_scope, source_scope) THEN
        RAISE EXCEPTION 'resource relation target is outside the source scope chain' USING ERRCODE = '23514';
    END IF;

    WITH RECURSIVE reachable(id) AS (
        SELECT NEW.target_resource_id
        UNION
        SELECT relation.target_resource_id
          FROM resource_relations relation
          JOIN reachable ON reachable.id = relation.source_resource_id
         WHERE relation.id <> COALESCE(NEW.id, '00000000-0000-0000-0000-000000000000')::text
    )
    SELECT EXISTS (SELECT 1 FROM reachable WHERE id = NEW.source_resource_id) INTO cycle_found;
    IF cycle_found THEN
        RAISE EXCEPTION 'resource relation would create a cycle' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION validate_resource_role_binding() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.subject_type = 'user' AND NOT EXISTS (
        SELECT 1 FROM users WHERE id = NEW.subject_id AND deleted_at IS NULL
    ) THEN
        RAISE EXCEPTION 'resource role binding subject user does not exist' USING ERRCODE = '23503';
    END IF;
    IF NEW.subject_type = 'group' AND NOT EXISTS (
        SELECT 1 FROM groups WHERE id = NEW.subject_id AND deleted_at IS NULL
    ) THEN
        RAISE EXCEPTION 'resource role binding subject group does not exist' USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION validate_resource_scope_move() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    relation record;
    other_scope text;
BEGIN
    IF NEW.scope_id = OLD.scope_id THEN
        RETURN NEW;
    END IF;
    FOR relation IN
        SELECT source_resource_id, target_resource_id
          FROM resource_relations
         WHERE source_resource_id = NEW.id OR target_resource_id = NEW.id
    LOOP
        IF relation.source_resource_id = NEW.id THEN
            SELECT scope_id INTO other_scope FROM resources WHERE id = relation.target_resource_id;
            IF NOT resource_scope_contains(other_scope, NEW.scope_id) THEN
                RAISE EXCEPTION 'resource scope move would invalidate relation' USING ERRCODE = '23514';
            END IF;
        ELSE
            SELECT scope_id INTO other_scope FROM resources WHERE id = relation.source_resource_id;
            IF NOT resource_scope_contains(NEW.scope_id, other_scope) THEN
                RAISE EXCEPTION 'resource scope move would invalidate relation' USING ERRCODE = '23514';
            END IF;
        END IF;
    END LOOP;
    RETURN NEW;
END;
$$;

CREATE FUNCTION validate_role_binding() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    role_scope_type text;
    binding_scope_type text;
    subject_exists boolean;
BEGIN
    SELECT scope_type INTO role_scope_type FROM roles WHERE id = NEW.role_id;
    SELECT scope_type INTO binding_scope_type
      FROM scopes WHERE id = NEW.scope_id AND deleted_at IS NULL;
    IF NEW.subject_type = 'user' THEN
        SELECT EXISTS (SELECT 1 FROM users WHERE id = NEW.subject_id AND deleted_at IS NULL)
          INTO subject_exists;
    ELSE
        SELECT EXISTS (SELECT 1 FROM groups WHERE id = NEW.subject_id AND deleted_at IS NULL AND status = 'active')
          INTO subject_exists;
    END IF;

    IF role_scope_type IS NULL OR binding_scope_type IS NULL OR role_scope_type <> binding_scope_type THEN
        RAISE EXCEPTION 'role binding scope type does not match role' USING ERRCODE = '23514';
    END IF;
    IF NOT subject_exists THEN
        RAISE EXCEPTION 'role binding subject does not exist or is inactive' USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION validate_scope_default() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    default_scope text;
    resource_scope text;
    scope_status text;
BEGIN
    SELECT scope_id INTO resource_scope FROM resources WHERE id = NEW.resource_id AND deleted_at IS NULL;
    SELECT id, status INTO default_scope, scope_status FROM scopes WHERE id = NEW.scope_id AND deleted_at IS NULL;
    IF default_scope IS NULL OR scope_status <> 'active' OR resource_scope IS NULL OR NOT resource_scope_contains(resource_scope, NEW.scope_id) THEN
        RAISE EXCEPTION 'scope default resource is not visible from scope' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION validate_scope_parent() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    parent_type text;
    parent_tenant text;
BEGIN
    IF NEW.scope_type = 'platform' THEN
        IF NEW.parent_scope_id IS NOT NULL THEN
            RAISE EXCEPTION 'platform scope cannot have a parent' USING ERRCODE = '23514';
        END IF;
        RETURN NEW;
    END IF;

    SELECT scope_type, tenant_id
      INTO parent_type, parent_tenant
      FROM scopes
     WHERE id = NEW.parent_scope_id
       AND deleted_at IS NULL;

    IF NOT FOUND THEN
        RAISE EXCEPTION 'scope parent does not exist' USING ERRCODE = '23503';
    END IF;
    IF parent_tenant <> NEW.tenant_id THEN
        RAISE EXCEPTION 'scope parent belongs to a different tenant' USING ERRCODE = '23514';
    END IF;
    IF NEW.scope_type = 'team' AND parent_type <> 'platform' THEN
        RAISE EXCEPTION 'team scope parent must be platform' USING ERRCODE = '23514';
    END IF;
    IF NEW.scope_type = 'project' AND parent_type <> 'team' THEN
        RAISE EXCEPTION 'project scope parent must be team' USING ERRCODE = '23514';
    END IF;

    RETURN NEW;
END;
$$;

CREATE FUNCTION validate_skill_file() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    version_id text;
    owner_id text;
BEGIN
    version_id := CASE WHEN TG_OP='DELETE' THEN OLD.version_id ELSE NEW.version_id END;
    SELECT skill_id INTO owner_id FROM skill_versions WHERE id=version_id;
    IF NOT EXISTS (SELECT 1 FROM skill_versions WHERE id=version_id AND status='draft') THEN
        PERFORM assert_capability_mutable('skill', owner_id, version_id);
    END IF;
    IF TG_OP='DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION validate_skill_scope_default() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    skill_scope text;
    skill_status text;
    version_skill text;
    version_status text;
BEGIN
    SELECT scope_id, status INTO skill_scope, skill_status
      FROM skills WHERE id = NEW.skill_id AND deleted_at IS NULL;
    SELECT skill_id, status INTO version_skill, version_status
      FROM skill_versions WHERE id = NEW.skill_version_id;
    IF skill_status IS DISTINCT FROM 'active'
       OR version_skill IS DISTINCT FROM NEW.skill_id
       OR version_status IS DISTINCT FROM 'published'
       OR NOT resource_scope_contains(skill_scope, NEW.scope_id) THEN
        RAISE EXCEPTION 'default Skill version is unavailable from scope' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION validate_skill_version() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM skills WHERE id=NEW.skill_id AND deleted_at IS NULL) THEN
        RAISE EXCEPTION 'skill version must belong to an active Skill' USING ERRCODE='23514';
    END IF;
    IF TG_OP='UPDATE' AND (
        NEW.skill_id IS DISTINCT FROM OLD.skill_id OR NEW.source_version_id IS DISTINCT FROM OLD.source_version_id OR
        NEW.version IS DISTINCT FROM OLD.version OR NEW.document IS DISTINCT FROM OLD.document OR
        NEW.content_sha256 IS DISTINCT FROM OLD.content_sha256 OR NEW.origin IS DISTINCT FROM OLD.origin OR
        NEW.issues IS DISTINCT FROM OLD.issues OR NEW.release_note IS DISTINCT FROM OLD.release_note
    ) THEN
        PERFORM assert_capability_mutable('skill', OLD.skill_id, OLD.id);
    END IF;
    RETURN NEW;
END;
$$;

CREATE TABLE ai_workflow_runs (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    workflow_resource_id text NOT NULL,
    workflow_version integer NOT NULL,
    execution_id text NOT NULL,
    scope_id text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    current_node_id text DEFAULT ''::text NOT NULL,
    attempt integer DEFAULT 0 NOT NULL,
    input jsonb DEFAULT '{}'::jsonb NOT NULL,
    state jsonb DEFAULT '{}'::jsonb NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    error_message text DEFAULT ''::text NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    completed_at timestamp with time zone,
    lease_until timestamp with time zone,
    CONSTRAINT ai_workflow_runs_attempt_check CHECK ((attempt >= 0)),
    CONSTRAINT ai_workflow_runs_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'queued'::text, 'running'::text, 'waiting_approval'::text, 'succeeded'::text, 'failed'::text, 'cancelled'::text]))),
    CONSTRAINT ai_workflow_runs_workflow_version_check CHECK ((workflow_version > 0))
);

CREATE TABLE application_dependencies (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    application_id text NOT NULL,
    target_resource_id text NOT NULL,
    dependency_kind text NOT NULL,
    binding jsonb DEFAULT '{}'::jsonb NOT NULL,
    required boolean DEFAULT true NOT NULL,
    status text DEFAULT 'unknown'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT application_dependencies_binding_object_check CHECK ((jsonb_typeof(binding) = 'object'::text)),
    CONSTRAINT application_dependencies_dependency_kind_check CHECK ((dependency_kind = ANY (ARRAY['messaging'::text, 'cache'::text, 'database'::text, 'registry'::text, 'configuration'::text, 'repository'::text, 'storage'::text, 'observability'::text, 'other'::text]))),
    CONSTRAINT application_dependencies_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text, 'unknown'::text])))
);

CREATE TABLE application_instances (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    application_id text NOT NULL,
    name text NOT NULL,
    runtime_kind text NOT NULL,
    target_resource_id text NOT NULL,
    selector jsonb DEFAULT '{}'::jsonb NOT NULL,
    log_binding jsonb DEFAULT '{}'::jsonb NOT NULL,
    status text DEFAULT 'unknown'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    endpoints text[] DEFAULT '{}'::text[] NOT NULL,
    endpoints_pending boolean DEFAULT true NOT NULL,
    endpoints_checked_at timestamp with time zone,
    CONSTRAINT application_instances_log_binding_object_check CHECK ((jsonb_typeof(log_binding) = 'object'::text)),
    CONSTRAINT application_instances_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 120))),
    CONSTRAINT application_instances_runtime_kind_check CHECK ((runtime_kind = ANY (ARRAY['virtual_machine'::text, 'containerized'::text, 'cloud_native'::text]))),
    CONSTRAINT application_instances_selector_object_check CHECK ((jsonb_typeof(selector) = 'object'::text)),
    CONSTRAINT application_instances_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text, 'unknown'::text])))
);

CREATE TABLE application_relations (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    application_id text NOT NULL,
    target_application_id text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT application_relations_application_check CHECK ((application_id <> target_application_id)),
    CONSTRAINT application_relations_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text, 'unknown'::text])))
);

CREATE TABLE applications (
    id text NOT NULL,
    project_id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    external_uid text DEFAULT ''::text NOT NULL,
    labels jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text,
    updated_by text,
    deleted_at timestamp with time zone,
    runtime_kind text DEFAULT 'virtual_machine'::text NOT NULL,
    critical boolean DEFAULT false NOT NULL,
    technical_owner_ids text[] DEFAULT '{}'::text[] NOT NULL,
    operations_owner_ids text[] DEFAULT '{}'::text[] NOT NULL,
    CONSTRAINT applications_id_check CHECK ((id ~ '^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$'::text)),
    CONSTRAINT applications_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 120))),
    CONSTRAINT applications_runtime_kind_check CHECK ((runtime_kind = ANY (ARRAY['virtual_machine'::text, 'containerized'::text, 'cloud_native'::text]))),
    CONSTRAINT applications_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text, 'unknown'::text])))
);

CREATE TABLE audit_events (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    actor_user_id text,
    action text NOT NULL,
    target_type text DEFAULT ''::text NOT NULL,
    target_id text DEFAULT ''::text NOT NULL,
    scope_id text,
    result text NOT NULL,
    request_id text DEFAULT ''::text NOT NULL,
    client_ip text DEFAULT ''::text NOT NULL,
    details jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT audit_events_action_check CHECK (((length(btrim(action)) >= 1) AND (length(btrim(action)) <= 120))),
    CONSTRAINT audit_events_client_ip_check CHECK ((length(client_ip) <= 255)),
    CONSTRAINT audit_events_details_check CHECK ((jsonb_typeof(details) = 'object'::text)),
    CONSTRAINT audit_events_request_id_check CHECK ((length(request_id) <= 128)),
    CONSTRAINT audit_events_result_check CHECK ((result = ANY (ARRAY['success'::text, 'failure'::text])))
);

CREATE TABLE audit_retention_runs (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    cutoff timestamp with time zone NOT NULL,
    export_reference text NOT NULL,
    requested_by text NOT NULL,
    deleted_count bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT audit_retention_runs_deleted_count_check CHECK ((deleted_count >= 0)),
    CONSTRAINT audit_retention_runs_export_reference_check CHECK (((length(btrim(export_reference)) >= 1) AND (length(btrim(export_reference)) <= 512))),
    CONSTRAINT audit_retention_runs_requested_by_check CHECK (((length(btrim(requested_by)) >= 1) AND (length(btrim(requested_by)) <= 255)))
);

CREATE TABLE authorization_revision (
    id boolean DEFAULT true NOT NULL,
    revision bigint DEFAULT 1 NOT NULL,
    CONSTRAINT authorization_revision_id_check CHECK (id)
);

CREATE TABLE builtin_skill_catalog (
    build_id text NOT NULL,
    skill_id text NOT NULL,
    version_id text NOT NULL,
    name text NOT NULL,
    description text NOT NULL,
    tags jsonb NOT NULL
);

CREATE UNLOGGED TABLE cache_entries (
    cache_key text NOT NULL,
    value jsonb NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE capability_uses (
    kind text NOT NULL,
    object_id text NOT NULL,
    version_id text NOT NULL,
    execution_id text NOT NULL,
    CONSTRAINT capability_uses_kind_check CHECK ((kind = ANY (ARRAY['skill'::text, 'expert'::text, 'expert_group'::text])))
);

CREATE TABLE diagnosis_messages (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    session_id text NOT NULL,
    role text NOT NULL,
    content text NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT diagnosis_messages_content_check CHECK ((length(content) <=
CASE
    WHEN (role = 'assistant'::text) THEN 131072
    ELSE 16000
END)),
    CONSTRAINT diagnosis_messages_role_check CHECK ((role = ANY (ARRAY['user'::text, 'assistant'::text, 'system'::text])))
);

CREATE TABLE diagnosis_sessions (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    scope_id text NOT NULL,
    actor_user_id text,
    status text NOT NULL,
    title text DEFAULT ''::text NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    error_message text DEFAULT ''::text NOT NULL,
    started_at timestamp with time zone DEFAULT now() NOT NULL,
    completed_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    provider_id text,
    model_name text,
    application_id text,
    application_ids text[] DEFAULT '{}'::text[] NOT NULL,
    application_context jsonb DEFAULT '{}'::jsonb NOT NULL,
    scope_shared boolean DEFAULT false NOT NULL,
    lease_owner text DEFAULT ''::text NOT NULL,
    lease_expires_at timestamp with time zone,
    collaboration smallint DEFAULT 2 NOT NULL,
    skill_snapshot jsonb DEFAULT '{}'::jsonb NOT NULL,
    CONSTRAINT diagnosis_sessions_application_context_object_check CHECK ((jsonb_typeof(application_context) = 'object'::text)),
    CONSTRAINT diagnosis_sessions_collaboration_check CHECK (((collaboration >= 1) AND (collaboration <= 5))),
    CONSTRAINT diagnosis_sessions_error_code_check CHECK ((length(error_code) <= 120)),
    CONSTRAINT diagnosis_sessions_error_message_check CHECK ((length(error_message) <= 1000)),
    CONSTRAINT diagnosis_sessions_skill_snapshot_object_check CHECK ((jsonb_typeof(skill_snapshot) = 'object'::text)),
    CONSTRAINT diagnosis_sessions_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'planning'::text, 'collecting'::text, 'analyzing'::text, 'succeeded'::text, 'failed'::text, 'cancelled'::text]))),
    CONSTRAINT diagnosis_sessions_title_check CHECK ((length(title) <= 200))
);

CREATE TABLE expert_group_members (
    group_version_id text NOT NULL,
    "position" integer NOT NULL,
    expert_id text NOT NULL,
    expert_version_id text NOT NULL,
    responsibility text DEFAULT ''::text NOT NULL,
    CONSTRAINT expert_group_members_position_check CHECK (("position" >= 0)),
    CONSTRAINT expert_group_members_responsibility_check CHECK ((length(responsibility) <= 1000))
);

CREATE TABLE expert_group_versions (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    group_id text NOT NULL,
    version integer NOT NULL,
    config jsonb NOT NULL,
    status text DEFAULT 'draft'::text NOT NULL,
    created_by text,
    updated_by text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    published_at timestamp with time zone,
    deleted_at timestamp with time zone,
    revision bigint DEFAULT 1 NOT NULL,
    CONSTRAINT expert_group_versions_config_check CHECK ((jsonb_typeof(config) = 'object'::text)),
    CONSTRAINT expert_group_versions_status_check CHECK ((status = ANY (ARRAY['draft'::text, 'published'::text, 'disabled'::text]))),
    CONSTRAINT expert_group_versions_version_check CHECK ((version > 0))
);

CREATE TABLE expert_groups (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    scope_id text NOT NULL,
    source text DEFAULT 'user'::text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    tags jsonb DEFAULT '[]'::jsonb NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text,
    updated_by text,
    deleted_at timestamp with time zone,
    CONSTRAINT expert_groups_config_check CHECK ((jsonb_typeof(config) = 'object'::text)),
    CONSTRAINT expert_groups_id_check CHECK (((length(btrim(id)) >= 1) AND (length(btrim(id)) <= 200))),
    CONSTRAINT expert_groups_id_no_whitespace CHECK ((id !~ '[[:space:]]'::text)),
    CONSTRAINT expert_groups_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 200))),
    CONSTRAINT expert_groups_name_no_whitespace CHECK ((name !~ '[[:space:]]'::text)),
    CONSTRAINT expert_groups_source_check CHECK ((source = ANY (ARRAY['user'::text, 'built-in'::text]))),
    CONSTRAINT expert_groups_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text, 'unknown'::text]))),
    CONSTRAINT expert_groups_tags_check CHECK ((jsonb_typeof(tags) = 'array'::text))
);

CREATE TABLE expert_versions (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    expert_id text NOT NULL,
    version integer NOT NULL,
    config jsonb NOT NULL,
    status text DEFAULT 'draft'::text NOT NULL,
    created_by text,
    updated_by text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    published_at timestamp with time zone,
    deleted_at timestamp with time zone,
    revision bigint DEFAULT 1 NOT NULL,
    CONSTRAINT expert_versions_status_check CHECK ((status = ANY (ARRAY['draft'::text, 'published'::text, 'disabled'::text]))),
    CONSTRAINT expert_versions_version_check CHECK ((version > 0))
);

CREATE TABLE experts (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    scope_id text NOT NULL,
    source text DEFAULT 'user'::text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    tags jsonb DEFAULT '[]'::jsonb NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text,
    updated_by text,
    deleted_at timestamp with time zone,
    CONSTRAINT experts_config_check CHECK ((jsonb_typeof(config) = 'object'::text)),
    CONSTRAINT experts_id_check CHECK (((length(btrim(id)) >= 1) AND (length(btrim(id)) <= 200))),
    CONSTRAINT experts_id_no_whitespace CHECK ((id !~ '[[:space:]]'::text)),
    CONSTRAINT experts_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 200))),
    CONSTRAINT experts_name_no_whitespace CHECK ((name !~ '[[:space:]]'::text)),
    CONSTRAINT experts_source_check CHECK ((source = ANY (ARRAY['user'::text, 'built-in'::text]))),
    CONSTRAINT experts_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text, 'unknown'::text]))),
    CONSTRAINT experts_tags_check CHECK ((jsonb_typeof(tags) = 'array'::text))
);

CREATE TABLE inspection_tasks (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    scope_id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    cron text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    target_labels jsonb DEFAULT '{}'::jsonb NOT NULL,
    labels jsonb DEFAULT '{}'::jsonb NOT NULL,
    timeout_seconds integer DEFAULT 120 NOT NULL,
    retries integer DEFAULT 1 NOT NULL,
    max_tool_calls integer DEFAULT 12 NOT NULL,
    max_tokens bigint DEFAULT 1000000 NOT NULL,
    created_by text,
    updated_by text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    expert_id text,
    expert_group_id text,
    expert_version_id text,
    expert_group_version_id text,
    skill_id text,
    skill_version_id text,
    next_run_at timestamp with time zone,
    CONSTRAINT inspection_tasks_cron_check CHECK ((((status = 'draft'::text) OR (length(btrim(cron)) >= 1)) AND (length(btrim(cron)) <= 200))),
    CONSTRAINT inspection_tasks_expert_choice_check CHECK ((NOT ((expert_id IS NOT NULL) AND (expert_group_id IS NOT NULL)))),
    CONSTRAINT inspection_tasks_expert_version_check CHECK ((((expert_version_id IS NULL) OR (expert_id IS NOT NULL)) AND ((expert_group_version_id IS NULL) OR (expert_group_id IS NOT NULL)))),
    CONSTRAINT inspection_tasks_labels_check CHECK ((jsonb_typeof(labels) = 'object'::text)),
    CONSTRAINT inspection_tasks_max_tokens_check CHECK (((max_tokens >= 1000) AND (max_tokens <= 1000000))),
    CONSTRAINT inspection_tasks_max_tool_calls_check CHECK (((max_tool_calls >= 1) AND (max_tool_calls <= 100))),
    CONSTRAINT inspection_tasks_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 200))),
    CONSTRAINT inspection_tasks_retries_check CHECK (((retries >= 0) AND (retries <= 10))),
    CONSTRAINT inspection_tasks_skill_version_check CHECK (((skill_version_id IS NULL) OR (skill_id IS NOT NULL))),
    CONSTRAINT inspection_tasks_status_check CHECK ((status = ANY (ARRAY['draft'::text, 'active'::text, 'disabled'::text]))),
    CONSTRAINT inspection_tasks_target_labels_check CHECK ((jsonb_typeof(target_labels) = 'object'::text)),
    CONSTRAINT inspection_tasks_timeout_seconds_check CHECK (((timeout_seconds >= 1) AND (timeout_seconds <= 3600)))
);

CREATE TABLE resources (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    scope_id text NOT NULL,
    kind text NOT NULL,
    schema_version integer DEFAULT 1 NOT NULL,
    name text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    external_uid text DEFAULT ''::text NOT NULL,
    source_resource_id text DEFAULT ''::text NOT NULL,
    labels jsonb DEFAULT '{}'::jsonb NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    form text DEFAULT ''::text NOT NULL,
    agent_ref text,
    credential_ciphertext bytea,
    credential_key_version text DEFAULT ''::text NOT NULL,
    credential_purpose text DEFAULT ''::text NOT NULL,
    updated_by text,
    created_by text,
    updated_by_name text DEFAULT '系统'::text NOT NULL,
    knowledge_source_hash text DEFAULT ''::text NOT NULL,
    knowledge_embedding_provider_id text DEFAULT ''::text NOT NULL,
    knowledge_embedding_model text DEFAULT ''::text NOT NULL,
    knowledge_document_count integer DEFAULT 0 NOT NULL,
    CONSTRAINT resources_config_check CHECK ((jsonb_typeof(config) = 'object'::text)),
    CONSTRAINT resources_credential_purpose_check CHECK ((length(credential_purpose) <= 500)),
    CONSTRAINT resources_external_uid_check CHECK ((length(external_uid) <= 512)),
    CONSTRAINT resources_kind_check CHECK (((length(btrim(kind)) >= 1) AND (length(btrim(kind)) <= 120))),
    CONSTRAINT resources_knowledge_document_count_check CHECK ((knowledge_document_count >= 0)),
    CONSTRAINT resources_labels_check CHECK ((jsonb_typeof(labels) = 'object'::text)),
    CONSTRAINT resources_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 200))),
    CONSTRAINT resources_schema_version_check CHECK ((schema_version > 0)),
    CONSTRAINT resources_source_resource_id_check CHECK ((length(source_resource_id) <= 512)),
    CONSTRAINT resources_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text]))),
    CONSTRAINT resources_form_check CHECK ((length(btrim(form)) <= 120))
);

CREATE TABLE skill_scope_defaults (
    scope_id text NOT NULL,
    skill_id text NOT NULL,
    skill_version_id text NOT NULL,
    created_by text,
    updated_by text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE VIEW capability_reference_sources AS
 SELECT b.kind AS target_kind,
    b.object_id,
    b.version_id,
    'expert'::text AS kind,
    v.id,
    ((e.name || ' v'::text) || v.version) AS name,
    e.scope_id AS source_scope,
    NULL::text AS private_owner
   FROM ((expert_versions v
     JOIN experts e ON ((e.id = v.expert_id)))
     CROSS JOIN LATERAL capability_bindings(v.config) b(kind, object_id, version_id))
  WHERE ((e.deleted_at IS NULL) AND (v.deleted_at IS NULL))
UNION ALL
 SELECT 'expert'::text AS target_kind,
    m.expert_id AS object_id,
    m.expert_version_id AS version_id,
    'expert_group'::text AS kind,
    v.id,
    ((g.name || ' v'::text) || v.version) AS name,
    g.scope_id AS source_scope,
    NULL::text AS private_owner
   FROM ((expert_group_members m
     JOIN expert_group_versions v ON ((v.id = m.group_version_id)))
     JOIN expert_groups g ON ((g.id = v.group_id)))
  WHERE ((g.deleted_at IS NULL) AND (v.deleted_at IS NULL))
UNION ALL
 SELECT b.kind AS target_kind,
    b.object_id,
    b.version_id,
    'inspection_task'::text AS kind,
    t.id,
    t.name,
    t.scope_id AS source_scope,
    NULL::text AS private_owner
   FROM (inspection_tasks t
     CROSS JOIN LATERAL capability_bindings(to_jsonb(t.*)) b(kind, object_id, version_id))
  WHERE (t.deleted_at IS NULL)
UNION ALL
 SELECT b.kind AS target_kind,
    b.object_id,
    b.version_id,
    'diagnosis_session'::text AS kind,
    s.id,
    s.title AS name,
    s.scope_id AS source_scope,
        CASE
            WHEN s.scope_shared THEN NULL::text
            ELSE COALESCE(s.actor_user_id, ''::text)
        END AS private_owner
   FROM ((diagnosis_messages m
     JOIN diagnosis_sessions s ON ((s.id = m.session_id)))
     CROSS JOIN LATERAL capability_bindings(m.metadata) b(kind, object_id, version_id))
UNION ALL
 SELECT 'skill'::text AS target_kind,
    d.skill_id AS object_id,
    d.skill_version_id AS version_id,
    'scope_default'::text AS kind,
    d.scope_id AS id,
    '范围默认技能'::text AS name,
    d.scope_id AS source_scope,
    NULL::text AS private_owner
   FROM skill_scope_defaults d
UNION ALL
 SELECT b.kind AS target_kind,
    b.object_id,
    b.version_id,
    'workflow'::text AS kind,
    r.id,
    r.name,
    r.scope_id AS source_scope,
    NULL::text AS private_owner
   FROM (resources r
     CROSS JOIN LATERAL capability_bindings(r.config) b(kind, object_id, version_id))
  WHERE ((r.kind = 'Workflow'::text) AND (r.deleted_at IS NULL))
UNION ALL
 SELECT u.kind AS target_kind,
    u.object_id,
    u.version_id,
    'execution'::text AS kind,
    u.execution_id AS id,
    '历史执行'::text AS name,
    NULL::text AS source_scope,
    NULL::text AS private_owner
   FROM capability_uses u;

CREATE TABLE diagnosis_causal_chains (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    session_id text NOT NULL,
    run_id text NOT NULL,
    version integer NOT NULL,
    status text NOT NULL,
    summary text DEFAULT ''::text NOT NULL,
    nodes jsonb DEFAULT '[]'::jsonb NOT NULL,
    links jsonb DEFAULT '[]'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT diagnosis_causal_chains_links_check CHECK ((jsonb_typeof(links) = 'array'::text)),
    CONSTRAINT diagnosis_causal_chains_nodes_check CHECK ((jsonb_typeof(nodes) = 'array'::text)),
    CONSTRAINT diagnosis_causal_chains_status_check CHECK ((status = ANY (ARRAY['active'::text, 'superseded'::text, 'partial'::text]))),
    CONSTRAINT diagnosis_causal_chains_summary_check CHECK ((length(summary) <= 2000)),
    CONSTRAINT diagnosis_causal_chains_version_check CHECK ((version > 0))
);

CREATE TABLE diagnosis_events (
    id bigint NOT NULL,
    session_id text NOT NULL,
    event_type text NOT NULL,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    run_id text,
    CONSTRAINT diagnosis_events_event_type_check CHECK (((length(event_type) >= 1) AND (length(event_type) <= 120))),
    CONSTRAINT diagnosis_events_payload_check CHECK ((jsonb_typeof(payload) = 'object'::text))
);

ALTER TABLE diagnosis_events ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME diagnosis_events_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE diagnosis_evidence (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    session_id text NOT NULL,
    target_resource_id text,
    source_resource_id text,
    capability text DEFAULT ''::text NOT NULL,
    collected_at timestamp with time zone NOT NULL,
    window_start timestamp with time zone,
    window_end timestamp with time zone,
    content_hash text NOT NULL,
    summary jsonb DEFAULT '{}'::jsonb NOT NULL,
    content jsonb DEFAULT '{}'::jsonb NOT NULL,
    partial boolean DEFAULT false NOT NULL,
    untrusted boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    run_id text,
    attempt integer DEFAULT 0 NOT NULL,
    CONSTRAINT diagnosis_evidence_capability_check CHECK ((length(capability) <= 120)),
    CONSTRAINT diagnosis_evidence_check CHECK ((((window_start IS NULL) AND (window_end IS NULL)) OR ((window_start IS NOT NULL) AND (window_end IS NOT NULL) AND (window_start <= window_end)))),
    CONSTRAINT diagnosis_evidence_content_check CHECK ((jsonb_typeof(content) = ANY (ARRAY['object'::text, 'array'::text]))),
    CONSTRAINT diagnosis_evidence_content_hash_check CHECK ((length(content_hash) = 64)),
    CONSTRAINT diagnosis_evidence_summary_check CHECK ((jsonb_typeof(summary) = 'object'::text))
);

CREATE TABLE diagnosis_reports (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    session_id text NOT NULL,
    status text NOT NULL,
    conclusion text DEFAULT ''::text NOT NULL,
    recommendations jsonb DEFAULT '[]'::jsonb NOT NULL,
    evidence_ids text[] DEFAULT '{}'::text[] NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    run_id text,
    CONSTRAINT diagnosis_reports_conclusion_check CHECK ((length(conclusion) <= 131072)),
    CONSTRAINT diagnosis_reports_recommendations_check CHECK ((jsonb_typeof(recommendations) = 'array'::text)),
    CONSTRAINT diagnosis_reports_status_check CHECK ((status = ANY (ARRAY['succeeded'::text, 'warning'::text, 'failed'::text])))
);

CREATE TABLE diagnosis_runs (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    session_id text NOT NULL,
    sequence integer NOT NULL,
    question_message_id text,
    status text DEFAULT 'running'::text NOT NULL,
    started_at timestamp with time zone,
    completed_at timestamp with time zone,
    collaboration smallint DEFAULT 2 NOT NULL,
    target_states jsonb DEFAULT '[]'::jsonb NOT NULL,
    target_ids text[] DEFAULT '{}'::text[] NOT NULL,
    attempt integer DEFAULT 0 NOT NULL,
    answer_message_id text,
    causal_chain_status text DEFAULT 'not_started'::text NOT NULL,
    causal_chain_attempt integer DEFAULT 0 NOT NULL,
    causal_chain_lease_owner text DEFAULT ''::text NOT NULL,
    causal_chain_lease_until timestamp with time zone,
    execution_config jsonb,
    superseded boolean DEFAULT false NOT NULL,
    CONSTRAINT diagnosis_runs_causal_chain_attempt_check CHECK (((causal_chain_attempt >= 0) AND (causal_chain_attempt <= 3))),
    CONSTRAINT diagnosis_runs_causal_chain_status_check CHECK ((causal_chain_status = ANY (ARRAY['not_started'::text, 'queued'::text, 'running'::text, 'succeeded'::text, 'failed'::text]))),
    CONSTRAINT diagnosis_runs_collaboration_check CHECK (((collaboration >= 1) AND (collaboration <= 5))),
    CONSTRAINT diagnosis_runs_sequence_check CHECK ((sequence > 0)),
    CONSTRAINT diagnosis_runs_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'running'::text, 'succeeded'::text, 'failed'::text, 'cancelled'::text])))
);

CREATE TABLE diagnosis_targets (
    session_id text NOT NULL,
    resource_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE engine_capability_terms (
    term text NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT engine_capability_terms_term_check CHECK (((length(btrim(term)) >= 1) AND (length(btrim(term)) <= 80)))
);

CREATE TABLE engine_execution_events (
    execution_id text NOT NULL,
    scope_id text DEFAULT ''::text NOT NULL,
    actor_id text DEFAULT ''::text NOT NULL,
    sequence bigint NOT NULL,
    type text NOT NULL,
    status text,
    occurred_at timestamp with time zone DEFAULT now() NOT NULL,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    CONSTRAINT engine_execution_events_sequence_check CHECK ((sequence > 0))
);

CREATE TABLE engine_execution_evidence (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    execution_id text NOT NULL,
    scope_id text NOT NULL,
    evidence_type text NOT NULL,
    source text NOT NULL,
    resource_id text,
    observation_id text,
    call_id text DEFAULT ''::text NOT NULL,
    call_sequence integer DEFAULT 0 NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    knowledge_base_id text,
    document_id text,
    chunk_id text,
    source_uri text,
    position_start integer,
    position_end integer,
    score double precision,
    status text NOT NULL,
    collected_at timestamp with time zone NOT NULL,
    summary text NOT NULL,
    content jsonb NOT NULL,
    untrusted boolean DEFAULT true NOT NULL,
    partial boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    document_title text DEFAULT ''::text NOT NULL,
    CONSTRAINT engine_execution_evidence_status_check CHECK ((status = ANY (ARRAY['succeeded'::text, 'failed'::text, 'cancelled'::text])))
);

CREATE TABLE engine_execution_models (
    execution_id text NOT NULL,
    provider_id text NOT NULL,
    provider_name text NOT NULL,
    provider_revision timestamp with time zone,
    model_name text NOT NULL
);

CREATE TABLE engine_execution_tool_calls (
    execution_id text NOT NULL,
    scope_id text DEFAULT ''::text NOT NULL,
    actor_id text DEFAULT ''::text NOT NULL,
    sequence integer NOT NULL,
    resource_id text,
    tool_name text NOT NULL,
    arguments jsonb DEFAULT '{}'::jsonb NOT NULL,
    output jsonb,
    status text NOT NULL,
    error_message text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    provider_id text,
    model_name text,
    error_code text,
    started_at timestamp with time zone,
    completed_at timestamp with time zone,
    duration_ms bigint DEFAULT 0 NOT NULL,
    CONSTRAINT engine_execution_tool_calls_duration_ms_check CHECK ((duration_ms >= 0)),
    CONSTRAINT engine_execution_tool_calls_sequence_check CHECK ((sequence > 0))
);

CREATE TABLE engine_executions (
    execution_id text NOT NULL,
    scope_id text NOT NULL,
    actor_id text NOT NULL,
    purpose text NOT NULL,
    status text DEFAULT 'running'::text NOT NULL,
    cancel_requested boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    engine_id text,
    engine_name text,
    engine_revision timestamp with time zone,
    build_version text,
    build_commit text,
    CONSTRAINT engine_executions_status_check CHECK ((status = ANY (ARRAY['running'::text, 'succeeded'::text, 'failed'::text, 'cancelled'::text])))
);

CREATE TABLE engine_scope_bindings (
    scope_id text NOT NULL,
    engine_id text NOT NULL,
    tag text NOT NULL,
    created_by text,
    updated_by text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT engine_scope_bindings_tag_check CHECK ((tag = ANY (ARRAY['general'::text, 'diagnosis'::text, 'inspection'::text, 'workflow'::text])))
);

CREATE TABLE engines (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    scope_id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    icon text DEFAULT 'Cpu'::text NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text,
    updated_by text,
    deleted_at timestamp with time zone,
    CONSTRAINT engines_config_check CHECK ((jsonb_typeof(config) = 'object'::text)),
    CONSTRAINT engines_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 200))),
    CONSTRAINT engines_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text, 'unknown'::text])))
);

CREATE TABLE group_members (
    group_id text NOT NULL,
    user_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text
);

CREATE TABLE groups (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    scope_id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text,
    updated_by text,
    deleted_at timestamp with time zone,
    CONSTRAINT groups_description_check CHECK ((length(description) <= 500)),
    CONSTRAINT groups_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 120))),
    CONSTRAINT groups_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text])))
);

CREATE TABLE inspection_batch_reports (
    run_id text NOT NULL,
    execution_id text NOT NULL,
    result jsonb NOT NULL,
    CONSTRAINT inspection_batch_reports_result_check CHECK ((jsonb_typeof(result) = 'object'::text))
);

CREATE TABLE inspection_events (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    run_id text NOT NULL,
    task_id text,
    scope_id text NOT NULL,
    level text NOT NULL,
    title text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT inspection_events_level_check CHECK ((level = ANY (ARRAY['critical'::text, 'warning'::text, 'notice'::text, 'info'::text]))),
    CONSTRAINT inspection_events_title_check CHECK (((length(btrim(title)) >= 1) AND (length(title) <= 500)))
);

CREATE TABLE inspection_jobs (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    run_id text NOT NULL,
    idempotency_key text NOT NULL,
    status text DEFAULT 'queued'::text NOT NULL,
    attempt integer DEFAULT 0 NOT NULL,
    max_attempts integer DEFAULT 2 NOT NULL,
    lease_owner text DEFAULT ''::text NOT NULL,
    lease_expires_at timestamp with time zone,
    heartbeat_at timestamp with time zone,
    available_at timestamp with time zone DEFAULT now() NOT NULL,
    completed_at timestamp with time zone,
    error_code text DEFAULT ''::text NOT NULL,
    error_message text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT inspection_jobs_attempt_check CHECK ((attempt >= 0)),
    CONSTRAINT inspection_jobs_idempotency_key_check CHECK (((length(btrim(idempotency_key)) >= 1) AND (length(btrim(idempotency_key)) <= 200))),
    CONSTRAINT inspection_jobs_max_attempts_check CHECK (((max_attempts >= 1) AND (max_attempts <= 11))),
    CONSTRAINT inspection_jobs_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'leased'::text, 'succeeded'::text, 'failed'::text])))
);

CREATE TABLE inspection_notification_rule_channels (
    rule_id text NOT NULL,
    channel_id text NOT NULL,
    subject_template text NOT NULL,
    body_template text NOT NULL,
    body_format text DEFAULT 'markdown'::text NOT NULL,
    CONSTRAINT inspection_notification_rule_channels_format_check CHECK ((body_format = ANY (ARRAY['plain'::text, 'markdown'::text, 'html'::text])))
);

CREATE TABLE inspection_notification_rules (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    scope_id text NOT NULL,
    name text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    conditions jsonb DEFAULT '[]'::jsonb NOT NULL,
    condition_match text DEFAULT 'all'::text NOT NULL,
    active_start text DEFAULT ''::text NOT NULL,
    active_end text DEFAULT ''::text NOT NULL,
    active_days jsonb DEFAULT '["workday", "non_workday", "holiday", "specific_date"]'::jsonb NOT NULL,
    active_dates jsonb DEFAULT '[]'::jsonb NOT NULL,
    priority integer DEFAULT 0 NOT NULL,
    subject_template text NOT NULL,
    body_template text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text,
    updated_by text,
    deleted_at timestamp with time zone,
    CONSTRAINT inspection_notification_rules_active_dates_check CHECK ((jsonb_typeof(active_dates) = 'array'::text)),
    CONSTRAINT inspection_notification_rules_active_days_check CHECK ((jsonb_typeof(active_days) = 'array'::text)),
    CONSTRAINT inspection_notification_rules_active_window_check CHECK ((((active_start = ''::text) AND (active_end = ''::text)) OR ((active_start ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'::text) AND (active_end ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'::text)))),
    CONSTRAINT inspection_notification_rules_body_check CHECK (((length(btrim(body_template)) >= 1) AND (length(body_template) <= 20000))),
    CONSTRAINT inspection_notification_rules_condition_match_check CHECK ((condition_match = ANY (ARRAY['all'::text, 'any'::text]))),
    CONSTRAINT inspection_notification_rules_conditions_check CHECK ((jsonb_typeof(conditions) = 'array'::text)),
    CONSTRAINT inspection_notification_rules_name_check CHECK (((length(btrim(name)) >= 1) AND (length(name) <= 120))),
    CONSTRAINT inspection_notification_rules_priority_check CHECK (((priority >= '-1000'::integer) AND (priority <= 1000))),
    CONSTRAINT inspection_notification_rules_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text]))),
    CONSTRAINT inspection_notification_rules_subject_check CHECK (((length(btrim(subject_template)) >= 1) AND (length(subject_template) <= 500)))
);

CREATE TABLE inspection_run_notifications (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    run_id text NOT NULL,
    scope_id text NOT NULL,
    rule_id text,
    channel_id text NOT NULL,
    subject text DEFAULT ''::text NOT NULL,
    message text DEFAULT ''::text NOT NULL,
    body_format text DEFAULT 'plain'::text NOT NULL,
    status text DEFAULT 'queued'::text NOT NULL,
    attempt integer DEFAULT 0 NOT NULL,
    max_attempts integer DEFAULT 3 NOT NULL,
    lease_owner text DEFAULT ''::text NOT NULL,
    lease_expires_at timestamp with time zone,
    available_at timestamp with time zone DEFAULT now() NOT NULL,
    error_message text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    completed_at timestamp with time zone,
    CONSTRAINT inspection_run_notifications_attempt_check CHECK ((attempt >= 0)),
    CONSTRAINT inspection_run_notifications_body_format_check CHECK ((body_format = ANY (ARRAY['plain'::text, 'markdown'::text, 'html'::text]))),
    CONSTRAINT inspection_run_notifications_max_attempts_check CHECK (((max_attempts >= 1) AND (max_attempts <= 10))),
    CONSTRAINT inspection_run_notifications_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'leased'::text, 'succeeded'::text, 'failed'::text])))
);

CREATE TABLE inspection_run_targets (
    run_id text NOT NULL,
    resource_id text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    tool_calls integer DEFAULT 0 NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    execution_id text DEFAULT ''::text NOT NULL,
    evidence_ids text[] DEFAULT '{}'::text[] NOT NULL,
    CONSTRAINT inspection_run_targets_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'running'::text, 'succeeded'::text, 'failed'::text, 'not_checked'::text, 'cancelled'::text, 'forbidden'::text]))),
    CONSTRAINT inspection_run_targets_tool_calls_check CHECK ((tool_calls >= 0))
);

CREATE TABLE inspection_runs (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    task_id text,
    scope_id text NOT NULL,
    window_start timestamp with time zone NOT NULL,
    window_end timestamp with time zone NOT NULL,
    trigger text NOT NULL,
    status text DEFAULT 'queued'::text NOT NULL,
    task_snapshot jsonb NOT NULL,
    report_markdown text DEFAULT ''::text NOT NULL,
    result_level text DEFAULT 'normal'::text NOT NULL,
    notification_requested boolean DEFAULT false NOT NULL,
    notification_reason text DEFAULT ''::text NOT NULL,
    tool_call_count integer DEFAULT 0 NOT NULL,
    total_tokens bigint DEFAULT 0 NOT NULL,
    partial boolean DEFAULT false NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    error_message text DEFAULT ''::text NOT NULL,
    started_at timestamp with time zone,
    completed_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    execution_ids text[] DEFAULT '{}'::text[] NOT NULL,
    evidence_ids text[] DEFAULT '{}'::text[] NOT NULL,
    notification_level text DEFAULT ''::text NOT NULL,
    notification_content text DEFAULT ''::text NOT NULL,
    CONSTRAINT inspection_runs_notification_level_check CHECK ((notification_level = ANY (ARRAY[''::text, 'normal'::text, 'notice'::text, 'warning'::text, 'critical'::text]))),
    CONSTRAINT inspection_runs_result_level_check CHECK ((result_level = ANY (ARRAY['normal'::text, 'notice'::text, 'warning'::text, 'critical'::text]))),
    CONSTRAINT inspection_runs_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'running'::text, 'succeeded'::text, 'failed'::text, 'cancelled'::text]))),
    CONSTRAINT inspection_runs_task_snapshot_check CHECK ((jsonb_typeof(task_snapshot) = 'object'::text)),
    CONSTRAINT inspection_runs_trigger_check CHECK ((trigger = ANY (ARRAY['schedule'::text, 'manual'::text, 'debug'::text, 'retry'::text])))
);

CREATE TABLE inspection_task_targets (
    task_id text NOT NULL,
    resource_id text,
    application_id text,
    scope_id text,
    CONSTRAINT inspection_task_targets_exactly_one_target CHECK ((num_nonnulls(resource_id, application_id, scope_id) = 1))
);

CREATE TABLE knowledge_chunks (
    generation_id uuid NOT NULL,
    knowledge_base_id text NOT NULL,
    chunk_id text NOT NULL,
    document_id text NOT NULL,
    ordinal integer NOT NULL,
    title text DEFAULT ''::text NOT NULL,
    content text NOT NULL,
    source_uri text DEFAULT ''::text NOT NULL,
    position_start integer NOT NULL,
    position_end integer NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    terms text[] NOT NULL,
    embedding public.vector(1536) NOT NULL,
    updated_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT knowledge_chunks_check CHECK ((position_end >= position_start)),
    CONSTRAINT knowledge_chunks_ordinal_check CHECK ((ordinal >= 0)),
    CONSTRAINT knowledge_chunks_position_start_check CHECK ((position_start >= 0))
);

CREATE TABLE knowledge_index_jobs (
    knowledge_base_id text NOT NULL,
    source_hash text NOT NULL,
    generation_id uuid,
    next_chunk integer DEFAULT 0 NOT NULL,
    status text DEFAULT 'queued'::text NOT NULL,
    attempt integer DEFAULT 0 NOT NULL,
    max_attempts integer DEFAULT 5 NOT NULL,
    lease_owner text DEFAULT ''::text NOT NULL,
    lease_expires_at timestamp with time zone,
    available_at timestamp with time zone DEFAULT now() NOT NULL,
    error_message text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT knowledge_index_jobs_attempt_check CHECK ((attempt >= 0)),
    CONSTRAINT knowledge_index_jobs_max_attempts_check CHECK (((max_attempts >= 1) AND (max_attempts <= 10))),
    CONSTRAINT knowledge_index_jobs_next_chunk_check CHECK ((next_chunk >= 0)),
    CONSTRAINT knowledge_index_jobs_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'leased'::text, 'succeeded'::text, 'failed'::text])))
);

CREATE TABLE knowledge_indexes (
    knowledge_base_id text NOT NULL,
    source_hash text NOT NULL,
    provider_id text NOT NULL,
    model_name text NOT NULL,
    generation_id uuid,
    status text NOT NULL,
    document_count integer DEFAULT 0 NOT NULL,
    chunk_count integer DEFAULT 0 NOT NULL,
    error_message text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT knowledge_indexes_chunk_count_check CHECK ((chunk_count >= 0)),
    CONSTRAINT knowledge_indexes_document_count_check CHECK ((document_count >= 0)),
    CONSTRAINT knowledge_indexes_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'indexing'::text, 'ready'::text, 'failed'::text])))
);

CREATE TABLE mcp_server_snapshots (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    server_resource_id text NOT NULL,
    scope_id text NOT NULL,
    protocol_version text DEFAULT ''::text NOT NULL,
    server_name text DEFAULT ''::text NOT NULL,
    server_version text DEFAULT ''::text NOT NULL,
    tools jsonb DEFAULT '[]'::jsonb NOT NULL,
    content_hash text NOT NULL,
    status text NOT NULL,
    error_message text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT mcp_server_snapshots_content_hash_check CHECK ((length(content_hash) = 64)),
    CONSTRAINT mcp_server_snapshots_status_check CHECK ((status = ANY (ARRAY['succeeded'::text, 'failed'::text]))),
    CONSTRAINT mcp_server_snapshots_tools_check CHECK ((jsonb_typeof(tools) = 'array'::text))
);

CREATE TABLE notification_channel_test_limits (
    channel_id text NOT NULL,
    scope_id text NOT NULL,
    window_started_at timestamp with time zone NOT NULL,
    attempts integer NOT NULL,
    CONSTRAINT notification_channel_test_limits_attempts_check CHECK ((attempts > 0))
);

CREATE TABLE notification_channel_versions (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    scope_id text NOT NULL,
    channel_id text NOT NULL,
    version integer NOT NULL,
    provider_config_ciphertext bytea DEFAULT '\x'::bytea NOT NULL,
    provider_config_hash text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    key_version text DEFAULT ''::text NOT NULL,
    CONSTRAINT notification_channel_versions_provider_config_hash_check CHECK ((provider_config_hash ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT notification_channel_versions_version_check CHECK ((version > 0))
);

CREATE TABLE notification_channels (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    scope_id text NOT NULL,
    name text NOT NULL,
    kind text NOT NULL,
    webhook_url text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    rate_limit_per_minute integer DEFAULT 30 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text,
    updated_by text,
    deleted_at timestamp with time zone,
    config_version integer DEFAULT 1 NOT NULL,
    share_with_children boolean DEFAULT false NOT NULL,
    CONSTRAINT notification_channels_config_version_check CHECK ((config_version > 0)),
    CONSTRAINT notification_channels_kind_check CHECK (((length(btrim(kind)) >= 1) AND (length(btrim(kind)) <= 80))),
    CONSTRAINT notification_channels_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 120))),
    CONSTRAINT notification_channels_rate_limit_per_minute_check CHECK (((rate_limit_per_minute >= 1) AND (rate_limit_per_minute <= 600))),
    CONSTRAINT notification_channels_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text]))),
    CONSTRAINT notification_channels_webhook_url_check CHECK (((length(btrim(webhook_url)) >= 1) AND (length(btrim(webhook_url)) <= 2000)))
);

CREATE TABLE platforms (
    id text NOT NULL,
    scope_id text NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text,
    updated_by text,
    deleted_at timestamp with time zone,
    icon text DEFAULT 'platform'::text NOT NULL,
    CONSTRAINT platforms_icon_length CHECK (((length(icon) >= 1) AND (length(icon) <= 262144))),
    CONSTRAINT platforms_id_check CHECK ((id ~ '^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$'::text)),
    CONSTRAINT platforms_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 120)))
);

CREATE TABLE project_topology_annotations (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    project_id text NOT NULL,
    name text NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT project_topology_annotations_metadata_check CHECK ((jsonb_typeof(metadata) = 'object'::text)),
    CONSTRAINT project_topology_annotations_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 200)))
);

CREATE TABLE project_topology_edges (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    project_id text NOT NULL,
    source_node_id text NOT NULL,
    target_node_id text NOT NULL,
    relation text NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT project_topology_edges_distinct_nodes CHECK ((source_node_id <> target_node_id)),
    CONSTRAINT project_topology_edges_metadata_check CHECK ((jsonb_typeof(metadata) = 'object'::text)),
    CONSTRAINT project_topology_edges_relation_check CHECK (((length(btrim(relation)) >= 1) AND (length(btrim(relation)) <= 80)))
);

CREATE TABLE project_topology_positions (
    project_id text NOT NULL,
    node_id text NOT NULL,
    position_x integer NOT NULL,
    position_y integer NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT project_topology_positions_position_x_check CHECK (((position_x >= 0) AND (position_x <= 10000))),
    CONSTRAINT project_topology_positions_position_y_check CHECK (((position_y >= 0) AND (position_y <= 10000)))
);

CREATE TABLE project_topology_resources (
    project_id text NOT NULL,
    resource_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE projects (
    id text NOT NULL,
    scope_id text NOT NULL,
    platform_id text NOT NULL,
    team_id text NOT NULL,
    name text NOT NULL,
    labels jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text,
    updated_by text,
    deleted_at timestamp with time zone,
    icon text DEFAULT 'project'::text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    importance_level text NOT NULL,
    technical_owner_ids text[] DEFAULT '{}'::text[] NOT NULL,
    operations_owner_ids text[] DEFAULT '{}'::text[] NOT NULL,
    CONSTRAINT projects_icon_length CHECK (((length(icon) >= 1) AND (length(icon) <= 262144))),
    CONSTRAINT projects_id_check CHECK ((id ~ '^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$'::text)),
    CONSTRAINT projects_importance_level_check CHECK ((importance_level = ANY (ARRAY['ITP1'::text, 'ITP2'::text, 'ITP3'::text, 'ITP4'::text]))),
    CONSTRAINT projects_labels_check CHECK ((jsonb_typeof(labels) = 'object'::text)),
    CONSTRAINT projects_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 120)))
);

CREATE TABLE provider_execution_leases (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    provider_id text NOT NULL,
    expires_at timestamp with time zone NOT NULL
);

CREATE TABLE provider_request_events (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    provider_id text NOT NULL,
    requested_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE provider_scope_bindings (
    scope_id text NOT NULL,
    provider_id text NOT NULL,
    tag text NOT NULL,
    created_by text,
    updated_by text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT provider_scope_bindings_tag_check CHECK ((tag = ANY (ARRAY['general'::text, 'diagnosis'::text, 'inspection'::text, 'workflow'::text])))
);

CREATE TABLE providers (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    scope_id text NOT NULL,
    name text NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    credential_ciphertext bytea,
    credential_key_version text DEFAULT ''::text NOT NULL,
    credential_purpose text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text,
    updated_by text,
    deleted_at timestamp with time zone,
    last_connection_test_status text DEFAULT ''::text NOT NULL,
    last_connection_test_message text DEFAULT ''::text NOT NULL,
    last_connection_test_latency_ms bigint DEFAULT 0 NOT NULL,
    last_connection_test_at timestamp with time zone,
    CONSTRAINT providers_config_check CHECK ((jsonb_typeof(config) = 'object'::text)),
    CONSTRAINT providers_last_connection_test_latency_ms_check CHECK ((last_connection_test_latency_ms >= 0)),
    CONSTRAINT providers_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 200))),
    CONSTRAINT providers_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text, 'unknown'::text])))
);

CREATE TABLE repository_bundle_drafts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id text NOT NULL CHECK (owner_id <> ''),
    resource_id text,
    bundle bytea NOT NULL,
    claimed boolean NOT NULL DEFAULT false,
    expires_at timestamptz NOT NULL DEFAULT now() + interval '1 hour'
);

CREATE INDEX repository_bundle_drafts_expiry_idx ON repository_bundle_drafts (expires_at);

CREATE TABLE repository_bundles (
    resource_id text NOT NULL,
    bundle bytea NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE resource_connection_checks (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    resource_id text NOT NULL,
    status text NOT NULL,
    error_category text DEFAULT ''::text NOT NULL,
    message text DEFAULT ''::text NOT NULL,
    latency_ms bigint DEFAULT 0 NOT NULL,
    capabilities text[] DEFAULT '{}'::text[] NOT NULL,
    checked_by text,
    checked_at timestamp with time zone DEFAULT now() NOT NULL,
    endpoint text DEFAULT ''::text NOT NULL,
    CONSTRAINT resource_connection_checks_error_category_check CHECK ((error_category = ANY (ARRAY[''::text, 'configuration'::text, 'authentication'::text, 'timeout'::text, 'rate_limited'::text, 'response_too_large'::text, 'upstream'::text, 'unsupported'::text, 'internal'::text]))),
    CONSTRAINT resource_connection_checks_latency_ms_check CHECK ((latency_ms >= 0)),
    CONSTRAINT resource_connection_checks_message_check CHECK ((length(message) <= 500)),
    CONSTRAINT resource_connection_checks_status_check CHECK ((status = ANY (ARRAY['succeeded'::text, 'failed'::text])))
);

CREATE TABLE resource_relations (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    source_resource_id text NOT NULL,
    target_resource_id text NOT NULL,
    relation_type text NOT NULL,
    attributes jsonb DEFAULT '{}'::jsonb NOT NULL,
    discovery_source text DEFAULT 'manual'::text NOT NULL,
    confidence numeric(5,4) DEFAULT 1 NOT NULL,
    confirmed boolean DEFAULT true NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT resource_relations_attributes_check CHECK ((jsonb_typeof(attributes) = 'object'::text)),
    CONSTRAINT resource_relations_confidence_check CHECK (((confidence >= (0)::numeric) AND (confidence <= (1)::numeric))),
    CONSTRAINT resource_relations_discovery_source_check CHECK ((discovery_source = ANY (ARRAY['manual'::text, 'discovery'::text, 'import'::text]))),
    CONSTRAINT resource_relations_relation_type_check CHECK ((relation_type = ANY (ARRAY['contains'::text, 'deployed_on'::text, 'depends_on'::text, 'observed_by'::text, 'exposes'::text, 'served_by_mcp'::text])))
);

CREATE TABLE resource_role_bindings (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    role_id text NOT NULL,
    resource_id text NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT resource_role_bindings_subject_type_check CHECK ((subject_type = ANY (ARRAY['user'::text, 'group'::text])))
);

CREATE TABLE resource_role_permissions (
    role_id text NOT NULL,
    permission text NOT NULL
);

CREATE TABLE resource_roles (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    name text NOT NULL,
    builtin boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE resource_schemas (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    kind text NOT NULL,
    version integer NOT NULL,
    schema jsonb NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    name text DEFAULT ''::text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    icon text DEFAULT 'resource'::text NOT NULL,
    CONSTRAINT resource_schemas_kind_check CHECK (((length(btrim(kind)) >= 1) AND (length(btrim(kind)) <= 120))),
    CONSTRAINT resource_schemas_schema_check CHECK ((jsonb_typeof(schema) = 'object'::text)),
    CONSTRAINT resource_schemas_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text]))),
    CONSTRAINT resource_schemas_version_check CHECK ((version > 0))
);

CREATE TABLE role_bindings (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    role_id text NOT NULL,
    scope_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT role_bindings_subject_type_check CHECK ((subject_type = ANY (ARRAY['user'::text, 'group'::text])))
);

CREATE TABLE role_permissions (
    role_id text NOT NULL,
    permission text NOT NULL
);

CREATE TABLE roles (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    name text NOT NULL,
    scope_type text NOT NULL,
    builtin boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT roles_scope_type_check CHECK ((scope_type = ANY (ARRAY['platform'::text, 'team'::text, 'project'::text])))
);

CREATE TABLE scope_defaults (
    scope_id text NOT NULL,
    default_key text NOT NULL,
    resource_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT scope_defaults_default_key_check CHECK (((length(btrim(default_key)) >= 1) AND (length(btrim(default_key)) <= 120)))
);

CREATE TABLE scopes (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    scope_type text NOT NULL,
    parent_scope_id text,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT scopes_check CHECK ((((scope_type = 'platform'::text) AND (parent_scope_id IS NULL)) OR ((scope_type = ANY (ARRAY['team'::text, 'project'::text])) AND (parent_scope_id IS NOT NULL)))),
    CONSTRAINT scopes_scope_type_check CHECK ((scope_type = ANY (ARRAY['platform'::text, 'team'::text, 'project'::text]))),
    CONSTRAINT scopes_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text])))
);

CREATE TABLE sessions (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    user_id text NOT NULL,
    access_token_hash bytea NOT NULL,
    refresh_token_hash bytea NOT NULL,
    access_expires_at timestamp with time zone NOT NULL,
    refresh_expires_at timestamp with time zone NOT NULL,
    user_agent text DEFAULT ''::text NOT NULL,
    client_ip text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    last_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    revoked_at timestamp with time zone,
    CONSTRAINT sessions_client_ip_check CHECK ((length(client_ip) <= 255)),
    CONSTRAINT sessions_user_agent_check CHECK ((length(user_agent) <= 512))
);

CREATE TABLE skill_files (
    version_id text NOT NULL,
    path text NOT NULL,
    size integer NOT NULL,
    sha256 text NOT NULL,
    content bytea NOT NULL,
    CONSTRAINT skill_files_check CHECK ((octet_length(content) = size)),
    CONSTRAINT skill_files_path_check CHECK (((path <> ''::text) AND (path !~ '(^/|(^|/)\.\.(/|$))'::text))),
    CONSTRAINT skill_files_sha256_check CHECK ((sha256 ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT skill_files_size_check CHECK (((size >= 0) AND (size <= 8388608)))
);

CREATE TABLE skill_versions (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    skill_id text NOT NULL,
    source_version_id text,
    version integer NOT NULL,
    document jsonb NOT NULL,
    content_sha256 text NOT NULL,
    origin text DEFAULT ''::text NOT NULL,
    release_note text DEFAULT ''::text NOT NULL,
    issues jsonb DEFAULT '[]'::jsonb NOT NULL,
    status text DEFAULT 'draft'::text NOT NULL,
    created_by text,
    updated_by text,
    published_by text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    published_at timestamp with time zone,
    deleted_at timestamp with time zone,
    CONSTRAINT skill_versions_check CHECK (((status <> 'published'::text) OR (published_at IS NOT NULL))),
    CONSTRAINT skill_versions_content_sha256_check CHECK ((content_sha256 ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT skill_versions_document_check CHECK ((jsonb_typeof(document) = 'object'::text)),
    CONSTRAINT skill_versions_issues_check CHECK ((jsonb_typeof(issues) = 'array'::text)),
    CONSTRAINT skill_versions_release_note_check CHECK ((length(release_note) <= 2000)),
    CONSTRAINT skill_versions_status_check CHECK ((status = ANY (ARRAY['draft'::text, 'published'::text, 'disabled'::text]))),
    CONSTRAINT skill_versions_version_check CHECK ((version > 0))
);

CREATE TABLE skills (
    description text DEFAULT ''::text NOT NULL,
    source text DEFAULT 'user'::text NOT NULL,
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    scope_id text NOT NULL,
    name text NOT NULL,
    tags jsonb DEFAULT '[]'::jsonb NOT NULL,
    maintainer text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text,
    updated_by text,
    deleted_at timestamp with time zone,
    CONSTRAINT skills_id_check CHECK (((length(btrim(id)) >= 1) AND (length(btrim(id)) <= 200))),
    CONSTRAINT skills_id_no_whitespace CHECK ((id !~ '[[:space:]]'::text)),
    CONSTRAINT skills_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 200))),
    CONSTRAINT skills_source_check CHECK ((source = ANY (ARRAY['user'::text, 'imported'::text, 'built-in'::text]))),
    CONSTRAINT skills_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text, 'unknown'::text]))),
    CONSTRAINT skills_tags_check CHECK ((jsonb_typeof(tags) = 'array'::text))
);

CREATE TABLE task_queue (
    kind text NOT NULL,
    task_id text NOT NULL,
    token text DEFAULT ''::text NOT NULL,
    available_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE teams (
    id text DEFAULT (gen_random_uuid())::text NOT NULL,
    scope_id text NOT NULL,
    platform_id text NOT NULL,
    name text NOT NULL,
    labels jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text,
    updated_by text,
    deleted_at timestamp with time zone,
    icon text DEFAULT 'team'::text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    owner_ids text[] DEFAULT '{}'::text[] NOT NULL,
    CONSTRAINT teams_description_check CHECK ((length(description) <= 1000)),
    CONSTRAINT teams_icon_length CHECK (((length(icon) >= 1) AND (length(icon) <= 262144))),
    CONSTRAINT teams_labels_check CHECK ((jsonb_typeof(labels) = 'object'::text)),
    CONSTRAINT teams_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 120)))
);

CREATE TABLE users (
    id text NOT NULL,
    email text,
    name text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text,
    updated_by text,
    deleted_at timestamp with time zone,
    phone text,
    theme text DEFAULT 'auto'::text NOT NULL,
    sidebar_mode text DEFAULT 'fixed'::text NOT NULL,
    sidebar_collapsed boolean DEFAULT false NOT NULL,
    avatar_content_type text,
    avatar_data bytea,
    avatar_updated_at timestamp with time zone,
    password_hash text NOT NULL,
    password_changed_at timestamp with time zone DEFAULT now() NOT NULL,
    must_change_password boolean DEFAULT false NOT NULL,
    page_size integer DEFAULT 20 NOT NULL,
    auto_load_more boolean DEFAULT false NOT NULL,
    CONSTRAINT users_avatar_content_type_check CHECK ((avatar_content_type = ANY (ARRAY['image/jpeg'::text, 'image/png'::text]))),
    CONSTRAINT users_avatar_data_check CHECK ((((avatar_data IS NULL) AND (avatar_content_type IS NULL) AND (avatar_updated_at IS NULL)) OR ((avatar_data IS NOT NULL) AND (avatar_content_type IS NOT NULL) AND (avatar_updated_at IS NOT NULL)))),
    CONSTRAINT users_email_nonempty CHECK (((email IS NULL) OR (length(btrim(email)) > 0))),
    CONSTRAINT users_id_format CHECK ((id ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$'::text)),
    CONSTRAINT users_name_check CHECK (((length(btrim(name)) >= 1) AND (length(btrim(name)) <= 120))),
    CONSTRAINT users_page_size_check CHECK ((page_size = ANY (ARRAY[10, 20, 50, 100]))),
    CONSTRAINT users_phone_format CHECK (((phone IS NULL) OR (phone ~ '^\+?[0-9]{3,32}$'::text))),
    CONSTRAINT users_sidebar_mode_check CHECK ((sidebar_mode = ANY (ARRAY['fixed'::text, 'hover'::text]))),
    CONSTRAINT users_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text, 'locked'::text]))),
    CONSTRAINT users_theme_check CHECK ((theme = ANY (ARRAY['auto'::text, 'light'::text, 'dark'::text])))
);

INSERT INTO authorization_revision VALUES (true, 234);

INSERT INTO engine_capability_terms VALUES ('智能体循环', NULL, '2026-10-22 01:22:40.44285+00');
INSERT INTO engine_capability_terms VALUES ('上下文编排', NULL, '2026-10-22 01:22:40.44285+00');
INSERT INTO engine_capability_terms VALUES ('工具调用', NULL, '2026-10-22 01:22:40.44285+00');
INSERT INTO engine_capability_terms VALUES ('工具网关', NULL, '2026-10-22 01:22:40.44285+00');
INSERT INTO engine_capability_terms VALUES ('技能编排', NULL, '2026-10-22 01:22:40.44285+00');
INSERT INTO engine_capability_terms VALUES ('专家路由', NULL, '2026-10-22 01:22:40.44285+00');
INSERT INTO engine_capability_terms VALUES ('结构化输出', NULL, '2026-10-22 01:22:40.44285+00');
INSERT INTO engine_capability_terms VALUES ('检索增强', NULL, '2026-10-22 01:22:40.44285+00');
INSERT INTO engine_capability_terms VALUES ('工作流编排', NULL, '2026-10-22 01:22:40.44285+00');
INSERT INTO engine_capability_terms VALUES ('流式事件', NULL, '2026-10-22 01:22:40.44285+00');

INSERT INTO engine_scope_bindings VALUES ('2817fc61-c924-4760-84a7-06a0d3f8995f', 'a6689eb4-6fad-415f-87b4-d436d54d4cdc', 'general', NULL, NULL, '2026-10-22 01:22:40.306365+00', '2026-10-22 01:22:40.306365+00');

INSERT INTO engines VALUES ('a6689eb4-6fad-415f-87b4-d436d54d4cdc', 'default', '2817fc61-c924-4760-84a7-06a0d3f8995f', 'OpsSeek Engine', '统一承载诊断、巡检、技能和工作流的智能执行引擎。', 'lucide:Cpu', '{"capabilities": ["智能体循环", "上下文编排", "工具调用", "工具网关", "技能编排", "专家路由", "结构化输出", "检索增强", "工作流编排", "流式事件"]}', 'active', '2026-10-22 01:22:40.306365+00', '2026-10-22 01:22:40.306365+00', NULL, NULL, NULL);

INSERT INTO platforms VALUES ('default', '2817fc61-c924-4760-84a7-06a0d3f8995f', 'OpsSeek', '2026-10-22 01:22:31.617466+00', '2026-10-22 01:22:31.617466+00', NULL, NULL, NULL, 'lucide:Building2');

INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'inspection:execute');
INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'inspection:manage');
INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'diagnosis:read');
INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'diagnosis:start');
INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'discovery:run');
INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'relation:manage');
INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'resource:use');
INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'resource:delete');
INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'resource:update');
INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'resource:read');
INSERT INTO resource_role_permissions VALUES ('3b78297e-d41a-4911-84ef-e68a66f73440', 'inspection:execute');
INSERT INTO resource_role_permissions VALUES ('3b78297e-d41a-4911-84ef-e68a66f73440', 'diagnosis:read');
INSERT INTO resource_role_permissions VALUES ('3b78297e-d41a-4911-84ef-e68a66f73440', 'diagnosis:start');
INSERT INTO resource_role_permissions VALUES ('3b78297e-d41a-4911-84ef-e68a66f73440', 'discovery:run');
INSERT INTO resource_role_permissions VALUES ('3b78297e-d41a-4911-84ef-e68a66f73440', 'resource:use');
INSERT INTO resource_role_permissions VALUES ('3b78297e-d41a-4911-84ef-e68a66f73440', 'resource:read');
INSERT INTO resource_role_permissions VALUES ('6007eec6-9c72-4670-9222-59093c573681', 'diagnosis:read');
INSERT INTO resource_role_permissions VALUES ('6007eec6-9c72-4670-9222-59093c573681', 'resource:read');
INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'notification:read');
INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'notification:manage');
INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'notification:test');
INSERT INTO resource_role_permissions VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'notification:retry');
INSERT INTO resource_role_permissions VALUES ('6007eec6-9c72-4670-9222-59093c573681', 'notification:read');

INSERT INTO resource_roles VALUES ('9cc6ce00-5f1e-4cca-be06-bceb4ece9806', 'ResourceAdmin', true, '2026-10-22 01:22:31.617466+00');
INSERT INTO resource_roles VALUES ('3b78297e-d41a-4911-84ef-e68a66f73440', 'ResourceOperator', true, '2026-10-22 01:22:31.617466+00');
INSERT INTO resource_roles VALUES ('6007eec6-9c72-4670-9222-59093c573681', 'ResourceViewer', true, '2026-10-22 01:22:31.617466+00');

INSERT INTO resource_schemas VALUES ('ad0acccf-1d89-46ba-9569-3ee348c67f65', 'GenericMiddleware', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'disabled', '2026-10-22 01:22:31.617466+00', '通用中间件', '无法归入具体类型的中间件或平台服务。', 'lucide:Workflow');
INSERT INTO resource_schemas VALUES ('700df82f-4aca-4624-a6ea-138881c1863b', 'Tempo', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"url": {"type": "string", "title": "服务 URL", "format": "uri"}, "token": {"type": "string", "title": "访问 Token", "sensitive": true}, "password": {"type": "string", "title": "密码", "sensitive": true}, "username": {"type": "string", "title": "用户名", "sensitive": true}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 60, "maximum": 600, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:31.617466+00', 'Tempo', 'Tempo 链路追踪服务连接配置。', 'lucide:Activity');
INSERT INTO resource_schemas VALUES ('21af89e3-2e89-4b18-9574-7df4d6c7c459', 'Jaeger', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"url": {"type": "string", "title": "服务 URL", "format": "uri"}, "token": {"type": "string", "title": "访问 Token", "sensitive": true}, "password": {"type": "string", "title": "密码", "sensitive": true}, "username": {"type": "string", "title": "用户名", "sensitive": true}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 60, "maximum": 600, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:31.617466+00', 'Jaeger', 'Jaeger 链路追踪服务连接配置。', 'lucide:Activity');
INSERT INTO resource_schemas VALUES ('cbaac967-24cb-4a03-8f71-250e2c8365ba', 'Elastic', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'active', '2026-10-22 01:22:31.617466+00', 'Elastic Observability', 'Elastic 可观测性服务连接配置。', 'iconify:simple-icons:elasticsearch');
INSERT INTO resource_schemas VALUES ('70bfed51-bd3a-4bf2-8b43-30fb68054868', 'Pod', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'disabled', '2026-10-22 01:22:31.617466+00', '', '', 'lucide:Circle');
INSERT INTO resource_schemas VALUES ('48c80d07-04e0-4ba8-8743-03986df4c4f4', 'Endpoint', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'disabled', '2026-10-22 01:22:31.617466+00', '服务端点', '业务应用对外提供的访问端点。', 'lucide:ArrowLeftRight');
INSERT INTO resource_schemas VALUES ('52de74a8-a528-41cb-ad07-117ab1a28559', 'Prometheus', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "required": ["url"], "properties": {"url": {"type": "string", "title": "服务 URL", "format": "uri"}, "token": {"type": "string", "title": "访问 Token", "sensitive": true}, "password": {"type": "string", "title": "密码", "sensitive": true}, "username": {"type": "string", "title": "用户名", "sensitive": true}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 60, "maximum": 600, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:31.617466+00', 'Prometheus', 'Prometheus 指标查询和告警来源。', 'lucide:Activity');
INSERT INTO resource_schemas VALUES ('1eeeff00-3fb1-4caa-bb9f-799def2404df', 'Loki', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "required": ["url"], "properties": {"url": {"type": "string", "title": "服务 URL", "format": "uri"}, "token": {"type": "string", "title": "访问 Token", "sensitive": true}, "password": {"type": "string", "title": "密码", "sensitive": true}, "username": {"type": "string", "title": "用户名", "sensitive": true}, "tenant_id": {"type": "string", "title": "租户 ID"}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 60, "maximum": 600, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:31.617466+00', 'Loki', 'Loki 日志查询来源。', 'lucide:Activity');
INSERT INTO resource_schemas VALUES ('733f64fd-8296-4002-98a3-f938c1c5d081', 'OceanBase', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"host": {"type": "string", "title": "主机", "minLength": 1}, "mode": {"enum": ["mysql", "oracle"], "type": "string", "title": "兼容模式", "default": "mysql"}, "port": {"type": "integer", "title": "端口", "default": 2883, "maximum": 65535, "minimum": 1}, "database": {"type": "string", "title": "数据库名"}, "service_name": {"type": "string", "title": "Service Name"}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 10, "maximum": 300, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:36.368656+00', 'OceanBase', 'OceanBase database resource with unified MySQL and Oracle mode access.', 'lucide:Database');
INSERT INTO resource_schemas VALUES ('c4531680-54f3-4d8a-96ba-b8bc76bca495', 'Host', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'active', '2026-10-22 01:22:36.368656+00', 'Host', 'Host connection resource.', 'lucide:Server');
INSERT INTO resource_schemas VALUES ('dec79f55-80ae-4b19-a9a9-154a8de4856a', 'Docker', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'active', '2026-10-22 01:22:36.368656+00', 'Docker', 'Docker Engine resource.', 'iconify:simple-icons:docker');
INSERT INTO resource_schemas VALUES ('0409542e-5b66-446a-b282-60f5a9f2046c', 'TongRDS', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'active', '2026-10-22 01:22:36.368656+00', 'TongRDS', 'TongRDS database resource.', 'lucide:Database');
INSERT INTO resource_schemas VALUES ('b8614ea0-ddd8-4366-b0b3-ac4daf6c5827', 'Datadog', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'active', '2026-10-22 01:22:31.617466+00', 'Datadog', 'Datadog 可观测性服务连接配置。', 'lucide:Activity');
INSERT INTO resource_schemas VALUES ('19f2e289-a042-4071-81bb-581e7a30ad50', 'NotificationChannel', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'active', '2026-10-22 01:22:31.617466+00', '通知渠道', 'Webhook、邮件或其他通知目标。', 'lucide:Bell');
INSERT INTO resource_schemas VALUES ('de85d322-5744-4ae6-a843-30dd3106fab5', 'Runbook', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'active', '2026-10-22 01:22:31.617466+00', '运行手册', '可供运维流程引用的运行手册。', 'lucide:BookOpen');
INSERT INTO resource_schemas VALUES ('cdbbbc42-cd09-47c9-af20-9815b6cc521c', 'Namespace', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'disabled', '2026-10-22 01:22:31.617466+00', '', '', 'lucide:Circle');
INSERT INTO resource_schemas VALUES ('9fe57350-a502-49c5-a610-4071329e3f3b', 'Node', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'disabled', '2026-10-22 01:22:31.617466+00', '', '', 'lucide:Circle');
INSERT INTO resource_schemas VALUES ('2c7f38be-a5b9-4d61-aa90-98859aebb4a6', 'Workload', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'disabled', '2026-10-22 01:22:31.617466+00', '', '', 'lucide:Circle');
INSERT INTO resource_schemas VALUES ('46ee0a19-3759-4650-a31c-245d9f0f2edc', 'Service', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'disabled', '2026-10-22 01:22:31.617466+00', '', '', 'lucide:Circle');
INSERT INTO resource_schemas VALUES ('0b0d572a-f707-4edc-bb7f-afdc8cdbb554', 'Ingress', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'disabled', '2026-10-22 01:22:31.617466+00', '', '', 'lucide:Circle');
INSERT INTO resource_schemas VALUES ('ce4780eb-602c-4263-9a15-4a845e87d45f', 'Model', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'disabled', '2026-10-22 01:22:31.617466+00', '', '', 'lucide:Circle');
INSERT INTO resource_schemas VALUES ('758d1deb-b625-4899-995e-d5bbb5bb1ff9', 'GenericAPI', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'disabled', '2026-10-22 01:22:31.617466+00', '通用 API', '可通过 HTTP 访问的外部 API。', 'lucide:ArrowLeftRight');
INSERT INTO resource_schemas VALUES ('9e58deb0-bb72-4a72-9873-eb6828f2b90c', 'Redis', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"host": {"type": "string", "title": "主机", "minLength": 1}, "port": {"type": "integer", "title": "端口", "default": 6379, "maximum": 65535, "minimum": 1}, "database": {"type": "integer", "title": "数据库编号", "default": 0, "minimum": 0}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 10, "maximum": 300, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:31.617466+00', 'Redis', 'Redis resource with unified Direct/Agent read-only tools.', 'iconify:simple-icons:redis');
INSERT INTO resource_schemas VALUES ('4553e23c-dedf-42b7-81c2-beab20cb7ba6', 'Kubernetes', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"server": {"type": "string"}, "connection_mode": {"enum": ["kubeconfig", "endpoint"], "type": "string"}, "skip_tls_verify": {"type": "boolean"}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 60, "maximum": 600, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:31.617466+00', 'Kubernetes', 'Kubernetes cluster resource.', 'iconify:simple-icons:kubernetes');
INSERT INTO resource_schemas VALUES ('60d47c8f-b618-4b8c-853c-34b28099d0cd', 'Kafka', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"tls": {"type": "boolean", "title": "启用 TLS", "default": false}, "brokers": {"type": "array", "items": {"type": "string", "minLength": 1}, "title": "Broker 地址", "minItems": 1}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 10, "maximum": 300, "minimum": 1}, "tls_server_name": {"type": "string", "title": "TLS Server Name"}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:31.617466+00', '消息队列', 'Kafka resource with unified Direct/Agent access.', 'iconify:simple-icons:apache-kafka');
INSERT INTO resource_schemas VALUES ('d641d0a1-bef4-4cb8-b078-2cb1364b01db', 'RocketMQ', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"namespace": {"type": "string", "title": "Namespace"}, "broker_addr": {"type": "string", "title": "Broker 地址"}, "namesrv_addrs": {"type": "array", "items": {"type": "string", "minLength": 1}, "title": "NameServer 地址", "minItems": 1}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 10, "maximum": 300, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-12-04 00:00:00+00', '消息队列', 'RocketMQ resource with unified Direct/Agent read-only tools.', 'iconify:simple-icons:apache');
INSERT INTO resource_schemas VALUES ('d4af3cce-4312-449d-9a63-45a2986e45a9', 'PostgreSQL', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"host": {"type": "string", "title": "主机", "minLength": 1}, "port": {"type": "integer", "title": "端口", "default": 5432, "maximum": 65535, "minimum": 1}, "database": {"type": "string", "title": "数据库", "minLength": 1}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 10, "maximum": 300, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:31.617466+00', 'PostgreSQL', 'PostgreSQL database resource with Direct/Agent access.', 'iconify:simple-icons:postgresql');
INSERT INTO resource_schemas VALUES ('faf6837b-bfbc-4236-b0ef-99952f68042c', 'MySQL', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"host": {"type": "string", "title": "主机", "minLength": 1}, "port": {"type": "integer", "title": "端口", "default": 3306, "maximum": 65535, "minimum": 1}, "database": {"type": "string", "title": "数据库", "minLength": 1}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 10, "maximum": 300, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:36.368656+00', 'MySQL', 'MySQL database resource with Direct/Agent access.', 'lucide:Database');
INSERT INTO resource_schemas VALUES ('455d7d3f-53a2-4dfc-8214-ec60815edaf0', 'Oracle', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"sid": {"type": "string", "title": "SID"}, "tls": {"type": "boolean", "title": "启用 TCPS", "default": false}, "host": {"type": "string", "title": "主机", "minLength": 1}, "port": {"type": "integer", "title": "端口", "default": 1521, "maximum": 65535, "minimum": 1}, "service_name": {"type": "string", "title": "Service Name"}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 10, "maximum": 300, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:36.368656+00', 'Oracle', 'Oracle database resource with unified Direct/Agent access.', 'lucide:Database');
INSERT INTO resource_schemas VALUES ('97df70dc-7873-43a8-a1b4-4bb71515c6b3', 'Elasticsearch', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"url": {"type": "string", "title": "服务 URL", "minLength": 1}, "tls_insecure": {"type": "boolean", "title": "跳过 TLS 校验", "default": false}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 10, "maximum": 300, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:31.617466+00', 'Elasticsearch', 'Elasticsearch 文档数据库资源，支持集群、索引和分片诊断。', 'iconify:simple-icons:elasticsearch');
INSERT INTO resource_schemas VALUES ('b3d2e3a1-7f4e-4d6b-9a2c-1f8e6b5c4d30', 'MongoDB', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"host": {"type": "string", "title": "主机", "minLength": 1}, "port": {"type": "integer", "title": "端口", "default": 27017, "maximum": 65535, "minimum": 1}, "database": {"type": "string", "title": "数据库"}, "password": {"type": "string", "title": "密码", "sensitive": true}, "username": {"type": "string", "title": "用户名", "sensitive": true}, "auth_source": {"type": "string", "title": "认证数据库", "default": "admin"}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 10, "maximum": 300, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-11-27 00:00:00+00', 'MongoDB', 'MongoDB 文档数据库资源，支持 Direct 和 Agent 只读诊断工具。', 'iconify:simple-icons:mongodb');
INSERT INTO resource_schemas VALUES ('15eeb9c9-9176-4cab-8efd-b7ad841ce10f', 'MCP', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "additionalProperties": true}', 'active', '2026-10-22 01:22:31.617466+00', '工具接入', '提供受控工具能力的 MCP 服务。', 'lucide:Waypoints');
INSERT INTO resource_schemas VALUES ('840402b4-fd25-4e7a-8c1e-5e4b659d4ffb', 'MCP', 2, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "required": ["transport"], "properties": {"url": {"type": "string", "title": "服务 URL"}, "command": {"type": "string", "title": "启动命令"}, "transport": {"enum": ["stdio", "streamable_http"], "type": "string", "title": "传输方式"}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:31.617466+00', '工具接入', '提供受控工具能力的 MCP 服务；运行时接入在 T14 实施。', 'lucide:Waypoints');
INSERT INTO resource_schemas VALUES ('7bcb5e90-0238-4554-b6ea-9b789c648291', 'Artifact', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"url": {"type": "string", "title": "仓库 URL"}, "token": {"type": "string", "title": "访问 Token", "sensitive": true}, "password": {"type": "string", "title": "密码", "sensitive": true}, "provider": {"enum": ["oci", "harbor", "docker", "maven", "npm", "generic"], "type": "string", "title": "仓库类型"}, "username": {"type": "string", "title": "用户名", "sensitive": true}, "namespace": {"type": "string", "title": "命名空间"}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:31.617466+00', '制品仓库', 'Artifact repository resource.', 'lucide:Database');
INSERT INTO resource_schemas VALUES ('6189420f-4b89-4541-a544-59cd10010fed', 'MCP', 3, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "required": ["transport", "url"], "properties": {"url": {"type": "string", "title": "Server 地址", "format": "uri"}, "transport": {"enum": ["streamable_http", "sse"], "type": "string", "title": "传输方式"}, "tool_allowlist": {"type": "array", "items": {"type": "string", "maxLength": 128}, "title": "工具白名单"}, "request_headers": {"type": "object", "title": "请求 Header", "additionalProperties": {"type": "string"}}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 120, "maximum": 600, "minimum": 1}, "max_response_bytes": {"type": "integer", "title": "响应体大小限制（字节）", "default": 4194304, "maximum": 16777216, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:31.617466+00', '工具接入', '通过 Streamable HTTP 或 SSE 接入 MCP 服务。Token 加密后保存在资源本身；工具白名单支持通配符，空白表示不限制。', 'lucide:Waypoints');
INSERT INTO resource_schemas VALUES ('ba44185e-363a-4ab7-b2c2-632b3dcb830b', 'Nacos', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"host": {"type": "string", "title": "主机", "minLength": 1}, "port": {"type": "integer", "title": "端口", "default": 8848, "maximum": 65535, "minimum": 1}, "scheme": {"enum": ["http", "https"], "type": "string", "title": "协议", "default": "http"}, "context_path": {"type": "string", "title": "上下文路径", "default": "/nacos"}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 10, "maximum": 300, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:37.318307+00', '注册中心和配置中心', 'Nacos service registry and configuration center resource.', 'lucide:Network');
INSERT INTO resource_schemas VALUES ('b03332f0-36e8-4e1d-93b7-8ddac0ceb302', 'RabbitMQ', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"url": {"type": "string", "title": "Management API URL", "minLength": 1}, "tls_insecure": {"type": "boolean", "title": "跳过 TLS 校验", "default": false}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 10, "maximum": 300, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:36.368656+00', '消息队列', 'RabbitMQ Management API resource with unified Direct/Agent access.', 'iconify:simple-icons:rabbitmq');
INSERT INTO resource_schemas VALUES ('0468a3c9-98ac-4450-9f7f-21b71f76a9ef', 'NATS', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"url": {"type": "string", "title": "NATS 地址", "minLength": 1}, "tls_insecure": {"type": "boolean", "title": "跳过 TLS 校验", "default": false}, "monitoring_url": {"type": "string", "title": "监控地址"}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 10, "maximum": 300, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-11-26 03:30:00+00', '消息队列', 'NATS resource with Direct and Agent access.', 'iconify:simple-icons:natsdotio');
INSERT INTO resource_schemas VALUES ('3d8ed7ab-62f3-4bc5-843e-e0907c6ae6c4', 'MinIO', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"region": {"type": "string"}, "secure": {"type": "boolean", "default": false}, "endpoint": {"type": "string", "minLength": 1}, "timeout_seconds": {"type": "integer", "default": 10, "maximum": 300, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:38.285744+00', '对象存储', 'MinIO object storage resource with unified Direct/Agent access.', 'lucide:Database');
INSERT INTO resource_schemas VALUES ('97eaf9fc-7736-45d8-94ff-2d6e5d1aa5a9', 'Repository', 2, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"url": {"type": "string", "title": "Git 仓库 URL"}, "path": {"type": "string", "title": "Bundle 工作副本路径", "readOnly": true}, "endpoint": {"type": "string", "title": "仓库端点（分支:commit ID）", "readOnly": true}, "provider": {"type": "string", "title": "代码托管平台"}, "s3_bucket": {"type": "string", "title": "S3 Bucket", "readOnly": true}, "s3_prefix": {"type": "string", "title": "S3 Prefix", "readOnly": true}, "s3_endpoint": {"type": "string", "title": "S3 Endpoint", "readOnly": true}, "storage_key": {"type": "string", "title": "Bundle 存储键", "readOnly": true}, "default_branch": {"type": "string", "title": "默认分支"}, "storage_backend": {"enum": ["local", "postgres", "s3"], "type": "string", "title": "Bundle 存储后端", "readOnly": true}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:31.617466+00', '代码仓库', '支持实时 Git 仓库和上传 Bundle 仓库的代码上下文资源。', 'lucide:FolderGit2');
INSERT INTO resource_schemas VALUES ('85ec4ec7-01f5-4b66-b7f4-8f08697c7c3a', 'Skywalking', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"url": {"type": "string", "title": "服务 URL", "format": "uri"}, "token": {"type": "string", "title": "访问 Token", "sensitive": true}, "password": {"type": "string", "title": "密码", "sensitive": true}, "username": {"type": "string", "title": "用户名", "sensitive": true}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 60, "maximum": 600, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-11-16 05:39:31.517241+00', 'Skywalking', 'Skywalking distributed tracing resource.', 'lucide:Route');
INSERT INTO resource_schemas VALUES ('a2b641d9-1e8b-4f21-965d-8b4c01ad7a7c', 'Alertmanager', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "properties": {"url": {"type": "string", "title": "服务 URL", "format": "uri"}, "token": {"type": "string", "title": "访问 Token", "sensitive": true}, "password": {"type": "string", "title": "密码", "sensitive": true}, "username": {"type": "string", "title": "用户名", "sensitive": true}, "timeout_seconds": {"type": "integer", "title": "超时时间（秒）", "default": 60, "maximum": 600, "minimum": 1}}, "additionalProperties": false}', 'active', '2026-11-26 00:00:00+00', 'Alertmanager', 'Alertmanager 告警服务连接配置。', 'lucide:Siren');
INSERT INTO resource_schemas VALUES ('27625acc-687a-447c-9169-68982682b1cb', 'KnowledgeBase', 2, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "required": ["source_type"], "properties": {"top_k": {"type": "integer", "title": "返回片段数", "default": 5, "maximum": 20, "minimum": 1}, "api_key": {"type": "string", "title": "Dify Dataset API Key", "sensitive": true}, "base_url": {"type": "string", "title": "Dify API 根地址", "format": "uri", "description": "例如 https://api.dify.ai/v1。"}, "documents": {"type": "array", "items": {"type": "object", "required": ["id", "content"], "properties": {"id": {"type": "string", "maxLength": 200, "minLength": 1}, "title": {"type": "string", "maxLength": 500}, "content": {"type": "string", "maxLength": 200000, "minLength": 1}, "metadata": {"type": "object"}, "source_uri": {"type": "string", "maxLength": 2000}, "updated_at": {"type": "string", "format": "date-time"}}, "additionalProperties": false}, "title": "托管文档", "maxItems": 10000}, "dataset_id": {"type": "string", "title": "Dify Dataset ID"}, "source_type": {"enum": ["local", "dify"], "type": "string", "title": "知识来源", "default": "local"}, "search_method": {"enum": ["hybrid_search", "semantic_search", "keyword_search", "full_text_search"], "type": "string", "title": "检索方式", "default": "hybrid_search"}, "embedding_model": {"type": "string", "title": "向量模型", "description": "模型需声明 embedding 能力并支持 1536 维输出。"}, "score_threshold": {"type": "number", "title": "相关度阈值", "default": 0.5, "maximum": 1, "minimum": 0}, "embedding_provider_id": {"type": "string", "title": "向量模型 Provider ID", "description": "本地托管文档使用的 embedding Provider。"}, "score_threshold_enabled": {"type": "boolean", "title": "启用相关度阈值", "default": false}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:35.732849+00', '知识库', '按 Scope 管理、可索引并提供可追溯片段的知识文档集合。', 'lucide:BookOpen');
INSERT INTO resource_schemas VALUES ('61fc92cd-9c8e-42f5-b09e-26cf2448cd39', 'Workflow', 1, '{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema", "required": ["version", "nodes", "edges", "enabled"], "properties": {"edges": {"type": "array", "items": {"type": "object", "required": ["from", "to"], "properties": {"to": {"type": "string"}, "from": {"type": "string"}}, "additionalProperties": false}, "maxItems": 1000}, "nodes": {"type": "array", "items": {"type": "object", "required": ["id", "type", "name"], "properties": {"id": {"type": "string", "pattern": "^[A-Za-z][A-Za-z0-9_.-]{0,119}$"}, "name": {"type": "string", "maxLength": 200, "minLength": 1}, "type": {"enum": ["agent", "skill", "tool", "retrieval", "parallel", "approval"], "type": "string"}, "retry": {"type": "object", "properties": {"max_attempts": {"type": "integer", "maximum": 10, "minimum": 0}, "backoff_seconds": {"type": "integer", "maximum": 3600, "minimum": 0}}, "additionalProperties": false}, "config": {"type": "object"}, "timeout_seconds": {"type": "integer", "maximum": 3600, "minimum": 0}}, "additionalProperties": false}, "maxItems": 200, "minItems": 1}, "enabled": {"type": "boolean"}, "version": {"type": "integer", "minimum": 1}, "description": {"type": "string", "maxLength": 2000}}, "additionalProperties": false}', 'active', '2026-10-22 01:22:35.732849+00', 'AI 工作流', '由 Agent、Skill、Tool、检索、并行和审批节点组成的版本化 DAG。', 'lucide:Circle');

INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'audit:read');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'inspection:execute');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'inspection:manage');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'diagnosis:read');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'diagnosis:start');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'relation:manage');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'resource:use');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'resource:delete');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'resource:update');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'resource:create');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'resource:read');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'project:manage');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'team:manage');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'organization:read');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'inspection:execute');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'diagnosis:read');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'diagnosis:start');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'resource:use');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'resource:read');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'organization:read');
INSERT INTO role_permissions VALUES ('e9b6da21-9b77-4774-ba82-3259fc845000', 'diagnosis:read');
INSERT INTO role_permissions VALUES ('e9b6da21-9b77-4774-ba82-3259fc845000', 'resource:read');
INSERT INTO role_permissions VALUES ('e9b6da21-9b77-4774-ba82-3259fc845000', 'organization:read');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'relation:manage');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'resource:use');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'resource:delete');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'resource:update');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'resource:create');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'resource:read');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'project:manage');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'team:manage');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'organization:read');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'inspection:execute');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'diagnosis:read');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'diagnosis:start');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'resource:use');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'resource:read');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'organization:read');
INSERT INTO role_permissions VALUES ('8ce59528-658a-499e-b63d-28dad1596b0d', 'diagnosis:read');
INSERT INTO role_permissions VALUES ('8ce59528-658a-499e-b63d-28dad1596b0d', 'resource:read');
INSERT INTO role_permissions VALUES ('8ce59528-658a-499e-b63d-28dad1596b0d', 'organization:read');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'relation:manage');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'resource:use');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'resource:delete');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'resource:update');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'resource:create');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'resource:read');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'project:manage');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'organization:read');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'inspection:execute');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'diagnosis:read');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'diagnosis:start');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'resource:use');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'resource:read');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'organization:read');
INSERT INTO role_permissions VALUES ('4ef9298b-c770-4823-9cee-54becdbbf9d5', 'diagnosis:read');
INSERT INTO role_permissions VALUES ('4ef9298b-c770-4823-9cee-54becdbbf9d5', 'resource:read');
INSERT INTO role_permissions VALUES ('4ef9298b-c770-4823-9cee-54becdbbf9d5', 'organization:read');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'member:grant');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'member:grant');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'member:grant');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'inspection:execute');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'diagnosis:read');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'diagnosis:start');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'inspection:execute');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'diagnosis:read');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'diagnosis:start');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'expert:use');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'expert:manage');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'expert:read');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'skill:execute');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'skill:manage');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'skill:read');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'provider:use');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'provider:manage');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'provider:read');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'expert:use');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'expert:read');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'skill:execute');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'skill:read');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'provider:use');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'provider:read');
INSERT INTO role_permissions VALUES ('e9b6da21-9b77-4774-ba82-3259fc845000', 'expert:read');
INSERT INTO role_permissions VALUES ('e9b6da21-9b77-4774-ba82-3259fc845000', 'skill:read');
INSERT INTO role_permissions VALUES ('e9b6da21-9b77-4774-ba82-3259fc845000', 'provider:read');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'expert:use');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'expert:manage');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'expert:read');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'skill:execute');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'skill:manage');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'skill:read');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'provider:use');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'provider:manage');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'provider:read');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'expert:use');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'expert:read');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'skill:execute');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'skill:read');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'provider:use');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'provider:read');
INSERT INTO role_permissions VALUES ('8ce59528-658a-499e-b63d-28dad1596b0d', 'expert:read');
INSERT INTO role_permissions VALUES ('8ce59528-658a-499e-b63d-28dad1596b0d', 'skill:read');
INSERT INTO role_permissions VALUES ('8ce59528-658a-499e-b63d-28dad1596b0d', 'provider:read');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'expert:use');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'expert:manage');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'expert:read');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'skill:execute');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'skill:manage');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'skill:read');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'provider:use');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'provider:manage');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'provider:read');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'expert:use');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'expert:read');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'skill:execute');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'skill:read');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'provider:use');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'provider:read');
INSERT INTO role_permissions VALUES ('4ef9298b-c770-4823-9cee-54becdbbf9d5', 'expert:read');
INSERT INTO role_permissions VALUES ('4ef9298b-c770-4823-9cee-54becdbbf9d5', 'skill:read');
INSERT INTO role_permissions VALUES ('4ef9298b-c770-4823-9cee-54becdbbf9d5', 'provider:read');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'expert_group:read');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'expert_group:read');
INSERT INTO role_permissions VALUES ('e9b6da21-9b77-4774-ba82-3259fc845000', 'expert_group:read');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'expert_group:read');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'expert_group:read');
INSERT INTO role_permissions VALUES ('8ce59528-658a-499e-b63d-28dad1596b0d', 'expert_group:read');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'expert_group:read');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'expert_group:read');
INSERT INTO role_permissions VALUES ('4ef9298b-c770-4823-9cee-54becdbbf9d5', 'expert_group:read');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'expert_group:manage');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'expert_group:manage');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'expert_group:manage');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'expert_group:use');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'expert_group:use');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'expert_group:use');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'expert_group:use');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'expert_group:use');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'expert_group:use');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'engine:use');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'engine:manage');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'engine:read');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'engine:use');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'engine:read');
INSERT INTO role_permissions VALUES ('e9b6da21-9b77-4774-ba82-3259fc845000', 'engine:read');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'engine:use');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'engine:manage');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'engine:read');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'engine:use');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'engine:read');
INSERT INTO role_permissions VALUES ('8ce59528-658a-499e-b63d-28dad1596b0d', 'engine:read');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'engine:use');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'engine:manage');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'engine:read');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'engine:use');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'engine:read');
INSERT INTO role_permissions VALUES ('4ef9298b-c770-4823-9cee-54becdbbf9d5', 'engine:read');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'notification:read');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'notification:manage');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'notification:test');
INSERT INTO role_permissions VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'notification:retry');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'notification:read');
INSERT INTO role_permissions VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'notification:test');
INSERT INTO role_permissions VALUES ('e9b6da21-9b77-4774-ba82-3259fc845000', 'notification:read');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'notification:read');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'notification:manage');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'notification:test');
INSERT INTO role_permissions VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'notification:retry');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'notification:read');
INSERT INTO role_permissions VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'notification:test');
INSERT INTO role_permissions VALUES ('8ce59528-658a-499e-b63d-28dad1596b0d', 'notification:read');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'notification:read');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'notification:manage');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'notification:test');
INSERT INTO role_permissions VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'notification:retry');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'notification:read');
INSERT INTO role_permissions VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'notification:test');
INSERT INTO role_permissions VALUES ('4ef9298b-c770-4823-9cee-54becdbbf9d5', 'notification:read');

INSERT INTO roles VALUES ('a6448a92-25b1-4191-84e3-86e8a013d59a', 'PlatformAdmin', 'platform', true, '2026-10-22 01:22:31.617466+00');
INSERT INTO roles VALUES ('85c46e68-001e-4988-8cae-ab2d11ee3d3e', 'PlatformOperator', 'platform', true, '2026-10-22 01:22:31.617466+00');
INSERT INTO roles VALUES ('e9b6da21-9b77-4774-ba82-3259fc845000', 'PlatformViewer', 'platform', true, '2026-10-22 01:22:31.617466+00');
INSERT INTO roles VALUES ('a532826a-6fc9-457a-b6b9-0cdde6d40a10', 'TeamAdmin', 'team', true, '2026-10-22 01:22:31.617466+00');
INSERT INTO roles VALUES ('3770afba-f895-4192-a5dd-9aa364f9070c', 'TeamOperator', 'team', true, '2026-10-22 01:22:31.617466+00');
INSERT INTO roles VALUES ('8ce59528-658a-499e-b63d-28dad1596b0d', 'TeamViewer', 'team', true, '2026-10-22 01:22:31.617466+00');
INSERT INTO roles VALUES ('ce4a0d04-44de-49b6-b4d0-03b8b4b0f03d', 'ProjectAdmin', 'project', true, '2026-10-22 01:22:31.617466+00');
INSERT INTO roles VALUES ('74b4d25e-f72f-413e-9d25-4671056028ea', 'ProjectOperator', 'project', true, '2026-10-22 01:22:31.617466+00');
INSERT INTO roles VALUES ('4ef9298b-c770-4823-9cee-54becdbbf9d5', 'ProjectViewer', 'project', true, '2026-10-22 01:22:31.617466+00');

INSERT INTO scopes VALUES ('2817fc61-c924-4760-84a7-06a0d3f8995f', 'default', 'platform', NULL, 'active', '2026-10-22 01:22:31.617466+00', '2026-10-22 01:22:31.617466+00', NULL);

SELECT pg_catalog.setval('diagnosis_events_id_seq', 1, false);

ALTER TABLE ONLY ai_workflow_runs
    ADD CONSTRAINT ai_workflow_runs_execution_id_key UNIQUE (execution_id);

ALTER TABLE ONLY ai_workflow_runs
    ADD CONSTRAINT ai_workflow_runs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY application_dependencies
    ADD CONSTRAINT application_dependencies_application_id_target_resource_id__key UNIQUE (application_id, target_resource_id, dependency_kind);

ALTER TABLE ONLY application_dependencies
    ADD CONSTRAINT application_dependencies_pkey PRIMARY KEY (id);

ALTER TABLE ONLY application_instances
    ADD CONSTRAINT application_instances_application_id_name_key UNIQUE (application_id, name);

ALTER TABLE ONLY application_instances
    ADD CONSTRAINT application_instances_pkey PRIMARY KEY (id);

ALTER TABLE ONLY application_relations
    ADD CONSTRAINT application_relations_application_id_target_application_id_key UNIQUE (application_id, target_application_id);

ALTER TABLE ONLY application_relations
    ADD CONSTRAINT application_relations_pkey PRIMARY KEY (id);

ALTER TABLE ONLY applications
    ADD CONSTRAINT applications_pkey PRIMARY KEY (id);

ALTER TABLE ONLY audit_events
    ADD CONSTRAINT audit_events_pkey PRIMARY KEY (id);

ALTER TABLE ONLY audit_retention_runs
    ADD CONSTRAINT audit_retention_runs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY authorization_revision
    ADD CONSTRAINT authorization_revision_pkey PRIMARY KEY (id);

ALTER TABLE ONLY builtin_skill_catalog
    ADD CONSTRAINT builtin_skill_catalog_pkey PRIMARY KEY (build_id, skill_id);

ALTER TABLE ONLY cache_entries
    ADD CONSTRAINT cache_entries_pkey PRIMARY KEY (cache_key);

ALTER TABLE ONLY capability_uses
    ADD CONSTRAINT capability_uses_pkey PRIMARY KEY (kind, version_id, execution_id);

ALTER TABLE ONLY diagnosis_causal_chains
    ADD CONSTRAINT diagnosis_causal_chains_pkey PRIMARY KEY (id);

ALTER TABLE ONLY diagnosis_causal_chains
    ADD CONSTRAINT diagnosis_causal_chains_run_id_key UNIQUE (run_id);

ALTER TABLE ONLY diagnosis_causal_chains
    ADD CONSTRAINT diagnosis_causal_chains_session_id_version_key UNIQUE (session_id, version);

ALTER TABLE ONLY diagnosis_events
    ADD CONSTRAINT diagnosis_events_pkey PRIMARY KEY (id);

ALTER TABLE ONLY diagnosis_evidence
    ADD CONSTRAINT diagnosis_evidence_pkey PRIMARY KEY (id);

ALTER TABLE ONLY diagnosis_messages
    ADD CONSTRAINT diagnosis_messages_pkey PRIMARY KEY (id);

ALTER TABLE ONLY diagnosis_reports
    ADD CONSTRAINT diagnosis_reports_pkey PRIMARY KEY (id);

ALTER TABLE ONLY diagnosis_reports
    ADD CONSTRAINT diagnosis_reports_run_id_key UNIQUE (run_id);

ALTER TABLE ONLY diagnosis_runs
    ADD CONSTRAINT diagnosis_runs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY diagnosis_runs
    ADD CONSTRAINT diagnosis_runs_session_id_sequence_key UNIQUE (session_id, sequence);

ALTER TABLE ONLY diagnosis_sessions
    ADD CONSTRAINT diagnosis_sessions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY diagnosis_targets
    ADD CONSTRAINT diagnosis_targets_pkey PRIMARY KEY (session_id, resource_id);

ALTER TABLE ONLY engine_capability_terms
    ADD CONSTRAINT engine_capability_terms_pkey PRIMARY KEY (term);

ALTER TABLE ONLY engine_execution_events
    ADD CONSTRAINT engine_execution_events_pkey PRIMARY KEY (execution_id, sequence);

ALTER TABLE ONLY engine_execution_evidence
    ADD CONSTRAINT engine_execution_evidence_pkey PRIMARY KEY (id);

ALTER TABLE ONLY engine_execution_models
    ADD CONSTRAINT engine_execution_models_pkey PRIMARY KEY (execution_id, provider_id, model_name);

ALTER TABLE ONLY engine_execution_tool_calls
    ADD CONSTRAINT engine_execution_tool_calls_pkey PRIMARY KEY (execution_id, sequence);

ALTER TABLE ONLY engine_executions
    ADD CONSTRAINT engine_executions_pkey PRIMARY KEY (execution_id);

ALTER TABLE ONLY engine_scope_bindings
    ADD CONSTRAINT engine_scope_bindings_pkey PRIMARY KEY (scope_id, tag);

ALTER TABLE ONLY engines
    ADD CONSTRAINT engines_pkey PRIMARY KEY (id);

ALTER TABLE ONLY expert_group_members
    ADD CONSTRAINT expert_group_members_pkey PRIMARY KEY (group_version_id, "position");

ALTER TABLE ONLY expert_group_members
    ADD CONSTRAINT expert_group_members_version_expert_key UNIQUE (group_version_id, expert_id);

ALTER TABLE ONLY expert_group_versions
    ADD CONSTRAINT expert_group_versions_group_id_version_key UNIQUE (group_id, version);

ALTER TABLE ONLY expert_group_versions
    ADD CONSTRAINT expert_group_versions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY expert_groups
    ADD CONSTRAINT expert_groups_pkey PRIMARY KEY (id);

ALTER TABLE ONLY expert_versions
    ADD CONSTRAINT expert_versions_expert_id_version_key UNIQUE (expert_id, version);

ALTER TABLE ONLY expert_versions
    ADD CONSTRAINT expert_versions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY experts
    ADD CONSTRAINT experts_pkey PRIMARY KEY (id);

ALTER TABLE ONLY group_members
    ADD CONSTRAINT group_members_pkey PRIMARY KEY (group_id, user_id);

ALTER TABLE ONLY groups
    ADD CONSTRAINT groups_pkey PRIMARY KEY (id);

ALTER TABLE ONLY inspection_batch_reports
    ADD CONSTRAINT inspection_batch_reports_pkey PRIMARY KEY (run_id, execution_id);

ALTER TABLE ONLY inspection_events
    ADD CONSTRAINT inspection_events_pkey PRIMARY KEY (id);

ALTER TABLE ONLY inspection_events
    ADD CONSTRAINT inspection_events_run_id_level_title_key UNIQUE (run_id, level, title);

ALTER TABLE ONLY inspection_jobs
    ADD CONSTRAINT inspection_jobs_idempotency_key_key UNIQUE (idempotency_key);

ALTER TABLE ONLY inspection_jobs
    ADD CONSTRAINT inspection_jobs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY inspection_jobs
    ADD CONSTRAINT inspection_jobs_run_id_key UNIQUE (run_id);

ALTER TABLE ONLY inspection_notification_rule_channels
    ADD CONSTRAINT inspection_notification_rule_channels_pkey PRIMARY KEY (rule_id, channel_id);

ALTER TABLE ONLY inspection_notification_rules
    ADD CONSTRAINT inspection_notification_rules_pkey PRIMARY KEY (id);

ALTER TABLE ONLY inspection_run_notifications
    ADD CONSTRAINT inspection_run_notifications_pkey PRIMARY KEY (id);

ALTER TABLE ONLY inspection_run_notifications
    ADD CONSTRAINT inspection_run_notifications_run_channel_unique UNIQUE (run_id, channel_id);

ALTER TABLE ONLY inspection_run_targets
    ADD CONSTRAINT inspection_run_targets_pkey PRIMARY KEY (run_id, resource_id);

ALTER TABLE ONLY inspection_runs
    ADD CONSTRAINT inspection_runs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY inspection_runs
    ADD CONSTRAINT inspection_runs_task_id_window_start_key UNIQUE (task_id, window_start);

ALTER TABLE ONLY inspection_tasks
    ADD CONSTRAINT inspection_tasks_pkey PRIMARY KEY (id);

ALTER TABLE ONLY knowledge_chunks
    ADD CONSTRAINT knowledge_chunks_pkey PRIMARY KEY (generation_id, knowledge_base_id, chunk_id);

ALTER TABLE ONLY knowledge_index_jobs
    ADD CONSTRAINT knowledge_index_jobs_pkey PRIMARY KEY (knowledge_base_id);

ALTER TABLE ONLY knowledge_indexes
    ADD CONSTRAINT knowledge_indexes_pkey PRIMARY KEY (knowledge_base_id);

ALTER TABLE ONLY mcp_server_snapshots
    ADD CONSTRAINT mcp_server_snapshots_pkey PRIMARY KEY (id);

ALTER TABLE ONLY notification_channel_test_limits
    ADD CONSTRAINT notification_channel_test_limits_pkey PRIMARY KEY (channel_id);

ALTER TABLE ONLY notification_channel_versions
    ADD CONSTRAINT notification_channel_versions_channel_id_version_key UNIQUE (channel_id, version);

ALTER TABLE ONLY notification_channel_versions
    ADD CONSTRAINT notification_channel_versions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY notification_channels
    ADD CONSTRAINT notification_channels_id_scope_unique UNIQUE (id, scope_id);

ALTER TABLE ONLY notification_channels
    ADD CONSTRAINT notification_channels_pkey PRIMARY KEY (id);

ALTER TABLE ONLY platforms
    ADD CONSTRAINT platforms_pkey PRIMARY KEY (id);

ALTER TABLE ONLY platforms
    ADD CONSTRAINT platforms_scope_id_key UNIQUE (scope_id);

ALTER TABLE ONLY project_topology_annotations
    ADD CONSTRAINT project_topology_annotations_pkey PRIMARY KEY (id);

ALTER TABLE ONLY project_topology_edges
    ADD CONSTRAINT project_topology_edges_pkey PRIMARY KEY (id);

ALTER TABLE ONLY project_topology_positions
    ADD CONSTRAINT project_topology_positions_pkey PRIMARY KEY (project_id, node_id);

ALTER TABLE ONLY project_topology_resources
    ADD CONSTRAINT project_topology_resources_pkey PRIMARY KEY (project_id, resource_id);

ALTER TABLE ONLY projects
    ADD CONSTRAINT projects_pkey PRIMARY KEY (id);

ALTER TABLE ONLY projects
    ADD CONSTRAINT projects_scope_id_key UNIQUE (scope_id);

ALTER TABLE ONLY provider_execution_leases
    ADD CONSTRAINT provider_execution_leases_pkey PRIMARY KEY (id);

ALTER TABLE ONLY provider_request_events
    ADD CONSTRAINT provider_request_events_pkey PRIMARY KEY (id);

ALTER TABLE ONLY provider_scope_bindings
    ADD CONSTRAINT provider_scope_bindings_pkey PRIMARY KEY (scope_id, tag);

ALTER TABLE ONLY providers
    ADD CONSTRAINT providers_pkey PRIMARY KEY (id);

ALTER TABLE ONLY repository_bundles
    ADD CONSTRAINT repository_bundles_pkey PRIMARY KEY (resource_id);

ALTER TABLE ONLY resource_connection_checks
    ADD CONSTRAINT resource_connection_checks_pkey PRIMARY KEY (id);

ALTER TABLE ONLY resource_relations
    ADD CONSTRAINT resource_relations_pkey PRIMARY KEY (id);

ALTER TABLE ONLY resource_relations
    ADD CONSTRAINT resource_relations_source_resource_id_target_resource_id_re_key UNIQUE (source_resource_id, target_resource_id, relation_type);

ALTER TABLE ONLY resource_role_bindings
    ADD CONSTRAINT resource_role_bindings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY resource_role_bindings
    ADD CONSTRAINT resource_role_bindings_subject_type_subject_id_role_id_reso_key UNIQUE (subject_type, subject_id, role_id, resource_id);

ALTER TABLE ONLY resource_role_permissions
    ADD CONSTRAINT resource_role_permissions_pkey PRIMARY KEY (role_id, permission);

ALTER TABLE ONLY resource_roles
    ADD CONSTRAINT resource_roles_name_key UNIQUE (name);

ALTER TABLE ONLY resource_roles
    ADD CONSTRAINT resource_roles_pkey PRIMARY KEY (id);

ALTER TABLE ONLY resource_schemas
    ADD CONSTRAINT resource_schemas_kind_version_key UNIQUE (kind, version);

ALTER TABLE ONLY resource_schemas
    ADD CONSTRAINT resource_schemas_pkey PRIMARY KEY (id);

ALTER TABLE ONLY resources
    ADD CONSTRAINT resources_pkey PRIMARY KEY (id);

ALTER TABLE ONLY role_bindings
    ADD CONSTRAINT role_bindings_pkey PRIMARY KEY (id);

ALTER TABLE ONLY role_bindings
    ADD CONSTRAINT role_bindings_subject_type_subject_id_role_id_scope_id_key UNIQUE (subject_type, subject_id, role_id, scope_id);

ALTER TABLE ONLY role_permissions
    ADD CONSTRAINT role_permissions_pkey PRIMARY KEY (role_id, permission);

ALTER TABLE ONLY roles
    ADD CONSTRAINT roles_name_key UNIQUE (name);

ALTER TABLE ONLY roles
    ADD CONSTRAINT roles_pkey PRIMARY KEY (id);

ALTER TABLE ONLY scope_defaults
    ADD CONSTRAINT scope_defaults_pkey PRIMARY KEY (scope_id, default_key);

ALTER TABLE ONLY scopes
    ADD CONSTRAINT scopes_pkey PRIMARY KEY (id);

ALTER TABLE ONLY sessions
    ADD CONSTRAINT sessions_access_token_hash_key UNIQUE (access_token_hash);

ALTER TABLE ONLY sessions
    ADD CONSTRAINT sessions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY sessions
    ADD CONSTRAINT sessions_refresh_token_hash_key UNIQUE (refresh_token_hash);

ALTER TABLE ONLY skill_files
    ADD CONSTRAINT skill_files_pkey PRIMARY KEY (version_id, path);

ALTER TABLE ONLY skill_scope_defaults
    ADD CONSTRAINT skill_scope_defaults_pkey PRIMARY KEY (scope_id);

ALTER TABLE ONLY skill_versions
    ADD CONSTRAINT skill_versions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY skill_versions
    ADD CONSTRAINT skill_versions_skill_resource_id_version_key UNIQUE (skill_id, version);

ALTER TABLE ONLY skills
    ADD CONSTRAINT skills_pkey PRIMARY KEY (id);

ALTER TABLE ONLY task_queue
    ADD CONSTRAINT task_queue_pkey PRIMARY KEY (kind, task_id);

ALTER TABLE ONLY teams
    ADD CONSTRAINT teams_pkey PRIMARY KEY (id);

ALTER TABLE ONLY teams
    ADD CONSTRAINT teams_scope_id_key UNIQUE (scope_id);

ALTER TABLE ONLY users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);

CREATE INDEX ai_workflow_runs_scope_idx ON ai_workflow_runs USING btree (scope_id, created_at DESC);

CREATE INDEX ai_workflow_runs_status_idx ON ai_workflow_runs USING btree (status, updated_at);

CREATE INDEX ai_workflow_runs_workflow_idx ON ai_workflow_runs USING btree (workflow_resource_id, created_at DESC);

CREATE INDEX application_dependencies_application_idx ON application_dependencies USING btree (application_id);

CREATE INDEX application_dependencies_target_idx ON application_dependencies USING btree (target_resource_id);

CREATE INDEX application_instances_application_idx ON application_instances USING btree (application_id);

CREATE INDEX application_instances_target_idx ON application_instances USING btree (target_resource_id);

CREATE INDEX application_relations_application_idx ON application_relations USING btree (application_id);

CREATE INDEX application_relations_target_idx ON application_relations USING btree (target_application_id);

CREATE UNIQUE INDEX applications_project_external_uid_idx ON applications USING btree (project_id, external_uid) WHERE ((deleted_at IS NULL) AND (external_uid <> ''::text));

CREATE INDEX applications_project_idx ON applications USING btree (project_id) WHERE (deleted_at IS NULL);

CREATE INDEX audit_events_actor_idx ON audit_events USING btree (actor_user_id, created_at DESC);

CREATE INDEX audit_events_created_at_idx ON audit_events USING btree (created_at DESC);

CREATE INDEX audit_events_scope_idx ON audit_events USING btree (scope_id, created_at DESC);

CREATE INDEX cache_entries_expiry_idx ON cache_entries USING btree (expires_at);

CREATE INDEX diagnosis_causal_chain_jobs ON diagnosis_runs USING btree (causal_chain_status, causal_chain_lease_until, id) WHERE (causal_chain_status = ANY (ARRAY['queued'::text, 'running'::text]));

CREATE INDEX diagnosis_causal_chains_session_idx ON diagnosis_causal_chains USING btree (session_id, version DESC);

CREATE INDEX diagnosis_events_session_idx ON diagnosis_events USING btree (session_id, id);

CREATE INDEX diagnosis_evidence_run_idx ON diagnosis_evidence USING btree (run_id, created_at, id);

CREATE INDEX diagnosis_evidence_session_idx ON diagnosis_evidence USING btree (session_id, created_at, id);

CREATE INDEX diagnosis_messages_session_idx ON diagnosis_messages USING btree (session_id, created_at, id);

CREATE UNIQUE INDEX diagnosis_one_running ON diagnosis_runs USING btree (session_id) WHERE (status = 'running'::text);

CREATE INDEX diagnosis_pending ON diagnosis_runs USING btree (session_id, sequence) WHERE (status = ANY (ARRAY['running'::text, 'queued'::text]));

CREATE INDEX diagnosis_run_events ON diagnosis_events USING btree (run_id, id);

CREATE INDEX diagnosis_runs_session_idx ON diagnosis_runs USING btree (session_id, sequence);

CREATE INDEX diagnosis_session_reports ON diagnosis_reports USING btree (session_id, created_at DESC);

CREATE INDEX diagnosis_sessions_actor_idx ON diagnosis_sessions USING btree (actor_user_id, created_at DESC);

CREATE INDEX diagnosis_sessions_application_idx ON diagnosis_sessions USING btree (application_id) WHERE (application_id IS NOT NULL);

CREATE INDEX diagnosis_sessions_recoverable_idx ON diagnosis_sessions USING btree (status, lease_expires_at, updated_at) WHERE (status = ANY (ARRAY['queued'::text, 'planning'::text, 'collecting'::text, 'analyzing'::text]));

CREATE INDEX diagnosis_sessions_scope_idx ON diagnosis_sessions USING btree (scope_id, created_at DESC);

CREATE INDEX diagnosis_sessions_visible_idx ON diagnosis_sessions USING btree (scope_id, scope_shared, actor_user_id, created_at DESC);

CREATE UNIQUE INDEX engine_capability_terms_lower_unique ON engine_capability_terms USING btree (lower(term));

CREATE INDEX engine_execution_events_order_idx ON engine_execution_events USING btree (execution_id, sequence);

CREATE INDEX engine_execution_evidence_execution_idx ON engine_execution_evidence USING btree (execution_id, created_at, id);

CREATE INDEX engine_execution_run_idx ON engine_executions USING btree (scope_id, split_part(execution_id, ':'::text, 1), split_part(execution_id, ':'::text, 2));

CREATE INDEX engine_execution_tool_calls_provider_idx ON engine_execution_tool_calls USING btree (provider_id);

CREATE INDEX engine_execution_tool_calls_resource_idx ON engine_execution_tool_calls USING btree (resource_id);

CREATE INDEX engine_executions_scope_idx ON engine_executions USING btree (scope_id);

CREATE INDEX engine_scope_bindings_engine_idx ON engine_scope_bindings USING btree (engine_id);

CREATE INDEX engines_scope_idx ON engines USING btree (scope_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX engines_scope_name_unique ON engines USING btree (scope_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX expert_group_members_expert_idx ON expert_group_members USING btree (expert_id);

CREATE INDEX expert_group_versions_group_idx ON expert_group_versions USING btree (group_id, version DESC);

CREATE INDEX expert_group_versions_published_idx ON expert_group_versions USING btree (group_id, version DESC) WHERE (status = 'published'::text);

CREATE INDEX expert_groups_scope_idx ON expert_groups USING btree (scope_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX expert_groups_scope_name_unique ON expert_groups USING btree (scope_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX expert_versions_expert_idx ON expert_versions USING btree (expert_id, version DESC);

CREATE INDEX expert_versions_published_idx ON expert_versions USING btree (expert_id, version DESC) WHERE (status = 'published'::text);

CREATE INDEX experts_scope_idx ON experts USING btree (scope_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX experts_scope_name_unique ON experts USING btree (scope_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX group_members_user_idx ON group_members USING btree (user_id, group_id);

CREATE INDEX groups_scope_idx ON groups USING btree (scope_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX groups_scope_name_unique ON groups USING btree (scope_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX inspection_events_level_created_idx ON inspection_events USING btree (level, created_at DESC);

CREATE INDEX inspection_events_scope_created_idx ON inspection_events USING btree (scope_id, created_at DESC, id DESC);

CREATE INDEX inspection_events_scope_level_cursor_idx ON inspection_events USING btree (scope_id, level, created_at DESC, id DESC);

CREATE INDEX inspection_jobs_claim_idx ON inspection_jobs USING btree (status, available_at) WHERE (status = ANY (ARRAY['queued'::text, 'leased'::text]));

CREATE INDEX inspection_notification_rule_channels_channel_idx ON inspection_notification_rule_channels USING btree (channel_id);

CREATE INDEX inspection_notification_rules_scope_idx ON inspection_notification_rules USING btree (scope_id, priority DESC) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX inspection_notification_rules_scope_name_unique ON inspection_notification_rules USING btree (scope_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX inspection_run_notifications_claim_idx ON inspection_run_notifications USING btree (status, available_at) WHERE (status = ANY (ARRAY['queued'::text, 'leased'::text]));

CREATE INDEX inspection_run_notifications_rule_cursor_idx ON inspection_run_notifications USING btree (rule_id, created_at DESC, id DESC);

CREATE INDEX inspection_run_notifications_scope_created_idx ON inspection_run_notifications USING btree (scope_id, created_at DESC);

CREATE INDEX inspection_run_targets_status_idx ON inspection_run_targets USING btree (run_id, status);

CREATE INDEX inspection_runs_scope_created_idx ON inspection_runs USING btree (scope_id, created_at DESC);

CREATE INDEX inspection_runs_scope_cursor_idx ON inspection_runs USING btree (scope_id, window_start DESC, id DESC);

CREATE INDEX inspection_runs_task_scope_cursor_idx ON inspection_runs USING btree (scope_id, task_id, window_start DESC, id DESC);

CREATE INDEX inspection_runs_task_window_idx ON inspection_runs USING btree (task_id, window_start DESC);

CREATE INDEX inspection_task_targets_application_idx ON inspection_task_targets USING btree (application_id) WHERE (application_id IS NOT NULL);

CREATE UNIQUE INDEX inspection_task_targets_application_unique ON inspection_task_targets USING btree (task_id, application_id) WHERE (application_id IS NOT NULL);

CREATE UNIQUE INDEX inspection_task_targets_resource_unique ON inspection_task_targets USING btree (task_id, resource_id) WHERE (resource_id IS NOT NULL);

CREATE INDEX inspection_task_targets_scope_idx ON inspection_task_targets USING btree (scope_id) WHERE (scope_id IS NOT NULL);

CREATE UNIQUE INDEX inspection_task_targets_scope_unique ON inspection_task_targets USING btree (task_id, scope_id) WHERE (scope_id IS NOT NULL);

CREATE INDEX inspection_tasks_due_idx ON inspection_tasks USING btree (next_run_at, id) WHERE ((status = 'active'::text) AND (deleted_at IS NULL));

CREATE INDEX inspection_tasks_expert_group_idx ON inspection_tasks USING btree (expert_group_id) WHERE ((expert_group_id IS NOT NULL) AND (deleted_at IS NULL));

CREATE INDEX inspection_tasks_expert_idx ON inspection_tasks USING btree (expert_id) WHERE ((expert_id IS NOT NULL) AND (deleted_at IS NULL));

CREATE INDEX inspection_tasks_scope_idx ON inspection_tasks USING btree (scope_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX inspection_tasks_scope_name_unique ON inspection_tasks USING btree (scope_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX knowledge_chunks_embedding_idx ON knowledge_chunks USING hnsw (embedding public.vector_cosine_ops) WITH (m='16', ef_construction='64');

CREATE INDEX knowledge_chunks_generation_idx ON knowledge_chunks USING btree (generation_id, knowledge_base_id, document_id);

CREATE INDEX knowledge_chunks_metadata_idx ON knowledge_chunks USING gin (metadata);

CREATE INDEX knowledge_chunks_orphan_cleanup_idx ON knowledge_chunks USING btree (created_at);

CREATE INDEX knowledge_chunks_terms_idx ON knowledge_chunks USING gin (terms);

CREATE INDEX knowledge_index_jobs_claim_idx ON knowledge_index_jobs USING btree (status, available_at, updated_at) WHERE (status = ANY (ARRAY['queued'::text, 'leased'::text]));

CREATE INDEX mcp_server_snapshots_server_created_idx ON mcp_server_snapshots USING btree (server_resource_id, created_at DESC);

CREATE UNIQUE INDEX notification_channels_scope_name_unique ON notification_channels USING btree (scope_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX project_topology_annotations_project_idx ON project_topology_annotations USING btree (project_id, created_at, id);

CREATE INDEX project_topology_edges_project_idx ON project_topology_edges USING btree (project_id, created_at, id);

CREATE INDEX project_topology_resources_resource_idx ON project_topology_resources USING btree (resource_id);

CREATE INDEX projects_platform_id_idx ON projects USING btree (platform_id) WHERE (deleted_at IS NULL);

CREATE INDEX projects_team_id_idx ON projects USING btree (team_id) WHERE (deleted_at IS NULL);

CREATE INDEX provider_execution_leases_provider_expiry_idx ON provider_execution_leases USING btree (provider_id, expires_at);

CREATE INDEX provider_request_events_provider_time_idx ON provider_request_events USING btree (provider_id, requested_at);

CREATE INDEX provider_scope_bindings_provider_idx ON provider_scope_bindings USING btree (provider_id);

CREATE INDEX providers_scope_idx ON providers USING btree (scope_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX providers_scope_name_unique ON providers USING btree (scope_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX resource_connection_checks_latest_idx ON resource_connection_checks USING btree (resource_id, checked_at DESC, id DESC);

CREATE INDEX resource_relations_source_idx ON resource_relations USING btree (source_resource_id);

CREATE INDEX resource_relations_target_idx ON resource_relations USING btree (target_resource_id);

CREATE INDEX resource_role_bindings_resource_idx ON resource_role_bindings USING btree (resource_id);

CREATE INDEX resource_role_bindings_subject_idx ON resource_role_bindings USING btree (subject_type, subject_id);

CREATE INDEX resource_schemas_kind_idx ON resource_schemas USING btree (kind, version DESC) WHERE (status = 'active'::text);

CREATE INDEX resources_agent_ref_idx ON resources USING btree (agent_ref) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX resources_external_identity_unique ON resources USING btree (scope_id, kind, external_uid, source_resource_id) WHERE ((deleted_at IS NULL) AND (external_uid <> ''::text) AND (source_resource_id <> ''::text));

CREATE INDEX resources_kind_idx ON resources USING btree (kind) WHERE (deleted_at IS NULL);

CREATE INDEX resources_labels_idx ON resources USING gin (labels) WHERE (deleted_at IS NULL);

CREATE INDEX resources_scope_idx ON resources USING btree (scope_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX resources_scope_name_unique ON resources USING btree (scope_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX resources_form_idx ON resources USING btree (form) WHERE (deleted_at IS NULL);

CREATE INDEX role_bindings_scope_idx ON role_bindings USING btree (scope_id);

CREATE INDEX role_bindings_subject_idx ON role_bindings USING btree (subject_type, subject_id);

CREATE INDEX scopes_parent_scope_id_idx ON scopes USING btree (parent_scope_id) WHERE (deleted_at IS NULL);

CREATE INDEX scopes_tenant_type_idx ON scopes USING btree (tenant_id, scope_type) WHERE (deleted_at IS NULL);

CREATE INDEX sessions_access_lookup_idx ON sessions USING btree (access_token_hash) WHERE (revoked_at IS NULL);

CREATE INDEX sessions_refresh_lookup_idx ON sessions USING btree (refresh_token_hash) WHERE (revoked_at IS NULL);

CREATE INDEX sessions_user_id_idx ON sessions USING btree (user_id, created_at DESC);

CREATE INDEX skill_versions_effective_idx ON skill_versions USING btree (skill_id, ((status = 'published'::text)) DESC, version DESC) WHERE (deleted_at IS NULL);

CREATE INDEX skill_versions_skill_idx ON skill_versions USING btree (skill_id, version DESC);

CREATE INDEX skills_scope_idx ON skills USING btree (scope_id) WHERE (deleted_at IS NULL);

CREATE INDEX task_queue_available_idx ON task_queue USING btree (kind, available_at, task_id);

CREATE INDEX teams_platform_id_idx ON teams USING btree (platform_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX users_email_unique ON users USING btree (lower(email)) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX users_phone_unique ON users USING btree (phone) WHERE ((deleted_at IS NULL) AND (phone IS NOT NULL) AND (phone <> ''::text));

CREATE TRIGGER ai_workflow_runs_updated_at BEFORE UPDATE ON ai_workflow_runs FOR EACH ROW EXECUTE FUNCTION ai_workflow_runs_touch();

CREATE TRIGGER application_dependencies_validate_target BEFORE INSERT OR UPDATE OF application_id, target_resource_id ON application_dependencies FOR EACH ROW EXECUTE FUNCTION validate_application_target();

CREATE TRIGGER application_instances_validate_runtime BEFORE INSERT OR UPDATE OF application_id, target_resource_id, selector ON application_instances FOR EACH ROW EXECUTE FUNCTION validate_application_runtime();

CREATE TRIGGER application_instances_validate_target BEFORE INSERT OR UPDATE OF application_id, target_resource_id ON application_instances FOR EACH ROW EXECUTE FUNCTION validate_application_target();

CREATE TRIGGER audit_events_append_only BEFORE DELETE OR UPDATE ON audit_events FOR EACH ROW EXECUTE FUNCTION protect_audit_rows();

CREATE TRIGGER audit_retention_runs_append_only BEFORE DELETE OR UPDATE ON audit_retention_runs FOR EACH ROW EXECUTE FUNCTION protect_audit_rows();

CREATE TRIGGER capability_bindings_validate BEFORE INSERT OR UPDATE ON diagnosis_messages FOR EACH ROW EXECUTE FUNCTION validate_capability_references();

CREATE TRIGGER capability_bindings_validate BEFORE INSERT OR UPDATE ON expert_group_members FOR EACH ROW EXECUTE FUNCTION validate_capability_references();

CREATE TRIGGER capability_bindings_validate BEFORE INSERT OR UPDATE ON expert_group_versions FOR EACH ROW EXECUTE FUNCTION validate_capability_references();

CREATE TRIGGER capability_bindings_validate BEFORE INSERT OR UPDATE ON expert_versions FOR EACH ROW EXECUTE FUNCTION validate_capability_references();

CREATE TRIGGER capability_bindings_validate BEFORE INSERT OR UPDATE ON inspection_tasks FOR EACH ROW EXECUTE FUNCTION validate_capability_references();

CREATE TRIGGER capability_bindings_validate BEFORE INSERT OR UPDATE ON resources FOR EACH ROW EXECUTE FUNCTION validate_capability_references();

CREATE TRIGGER capability_bindings_validate BEFORE INSERT OR UPDATE ON skill_scope_defaults FOR EACH ROW EXECUTE FUNCTION validate_capability_references();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON capability_uses FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON diagnosis_messages FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON expert_group_members FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON expert_group_versions FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON expert_groups FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON expert_versions FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON experts FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON inspection_runs FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON inspection_tasks FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON resources FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON skill_files FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON skill_scope_defaults FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON skill_versions FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER capability_lock BEFORE INSERT OR DELETE OR UPDATE ON skills FOR EACH STATEMENT EXECUTE FUNCTION lock_capability_catalog();

CREATE TRIGGER engine_scope_bindings_validate BEFORE INSERT OR UPDATE OF scope_id, engine_id ON engine_scope_bindings FOR EACH ROW EXECUTE FUNCTION validate_engine_scope_binding();

CREATE TRIGGER expert_group_members_immutable BEFORE INSERT OR DELETE OR UPDATE ON expert_group_members FOR EACH ROW EXECUTE FUNCTION validate_expert_group_member();

CREATE TRIGGER expert_group_versions_delete_guard BEFORE UPDATE ON expert_group_versions FOR EACH ROW EXECUTE FUNCTION guard_capability_delete('expert_group', 'group_id');

CREATE TRIGGER expert_group_versions_immutable BEFORE UPDATE ON expert_group_versions FOR EACH ROW EXECUTE FUNCTION prevent_expert_group_version_changes();

CREATE TRIGGER expert_groups_delete_guard BEFORE UPDATE ON expert_groups FOR EACH ROW EXECUTE FUNCTION guard_capability_delete('expert_group');

CREATE TRIGGER expert_versions_delete_guard BEFORE UPDATE ON expert_versions FOR EACH ROW EXECUTE FUNCTION guard_capability_delete('expert', 'expert_id');

CREATE TRIGGER expert_versions_immutable BEFORE UPDATE ON expert_versions FOR EACH ROW EXECUTE FUNCTION prevent_expert_version_changes();

CREATE TRIGGER experts_delete_guard BEFORE UPDATE ON experts FOR EACH ROW EXECUTE FUNCTION guard_capability_delete('expert');

CREATE TRIGGER group_members_authorization_revision AFTER INSERT OR DELETE OR UPDATE ON group_members FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER groups_authorization_revision_update AFTER UPDATE ON groups FOR EACH ROW WHEN (((old.status IS DISTINCT FROM new.status) OR (old.deleted_at IS DISTINCT FROM new.deleted_at))) EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER groups_authorization_revision_write AFTER INSERT OR DELETE ON groups FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER inspection_run_bindings_validate BEFORE INSERT ON inspection_runs FOR EACH ROW EXECUTE FUNCTION validate_capability_references();

CREATE TRIGGER notification_channel_reference_guard BEFORE UPDATE OF status ON notification_channels FOR EACH ROW EXECUTE FUNCTION prevent_disabling_referenced_notification_channel();

CREATE TRIGGER observation_diagnosis AFTER INSERT OR DELETE OR UPDATE OF status, title, scope_shared, started_at, completed_at ON diagnosis_sessions FOR EACH ROW EXECUTE FUNCTION notify_observation('list');

CREATE TRIGGER observation_event AFTER INSERT OR UPDATE ON engine_execution_events FOR EACH ROW EXECUTE FUNCTION notify_observation('steps');

CREATE TRIGGER observation_inspection AFTER INSERT OR DELETE OR UPDATE OF status, execution_ids, started_at, completed_at ON inspection_runs FOR EACH ROW EXECUTE FUNCTION notify_observation('list');

CREATE TRIGGER observation_model AFTER INSERT ON engine_execution_events FOR EACH ROW WHEN (((new.type = 'model.started'::text) AND ((new.payload ->> 'iteration'::text) = '1'::text))) EXECUTE FUNCTION notify_observation('list');

CREATE TRIGGER observation_workflow AFTER INSERT OR DELETE OR UPDATE OF status, completed_at ON ai_workflow_runs FOR EACH ROW EXECUTE FUNCTION notify_observation('list');

CREATE TRIGGER platforms_validate_scope BEFORE INSERT OR UPDATE OF scope_id ON platforms FOR EACH ROW EXECUTE FUNCTION validate_organization_scope();

CREATE TRIGGER projects_validate_scope BEFORE INSERT OR UPDATE OF scope_id, platform_id, team_id ON projects FOR EACH ROW EXECUTE FUNCTION validate_organization_scope();

CREATE TRIGGER provider_scope_bindings_validate BEFORE INSERT OR UPDATE OF scope_id, provider_id ON provider_scope_bindings FOR EACH ROW EXECUTE FUNCTION validate_provider_scope_binding();

CREATE TRIGGER resource_relations_validate BEFORE INSERT OR UPDATE OF source_resource_id, target_resource_id ON resource_relations FOR EACH ROW EXECUTE FUNCTION validate_resource_relation();

CREATE TRIGGER resource_role_bindings_authorization_revision AFTER INSERT OR DELETE OR UPDATE ON resource_role_bindings FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER resource_role_bindings_validate BEFORE INSERT OR UPDATE OF subject_type, subject_id ON resource_role_bindings FOR EACH ROW EXECUTE FUNCTION validate_resource_role_binding();

CREATE TRIGGER resource_role_permissions_authorization_revision AFTER INSERT OR DELETE OR UPDATE ON resource_role_permissions FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER resource_roles_authorization_revision AFTER INSERT OR DELETE OR UPDATE ON resource_roles FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER resources_authorization_revision_delete AFTER DELETE ON resources FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER resources_authorization_revision_update AFTER UPDATE ON resources FOR EACH ROW WHEN (((old.scope_id IS DISTINCT FROM new.scope_id) OR (old.deleted_at IS DISTINCT FROM new.deleted_at))) EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER resources_knowledge_source_metadata BEFORE INSERT OR UPDATE OF kind, config ON resources FOR EACH ROW EXECUTE FUNCTION set_knowledge_source_metadata();

CREATE TRIGGER resources_validate_scope_move BEFORE UPDATE OF scope_id ON resources FOR EACH ROW EXECUTE FUNCTION validate_resource_scope_move();

CREATE TRIGGER role_bindings_authorization_revision AFTER INSERT OR DELETE OR UPDATE ON role_bindings FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER role_bindings_validate BEFORE INSERT OR UPDATE OF subject_id, role_id, scope_id ON role_bindings FOR EACH ROW EXECUTE FUNCTION validate_role_binding();

CREATE TRIGGER role_permissions_authorization_revision AFTER INSERT OR DELETE OR UPDATE ON role_permissions FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER roles_authorization_revision AFTER INSERT OR DELETE OR UPDATE ON roles FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER scope_defaults_validate BEFORE INSERT OR UPDATE OF scope_id, resource_id ON scope_defaults FOR EACH ROW EXECUTE FUNCTION validate_scope_default();

CREATE TRIGGER scopes_authorization_revision_update AFTER UPDATE ON scopes
FOR EACH ROW WHEN (ROW(OLD.parent_scope_id,OLD.status,OLD.deleted_at) IS DISTINCT FROM ROW(NEW.parent_scope_id,NEW.status,NEW.deleted_at))
EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER scopes_authorization_revision_write AFTER INSERT OR DELETE ON scopes FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER scopes_validate_parent BEFORE INSERT OR UPDATE OF tenant_id, scope_type, parent_scope_id ON scopes FOR EACH ROW EXECUTE FUNCTION validate_scope_parent();

CREATE TRIGGER skill_files_validate BEFORE INSERT OR DELETE OR UPDATE ON skill_files FOR EACH ROW EXECUTE FUNCTION validate_skill_file();

CREATE TRIGGER skill_scope_defaults_validate BEFORE INSERT OR UPDATE ON skill_scope_defaults FOR EACH ROW EXECUTE FUNCTION validate_skill_scope_default();

CREATE TRIGGER skill_versions_delete_guard BEFORE UPDATE ON skill_versions FOR EACH ROW EXECUTE FUNCTION guard_capability_delete('skill', 'skill_id');

CREATE TRIGGER skill_versions_validate BEFORE INSERT OR UPDATE ON skill_versions FOR EACH ROW EXECUTE FUNCTION validate_skill_version();

CREATE TRIGGER skills_delete_guard BEFORE UPDATE ON skills FOR EACH ROW EXECUTE FUNCTION guard_capability_delete('skill');

CREATE TRIGGER teams_validate_scope BEFORE INSERT OR UPDATE OF scope_id, platform_id ON teams FOR EACH ROW EXECUTE FUNCTION validate_organization_scope();

CREATE TRIGGER users_authorization_revision_update AFTER UPDATE ON users FOR EACH ROW WHEN (((old.status IS DISTINCT FROM new.status) OR (old.deleted_at IS DISTINCT FROM new.deleted_at))) EXECUTE FUNCTION bump_authorization_revision();

CREATE TRIGGER users_authorization_revision_write AFTER INSERT OR DELETE ON users FOR EACH ROW EXECUTE FUNCTION bump_authorization_revision();

ALTER TABLE ONLY ai_workflow_runs
    ADD CONSTRAINT ai_workflow_runs_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY ai_workflow_runs
    ADD CONSTRAINT ai_workflow_runs_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id) ON DELETE CASCADE;

ALTER TABLE ONLY ai_workflow_runs
    ADD CONSTRAINT ai_workflow_runs_workflow_resource_id_fkey FOREIGN KEY (workflow_resource_id) REFERENCES resources(id) ON DELETE CASCADE;

ALTER TABLE ONLY application_dependencies
    ADD CONSTRAINT application_dependencies_application_id_fkey FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE;

ALTER TABLE ONLY application_dependencies
    ADD CONSTRAINT application_dependencies_target_resource_id_fkey FOREIGN KEY (target_resource_id) REFERENCES resources(id);

ALTER TABLE ONLY application_instances
    ADD CONSTRAINT application_instances_application_id_fkey FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE;

ALTER TABLE ONLY application_instances
    ADD CONSTRAINT application_instances_target_resource_id_fkey FOREIGN KEY (target_resource_id) REFERENCES resources(id);

ALTER TABLE ONLY application_relations
    ADD CONSTRAINT application_relations_application_id_fkey FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE;

ALTER TABLE ONLY application_relations
    ADD CONSTRAINT application_relations_target_application_id_fkey FOREIGN KEY (target_application_id) REFERENCES applications(id) ON DELETE CASCADE;

ALTER TABLE ONLY applications
    ADD CONSTRAINT applications_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY applications
    ADD CONSTRAINT applications_project_id_fkey FOREIGN KEY (project_id) REFERENCES projects(id);

ALTER TABLE ONLY applications
    ADD CONSTRAINT applications_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY audit_events
    ADD CONSTRAINT audit_events_actor_user_id_fkey FOREIGN KEY (actor_user_id) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY audit_events
    ADD CONSTRAINT audit_events_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id) ON DELETE SET NULL;

ALTER TABLE ONLY builtin_skill_catalog
    ADD CONSTRAINT builtin_skill_catalog_skill_id_fkey FOREIGN KEY (skill_id) REFERENCES skills(id) ON DELETE CASCADE;

ALTER TABLE ONLY builtin_skill_catalog
    ADD CONSTRAINT builtin_skill_catalog_version_id_fkey FOREIGN KEY (version_id) REFERENCES skill_versions(id) ON DELETE CASCADE;

ALTER TABLE ONLY diagnosis_causal_chains
    ADD CONSTRAINT diagnosis_causal_chains_run_id_fkey FOREIGN KEY (run_id) REFERENCES diagnosis_runs(id) ON DELETE CASCADE;

ALTER TABLE ONLY diagnosis_causal_chains
    ADD CONSTRAINT diagnosis_causal_chains_session_id_fkey FOREIGN KEY (session_id) REFERENCES diagnosis_sessions(id) ON DELETE CASCADE;

ALTER TABLE ONLY diagnosis_events
    ADD CONSTRAINT diagnosis_events_run_id_fkey FOREIGN KEY (run_id) REFERENCES diagnosis_runs(id) ON DELETE CASCADE;

ALTER TABLE ONLY diagnosis_events
    ADD CONSTRAINT diagnosis_events_session_id_fkey FOREIGN KEY (session_id) REFERENCES diagnosis_sessions(id) ON DELETE CASCADE;

ALTER TABLE ONLY diagnosis_evidence
    ADD CONSTRAINT diagnosis_evidence_run_id_fkey FOREIGN KEY (run_id) REFERENCES diagnosis_runs(id) ON DELETE SET NULL;

ALTER TABLE ONLY diagnosis_evidence
    ADD CONSTRAINT diagnosis_evidence_session_id_fkey FOREIGN KEY (session_id) REFERENCES diagnosis_sessions(id) ON DELETE CASCADE;

ALTER TABLE ONLY diagnosis_evidence
    ADD CONSTRAINT diagnosis_evidence_source_resource_id_fkey FOREIGN KEY (source_resource_id) REFERENCES resources(id) ON DELETE RESTRICT;

ALTER TABLE ONLY diagnosis_evidence
    ADD CONSTRAINT diagnosis_evidence_target_resource_id_fkey FOREIGN KEY (target_resource_id) REFERENCES resources(id) ON DELETE RESTRICT;

ALTER TABLE ONLY diagnosis_messages
    ADD CONSTRAINT diagnosis_messages_session_id_fkey FOREIGN KEY (session_id) REFERENCES diagnosis_sessions(id) ON DELETE CASCADE;

ALTER TABLE ONLY diagnosis_reports
    ADD CONSTRAINT diagnosis_reports_run_id_fkey FOREIGN KEY (run_id) REFERENCES diagnosis_runs(id) ON DELETE CASCADE;

ALTER TABLE ONLY diagnosis_reports
    ADD CONSTRAINT diagnosis_reports_session_id_fkey FOREIGN KEY (session_id) REFERENCES diagnosis_sessions(id) ON DELETE CASCADE;

ALTER TABLE ONLY diagnosis_runs
    ADD CONSTRAINT diagnosis_runs_answer_message_id_fkey FOREIGN KEY (answer_message_id) REFERENCES diagnosis_messages(id) ON DELETE SET NULL;

ALTER TABLE ONLY diagnosis_runs
    ADD CONSTRAINT diagnosis_runs_question_message_id_fkey FOREIGN KEY (question_message_id) REFERENCES diagnosis_messages(id) ON DELETE SET NULL;

ALTER TABLE ONLY diagnosis_runs
    ADD CONSTRAINT diagnosis_runs_session_id_fkey FOREIGN KEY (session_id) REFERENCES diagnosis_sessions(id) ON DELETE CASCADE;

ALTER TABLE ONLY diagnosis_sessions
    ADD CONSTRAINT diagnosis_sessions_actor_user_id_fkey FOREIGN KEY (actor_user_id) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY diagnosis_sessions
    ADD CONSTRAINT diagnosis_sessions_application_id_fkey FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE SET NULL;

ALTER TABLE ONLY diagnosis_sessions
    ADD CONSTRAINT diagnosis_sessions_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES providers(id) ON DELETE SET NULL;

ALTER TABLE ONLY diagnosis_sessions
    ADD CONSTRAINT diagnosis_sessions_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id) ON DELETE RESTRICT;

ALTER TABLE ONLY diagnosis_targets
    ADD CONSTRAINT diagnosis_targets_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES resources(id) ON DELETE RESTRICT;

ALTER TABLE ONLY diagnosis_targets
    ADD CONSTRAINT diagnosis_targets_session_id_fkey FOREIGN KEY (session_id) REFERENCES diagnosis_sessions(id) ON DELETE CASCADE;

ALTER TABLE ONLY engine_capability_terms
    ADD CONSTRAINT engine_capability_terms_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY engine_execution_evidence
    ADD CONSTRAINT engine_execution_evidence_execution_id_fkey FOREIGN KEY (execution_id) REFERENCES engine_executions(execution_id) ON DELETE CASCADE;

ALTER TABLE ONLY engine_execution_evidence
    ADD CONSTRAINT engine_execution_evidence_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES resources(id) ON DELETE CASCADE;

ALTER TABLE ONLY engine_execution_models
    ADD CONSTRAINT engine_execution_models_execution_id_fkey FOREIGN KEY (execution_id) REFERENCES engine_executions(execution_id) ON DELETE CASCADE;

ALTER TABLE ONLY engine_scope_bindings
    ADD CONSTRAINT engine_scope_bindings_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY engine_scope_bindings
    ADD CONSTRAINT engine_scope_bindings_engine_id_fkey FOREIGN KEY (engine_id) REFERENCES engines(id) ON DELETE CASCADE;

ALTER TABLE ONLY engine_scope_bindings
    ADD CONSTRAINT engine_scope_bindings_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id) ON DELETE CASCADE;

ALTER TABLE ONLY engine_scope_bindings
    ADD CONSTRAINT engine_scope_bindings_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY engines
    ADD CONSTRAINT engines_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY engines
    ADD CONSTRAINT engines_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id) ON DELETE CASCADE;

ALTER TABLE ONLY engines
    ADD CONSTRAINT engines_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY expert_group_members
    ADD CONSTRAINT expert_group_members_expert_id_fkey FOREIGN KEY (expert_id) REFERENCES experts(id) ON DELETE RESTRICT;

ALTER TABLE ONLY expert_group_members
    ADD CONSTRAINT expert_group_members_expert_version_id_fkey FOREIGN KEY (expert_version_id) REFERENCES expert_versions(id) ON DELETE RESTRICT;

ALTER TABLE ONLY expert_group_members
    ADD CONSTRAINT expert_group_members_group_version_id_fkey FOREIGN KEY (group_version_id) REFERENCES expert_group_versions(id) ON DELETE CASCADE;

ALTER TABLE ONLY expert_group_versions
    ADD CONSTRAINT expert_group_versions_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY expert_group_versions
    ADD CONSTRAINT expert_group_versions_group_id_fkey FOREIGN KEY (group_id) REFERENCES expert_groups(id) ON DELETE RESTRICT;

ALTER TABLE ONLY expert_group_versions
    ADD CONSTRAINT expert_group_versions_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY expert_groups
    ADD CONSTRAINT expert_groups_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY expert_groups
    ADD CONSTRAINT expert_groups_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY expert_groups
    ADD CONSTRAINT expert_groups_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY expert_versions
    ADD CONSTRAINT expert_versions_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY expert_versions
    ADD CONSTRAINT expert_versions_expert_id_fkey FOREIGN KEY (expert_id) REFERENCES experts(id) ON DELETE RESTRICT;

ALTER TABLE ONLY expert_versions
    ADD CONSTRAINT expert_versions_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY experts
    ADD CONSTRAINT experts_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY experts
    ADD CONSTRAINT experts_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY experts
    ADD CONSTRAINT experts_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY group_members
    ADD CONSTRAINT group_members_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY group_members
    ADD CONSTRAINT group_members_group_id_fkey FOREIGN KEY (group_id) REFERENCES groups(id) ON DELETE CASCADE;

ALTER TABLE ONLY group_members
    ADD CONSTRAINT group_members_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY groups
    ADD CONSTRAINT groups_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY groups
    ADD CONSTRAINT groups_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY groups
    ADD CONSTRAINT groups_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY inspection_batch_reports
    ADD CONSTRAINT inspection_batch_reports_run_id_fkey FOREIGN KEY (run_id) REFERENCES inspection_runs(id) ON DELETE CASCADE;

ALTER TABLE ONLY inspection_events
    ADD CONSTRAINT inspection_events_run_id_fkey FOREIGN KEY (run_id) REFERENCES inspection_runs(id) ON DELETE CASCADE;

ALTER TABLE ONLY inspection_events
    ADD CONSTRAINT inspection_events_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY inspection_events
    ADD CONSTRAINT inspection_events_task_id_fkey FOREIGN KEY (task_id) REFERENCES inspection_tasks(id) ON DELETE RESTRICT;

ALTER TABLE ONLY inspection_jobs
    ADD CONSTRAINT inspection_jobs_run_id_fkey FOREIGN KEY (run_id) REFERENCES inspection_runs(id) ON DELETE CASCADE;

ALTER TABLE ONLY inspection_notification_rule_channels
    ADD CONSTRAINT inspection_notification_rule_channels_channel_id_fkey FOREIGN KEY (channel_id) REFERENCES notification_channels(id) ON DELETE RESTRICT;

ALTER TABLE ONLY inspection_notification_rule_channels
    ADD CONSTRAINT inspection_notification_rule_channels_rule_id_fkey FOREIGN KEY (rule_id) REFERENCES inspection_notification_rules(id) ON DELETE CASCADE;

ALTER TABLE ONLY inspection_notification_rules
    ADD CONSTRAINT inspection_notification_rules_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY inspection_notification_rules
    ADD CONSTRAINT inspection_notification_rules_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY inspection_notification_rules
    ADD CONSTRAINT inspection_notification_rules_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY inspection_run_notifications
    ADD CONSTRAINT inspection_run_notifications_channel_id_fkey FOREIGN KEY (channel_id) REFERENCES notification_channels(id) ON DELETE RESTRICT;

ALTER TABLE ONLY inspection_run_notifications
    ADD CONSTRAINT inspection_run_notifications_rule_id_fkey FOREIGN KEY (rule_id) REFERENCES inspection_notification_rules(id) ON DELETE SET NULL;

ALTER TABLE ONLY inspection_run_notifications
    ADD CONSTRAINT inspection_run_notifications_run_id_fkey FOREIGN KEY (run_id) REFERENCES inspection_runs(id) ON DELETE CASCADE;

ALTER TABLE ONLY inspection_run_notifications
    ADD CONSTRAINT inspection_run_notifications_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY inspection_run_targets
    ADD CONSTRAINT inspection_run_targets_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES resources(id) ON DELETE RESTRICT;

ALTER TABLE ONLY inspection_run_targets
    ADD CONSTRAINT inspection_run_targets_run_id_fkey FOREIGN KEY (run_id) REFERENCES inspection_runs(id) ON DELETE CASCADE;

ALTER TABLE ONLY inspection_runs
    ADD CONSTRAINT inspection_runs_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY inspection_runs
    ADD CONSTRAINT inspection_runs_task_id_fkey FOREIGN KEY (task_id) REFERENCES inspection_tasks(id) ON DELETE RESTRICT;

ALTER TABLE ONLY inspection_task_targets
    ADD CONSTRAINT inspection_task_targets_application_id_fkey FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE RESTRICT;

ALTER TABLE ONLY inspection_task_targets
    ADD CONSTRAINT inspection_task_targets_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES resources(id) ON DELETE RESTRICT;

ALTER TABLE ONLY inspection_task_targets
    ADD CONSTRAINT inspection_task_targets_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id) ON DELETE RESTRICT;

ALTER TABLE ONLY inspection_task_targets
    ADD CONSTRAINT inspection_task_targets_task_id_fkey FOREIGN KEY (task_id) REFERENCES inspection_tasks(id) ON DELETE CASCADE;

ALTER TABLE ONLY inspection_tasks
    ADD CONSTRAINT inspection_tasks_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY inspection_tasks
    ADD CONSTRAINT inspection_tasks_expert_group_id_fkey FOREIGN KEY (expert_group_id) REFERENCES expert_groups(id) ON DELETE SET NULL;

ALTER TABLE ONLY inspection_tasks
    ADD CONSTRAINT inspection_tasks_expert_group_version_id_fkey FOREIGN KEY (expert_group_version_id) REFERENCES expert_group_versions(id) ON DELETE RESTRICT;

ALTER TABLE ONLY inspection_tasks
    ADD CONSTRAINT inspection_tasks_expert_id_fkey FOREIGN KEY (expert_id) REFERENCES experts(id) ON DELETE SET NULL;

ALTER TABLE ONLY inspection_tasks
    ADD CONSTRAINT inspection_tasks_expert_version_id_fkey FOREIGN KEY (expert_version_id) REFERENCES expert_versions(id) ON DELETE RESTRICT;

ALTER TABLE ONLY inspection_tasks
    ADD CONSTRAINT inspection_tasks_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY inspection_tasks
    ADD CONSTRAINT inspection_tasks_skill_id_fkey FOREIGN KEY (skill_id) REFERENCES skills(id) ON DELETE SET NULL;

ALTER TABLE ONLY inspection_tasks
    ADD CONSTRAINT inspection_tasks_skill_version_id_fkey FOREIGN KEY (skill_version_id) REFERENCES skill_versions(id) ON DELETE RESTRICT;

ALTER TABLE ONLY inspection_tasks
    ADD CONSTRAINT inspection_tasks_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY knowledge_chunks
    ADD CONSTRAINT knowledge_chunks_knowledge_base_id_fkey FOREIGN KEY (knowledge_base_id) REFERENCES resources(id) ON DELETE CASCADE;

ALTER TABLE ONLY knowledge_index_jobs
    ADD CONSTRAINT knowledge_index_jobs_knowledge_base_id_fkey FOREIGN KEY (knowledge_base_id) REFERENCES resources(id) ON DELETE CASCADE;

ALTER TABLE ONLY knowledge_indexes
    ADD CONSTRAINT knowledge_indexes_knowledge_base_id_fkey FOREIGN KEY (knowledge_base_id) REFERENCES resources(id) ON DELETE CASCADE;

ALTER TABLE ONLY knowledge_indexes
    ADD CONSTRAINT knowledge_indexes_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES providers(id) ON DELETE RESTRICT;

ALTER TABLE ONLY mcp_server_snapshots
    ADD CONSTRAINT mcp_server_snapshots_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY mcp_server_snapshots
    ADD CONSTRAINT mcp_server_snapshots_server_resource_id_fkey FOREIGN KEY (server_resource_id) REFERENCES resources(id) ON DELETE RESTRICT;

ALTER TABLE ONLY notification_channel_test_limits
    ADD CONSTRAINT notification_channel_test_limits_channel_id_scope_id_fkey FOREIGN KEY (channel_id, scope_id) REFERENCES notification_channels(id, scope_id) ON DELETE CASCADE;

ALTER TABLE ONLY notification_channel_test_limits
    ADD CONSTRAINT notification_channel_test_limits_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY notification_channel_versions
    ADD CONSTRAINT notification_channel_versions_channel_id_scope_id_fkey FOREIGN KEY (channel_id, scope_id) REFERENCES notification_channels(id, scope_id) ON DELETE RESTRICT;

ALTER TABLE ONLY notification_channel_versions
    ADD CONSTRAINT notification_channel_versions_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY notification_channels
    ADD CONSTRAINT notification_channels_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY notification_channels
    ADD CONSTRAINT notification_channels_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY notification_channels
    ADD CONSTRAINT notification_channels_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY platforms
    ADD CONSTRAINT platforms_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY platforms
    ADD CONSTRAINT platforms_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY platforms
    ADD CONSTRAINT platforms_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY project_topology_annotations
    ADD CONSTRAINT project_topology_annotations_project_id_fkey FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY project_topology_edges
    ADD CONSTRAINT project_topology_edges_project_id_fkey FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY project_topology_positions
    ADD CONSTRAINT project_topology_positions_project_id_fkey FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY project_topology_resources
    ADD CONSTRAINT project_topology_resources_project_id_fkey FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY project_topology_resources
    ADD CONSTRAINT project_topology_resources_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES resources(id) ON DELETE CASCADE;

ALTER TABLE ONLY projects
    ADD CONSTRAINT projects_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY projects
    ADD CONSTRAINT projects_platform_id_fkey FOREIGN KEY (platform_id) REFERENCES platforms(id);

ALTER TABLE ONLY projects
    ADD CONSTRAINT projects_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY projects
    ADD CONSTRAINT projects_team_id_fkey FOREIGN KEY (team_id) REFERENCES teams(id);

ALTER TABLE ONLY projects
    ADD CONSTRAINT projects_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY provider_execution_leases
    ADD CONSTRAINT provider_execution_leases_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES providers(id) ON DELETE CASCADE;

ALTER TABLE ONLY provider_request_events
    ADD CONSTRAINT provider_request_events_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES providers(id) ON DELETE CASCADE;

ALTER TABLE ONLY provider_scope_bindings
    ADD CONSTRAINT provider_scope_bindings_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY provider_scope_bindings
    ADD CONSTRAINT provider_scope_bindings_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES providers(id) ON DELETE CASCADE;

ALTER TABLE ONLY provider_scope_bindings
    ADD CONSTRAINT provider_scope_bindings_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id) ON DELETE CASCADE;

ALTER TABLE ONLY provider_scope_bindings
    ADD CONSTRAINT provider_scope_bindings_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY providers
    ADD CONSTRAINT providers_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY providers
    ADD CONSTRAINT providers_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY providers
    ADD CONSTRAINT providers_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY repository_bundles
    ADD CONSTRAINT repository_bundles_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES resources(id) ON DELETE CASCADE;

ALTER TABLE ONLY resource_connection_checks
    ADD CONSTRAINT resource_connection_checks_checked_by_fkey FOREIGN KEY (checked_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY resource_connection_checks
    ADD CONSTRAINT resource_connection_checks_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES resources(id) ON DELETE CASCADE;

ALTER TABLE ONLY resource_relations
    ADD CONSTRAINT resource_relations_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY resource_relations
    ADD CONSTRAINT resource_relations_source_resource_id_fkey FOREIGN KEY (source_resource_id) REFERENCES resources(id) ON DELETE CASCADE;

ALTER TABLE ONLY resource_relations
    ADD CONSTRAINT resource_relations_target_resource_id_fkey FOREIGN KEY (target_resource_id) REFERENCES resources(id) ON DELETE CASCADE;

ALTER TABLE ONLY resource_role_bindings
    ADD CONSTRAINT resource_role_bindings_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY resource_role_bindings
    ADD CONSTRAINT resource_role_bindings_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES resources(id) ON DELETE CASCADE;

ALTER TABLE ONLY resource_role_bindings
    ADD CONSTRAINT resource_role_bindings_role_id_fkey FOREIGN KEY (role_id) REFERENCES resource_roles(id) ON DELETE CASCADE;

ALTER TABLE ONLY resource_role_permissions
    ADD CONSTRAINT resource_role_permissions_role_id_fkey FOREIGN KEY (role_id) REFERENCES resource_roles(id) ON DELETE CASCADE;

ALTER TABLE ONLY resources
    ADD CONSTRAINT resources_agent_ref_fkey FOREIGN KEY (agent_ref) REFERENCES resources(id) ON DELETE RESTRICT;

ALTER TABLE ONLY resources
    ADD CONSTRAINT resources_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY resources
    ADD CONSTRAINT resources_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY resources
    ADD CONSTRAINT resources_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY role_bindings
    ADD CONSTRAINT role_bindings_role_id_fkey FOREIGN KEY (role_id) REFERENCES roles(id);

ALTER TABLE ONLY role_bindings
    ADD CONSTRAINT role_bindings_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY role_permissions
    ADD CONSTRAINT role_permissions_role_id_fkey FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE CASCADE;

ALTER TABLE ONLY scope_defaults
    ADD CONSTRAINT scope_defaults_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES resources(id) ON DELETE RESTRICT;

ALTER TABLE ONLY scope_defaults
    ADD CONSTRAINT scope_defaults_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id) ON DELETE CASCADE;

ALTER TABLE ONLY scopes
    ADD CONSTRAINT scopes_parent_scope_id_fkey FOREIGN KEY (parent_scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY sessions
    ADD CONSTRAINT sessions_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id);

ALTER TABLE ONLY skill_files
    ADD CONSTRAINT skill_files_version_fkey FOREIGN KEY (version_id) REFERENCES skill_versions(id) ON DELETE RESTRICT;

ALTER TABLE ONLY skill_scope_defaults
    ADD CONSTRAINT skill_scope_defaults_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY skill_scope_defaults
    ADD CONSTRAINT skill_scope_defaults_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id) ON DELETE CASCADE;

ALTER TABLE ONLY skill_scope_defaults
    ADD CONSTRAINT skill_scope_defaults_skill_id_fkey FOREIGN KEY (skill_id) REFERENCES skills(id) ON DELETE RESTRICT;

ALTER TABLE ONLY skill_scope_defaults
    ADD CONSTRAINT skill_scope_defaults_skill_version_id_fkey FOREIGN KEY (skill_version_id) REFERENCES skill_versions(id) ON DELETE RESTRICT;

ALTER TABLE ONLY skill_scope_defaults
    ADD CONSTRAINT skill_scope_defaults_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY skill_versions
    ADD CONSTRAINT skill_versions_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY skill_versions
    ADD CONSTRAINT skill_versions_published_by_fkey FOREIGN KEY (published_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY skill_versions
    ADD CONSTRAINT skill_versions_skill_id_fkey FOREIGN KEY (skill_id) REFERENCES skills(id) ON DELETE RESTRICT;

ALTER TABLE ONLY skill_versions
    ADD CONSTRAINT skill_versions_source_version_id_fkey FOREIGN KEY (source_version_id) REFERENCES skill_versions(id) ON DELETE RESTRICT;

ALTER TABLE ONLY skill_versions
    ADD CONSTRAINT skill_versions_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY skills
    ADD CONSTRAINT skills_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY skills
    ADD CONSTRAINT skills_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY skills
    ADD CONSTRAINT skills_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY teams
    ADD CONSTRAINT teams_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY teams
    ADD CONSTRAINT teams_platform_id_fkey FOREIGN KEY (platform_id) REFERENCES platforms(id);

ALTER TABLE ONLY teams
    ADD CONSTRAINT teams_scope_id_fkey FOREIGN KEY (scope_id) REFERENCES scopes(id);

ALTER TABLE ONLY teams
    ADD CONSTRAINT teams_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY users
    ADD CONSTRAINT users_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY users
    ADD CONSTRAINT users_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id) ON DELETE SET NULL;
