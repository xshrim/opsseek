package resource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/authorization"
)

type resourceDB interface {
	Begin(context.Context) (pgx.Tx, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type store struct{ pool resourceDB }

// WithTx binds resource validation and persistence to the caller's transaction.
func (s *Service) WithTx(tx pgx.Tx) *Service {
	return NewService(&store{pool: tx}, s.encryptor)
}

var _ Store = (*store)(nil)

func NewStore(pool *pgxpool.Pool) Store { return &store{pool: pool} }

// ScopeType is used by resource-level invariants that depend on the owning
// scope kind without making organization a hard dependency of this package.
func (s *store) ScopeType(ctx context.Context, scopeID string) (string, error) {
	var value string
	err := s.pool.QueryRow(ctx, `SELECT scope_type FROM scopes WHERE id = $1::text AND deleted_at IS NULL`, scopeID).Scan(&value)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("read scope type: %w", err)
	}
	return value, nil
}

const resourceSelect = `
SELECT resource.id::text, resource.scope_id::text, resource.kind, resource.name,
       resource.status, resource.form, resource.agent_ref::text, resource.schema_version, resource.external_uid, resource.source_resource_id, resource.labels,
       resource.config, resource.credential_ciphertext IS NOT NULL,
       (SELECT COUNT(DISTINCT reference.application_id)
          FROM (
            SELECT instance.application_id FROM application_instances instance WHERE instance.target_resource_id = resource.id
            UNION
            SELECT dependency.application_id FROM application_dependencies dependency WHERE dependency.target_resource_id = resource.id
          ) reference
          JOIN applications application ON application.id = reference.application_id
         WHERE application.deleted_at IS NULL),
       resource.created_at, resource.updated_at, resource.created_by::text, resource.updated_by::text, resource.updated_by_name
  FROM resources resource
 WHERE resource.deleted_at IS NULL`

func (s *store) Create(ctx context.Context, input CreateInput) (Resource, error) {
	labels, err := json.Marshal(input.Labels)
	if err != nil {
		return Resource{}, fmt.Errorf("encode resource labels: %w", err)
	}
	config, err := json.Marshal(input.Config)
	if err != nil {
		return Resource{}, fmt.Errorf("encode resource config: %w", err)
	}
	var id string
	// Credential metadata columns are NOT NULL. Keep their empty values
	// explicit when a resource has no credential so the INSERT does not turn
	// the absence of a credential into SQL NULL.
	var ciphertext any
	var keyVersion, purpose any = "", ""
	if input.Credential != nil {
		ciphertext, keyVersion, purpose = input.Credential.Ciphertext, input.Credential.KeyVersion, input.Credential.Purpose
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO resources (scope_id, kind, form, agent_ref, schema_version, name, status, external_uid, source_resource_id, labels, config, credential_ciphertext, credential_key_version, credential_purpose, created_by,updated_by, updated_by_name)
		VALUES ($1::text, $2, $3, $4::text, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, NULLIF($15,'')::text,NULLIF($15,'')::text, COALESCE((SELECT name FROM users WHERE id=NULLIF($15,'')::text),'系统'))
		RETURNING id::text`, input.ScopeID, input.Kind, input.Form, nullableString(input.AgentRef), input.SchemaVersion, input.Name, input.Status, input.ExternalUID, input.SourceResourceID, labels, config, ciphertext, keyVersion, purpose, resourceActorID(ctx)).Scan(&id)
	if err != nil {
		return Resource{}, mapStoreError(err)
	}
	return s.Get(ctx, id)
}

func (s *store) UpsertImported(ctx context.Context, input ImportedInput) (Resource, error) {
	labels, err := json.Marshal(input.Labels)
	if err != nil {
		return Resource{}, fmt.Errorf("encode imported resource labels: %w", err)
	}
	config, err := json.Marshal(input.Config)
	if err != nil {
		return Resource{}, fmt.Errorf("encode imported resource config: %w", err)
	}
	var id string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO resources (scope_id, kind, form, agent_ref, schema_version, name, status, external_uid, source_resource_id, labels, config, created_by,updated_by, updated_by_name)
		VALUES ($1::text, $2, $3, $4::text, $5, $6, 'active', $7, $8, $9, $10, NULLIF($11,'')::text,NULLIF($11,'')::text, COALESCE((SELECT name FROM users WHERE id=NULLIF($11,'')::text),'系统'))
		ON CONFLICT (scope_id, kind, external_uid, source_resource_id)
		WHERE deleted_at IS NULL AND external_uid <> '' AND source_resource_id <> ''
		DO UPDATE SET form = EXCLUDED.form, agent_ref = EXCLUDED.agent_ref, schema_version = EXCLUDED.schema_version, name = EXCLUDED.name,
		              labels = EXCLUDED.labels, config = EXCLUDED.config,
		              updated_by = EXCLUDED.updated_by, updated_by_name = EXCLUDED.updated_by_name,
		              updated_at = now(), deleted_at = NULL
		RETURNING id::text`, input.ScopeID, input.Kind, input.Form, nullableString(input.AgentRef), input.SchemaVersion, input.Name,
		input.ExternalUID, input.SourceResourceID, labels, config, resourceActorID(ctx)).Scan(&id)
	if err != nil {
		return Resource{}, mapStoreError(err)
	}
	return s.Get(ctx, id)
}

func (s *store) List(ctx context.Context, pagination Pagination, kind string, labels map[string]string) (Page[Resource], error) {
	base := " FROM resources resource WHERE resource.deleted_at IS NULL"
	args := make([]any, 0, 3)
	base, args = appendResourceVisibility(base, args, ctx, "resource")
	if kind != "" {
		args = append(args, kind)
		base += " AND resource.kind = $" + strconv.Itoa(len(args))
	}
	if form := strings.TrimSpace(pagination.Form); form != "" {
		args = append(args, form)
		base += " AND " + resourceFormExpression + " = $" + strconv.Itoa(len(args))
	}
	if len(labels) > 0 {
		encoded, err := json.Marshal(labels)
		if err != nil {
			return Page[Resource]{}, fmt.Errorf("encode label filter: %w", err)
		}
		args = append(args, encoded)
		base += " AND resource.labels @> $" + strconv.Itoa(len(args)) + "::jsonb"
	}
	if pagination.WorkspaceScopeID != "" {
		args = append(args, pagination.WorkspaceScopeID)
		base += fmt.Sprintf(` AND resource.scope_id IN (
 SELECT member.id FROM scopes active JOIN scopes member ON
 (active.scope_type='platform' OR member.scope_type='platform' OR member.id=active.id
 OR member.id=active.parent_scope_id OR member.parent_scope_id=active.id)
 WHERE active.id=$%d AND active.deleted_at IS NULL AND member.deleted_at IS NULL)`, len(args))
	}
	if len(pagination.ScopeIDs) > 0 {
		args = append(args, pagination.ScopeIDs)
		base += " AND resource.scope_id = ANY($" + strconv.Itoa(len(args)) + "::text[])"
	}
	base, args = appendResourceSearch(base, args, pagination.Search)
	for _, term := range strings.Fields(pagination.Query) {
		args = append(args, "%"+term+"%")
		base += " AND (resource.id ILIKE $" + strconv.Itoa(len(args)) + " OR resource.name ILIKE $" + strconv.Itoa(len(args)) + " OR resource.kind ILIKE $" + strconv.Itoa(len(args)) + " OR COALESCE(resource.form,'') ILIKE $" + strconv.Itoa(len(args)) + " OR resource.labels::text ILIKE $" + strconv.Itoa(len(args)) + " OR resource.config::text ILIKE $" + strconv.Itoa(len(args)) + " OR EXISTS (SELECT 1 FROM scopes scope WHERE scope.id=resource.scope_id AND (scope.id ILIKE $" + strconv.Itoa(len(args)) + " OR scope.scope_type ILIKE $" + strconv.Itoa(len(args)) + ")))"
	}
	var total int64
	if pagination.PageSize > 0 {
		if err := s.pool.QueryRow(ctx, "SELECT count(*)"+base, args...).Scan(&total); err != nil {
			return Page[Resource]{}, fmt.Errorf("count resources: %w", err)
		}
	}
	query := "SELECT resource.id::text, resource.scope_id::text, resource.kind, resource.name, resource.status, resource.form, resource.agent_ref::text, resource.schema_version, resource.external_uid, resource.source_resource_id, resource.labels, resource.config, resource.credential_ciphertext IS NOT NULL, (SELECT COUNT(DISTINCT reference.application_id) FROM (SELECT instance.application_id FROM application_instances instance WHERE instance.target_resource_id = resource.id UNION SELECT dependency.application_id FROM application_dependencies dependency WHERE dependency.target_resource_id = resource.id) reference JOIN applications application ON application.id = reference.application_id WHERE application.deleted_at IS NULL), resource.created_at, resource.updated_at,resource.created_by::text, resource.updated_by::text, resource.updated_by_name" + base + " ORDER BY resource.created_at DESC, resource.id"
	queryArgs := append([]any{}, args...)
	if pagination.Page > 0 && pagination.PageSize > 0 {
		limitPosition := len(queryArgs) + 1
		offsetPosition := len(queryArgs) + 2
		queryArgs = append(queryArgs, pagination.PageSize, pagination.Offset())
		query += " LIMIT $" + strconv.Itoa(limitPosition) + " OFFSET $" + strconv.Itoa(offsetPosition)
	}
	rows, err := s.pool.Query(ctx, query, queryArgs...)
	if err != nil {
		return Page[Resource]{}, fmt.Errorf("list resources: %w", err)
	}
	defer rows.Close()
	items := make([]Resource, 0)
	for rows.Next() {
		item, err := scanResource(rows)
		if err != nil {
			return Page[Resource]{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return Page[Resource]{}, fmt.Errorf("iterate resources: %w", err)
	}
	page, pageSize := pagination.Page, pagination.PageSize
	if page == 0 {
		page, pageSize = 1, len(items)
		total = int64(len(items))
	}
	if pagination.IncludeChecks && len(items) > 0 {
		if err := s.attachConnectionChecks(ctx, items); err != nil {
			return Page[Resource]{}, err
		}
	}
	return Page[Resource]{Items: items, Page: page, PageSize: pageSize, Total: total}, nil
}

// Fetch only the latest status per visible resource. An agent can reference
// a server outside the user's permissions, so check that server separately.
func (s *store) attachConnectionChecks(ctx context.Context, items []Resource) error {
	ids := make([]string, len(items))
	byID := make(map[string]*Resource, len(items))
	for i := range items {
		ids[i] = items[i].ID
		byID[items[i].ID] = &items[i]
	}
	query, args := appendResourceVisibility(`
 SELECT r.id,c.id,c.endpoint,c.status,c.message,c.latency_ms,c.capabilities,c.checked_at
 FROM resources r CROSS JOIN LATERAL (
 SELECT id,endpoint,status,message,latency_ms,capabilities,checked_at
 FROM resource_connection_checks WHERE resource_id=r.id
 ORDER BY checked_at DESC,id DESC LIMIT 1
 ) c WHERE r.id=ANY($1::text[]) AND r.kind <> 'MCP' AND lower(coalesce(r.form,'')) <> 'agent'
 UNION ALL
 SELECT r.id,s.id,'',s.status,s.error_message,0,'{}'::text[],s.created_at
 FROM resources r JOIN resources server ON server.id=CASE WHEN r.kind='MCP' THEN r.id ELSE r.agent_ref END
 CROSS JOIN LATERAL (
 SELECT id,status,error_message,created_at FROM mcp_server_snapshots WHERE server_resource_id=server.id
 ORDER BY created_at DESC,id DESC LIMIT 1
 ) s WHERE r.id=ANY($1::text[]) AND (r.kind='MCP' OR lower(r.form)='agent')
 AND server.deleted_at IS NULL AND server.kind='MCP'`, []any{ids}, ctx, "server")
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("query connection checks: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c ConnectionCheck
		if err := rows.Scan(&c.ResourceID, &c.ID, &c.Endpoint, &c.Status, &c.Message, &c.LatencyMS, &c.Capabilities, &c.CheckedAt); err != nil {
			return fmt.Errorf("scan connection check: %w", err)
		}
		byID[c.ResourceID].ConnectionCheck = &c
	}
	return rows.Err()
}

const resourceFormExpression = `COALESCE(NULLIF(resource.form, ''), CASE
    WHEN resource.kind IN ('Host', 'KnowledgeBase', 'Docker', 'Kubernetes', 'Nacos', 'Nginx', 'TongHttpServer', 'MongoDB', 'Redis', 'TongRDS', 'Kafka', 'RocketMQ', 'RabbitMQ', 'NATS', 'Elasticsearch', 'OceanBase', 'Oracle', 'MySQL', 'PostgreSQL', 'MinIO', 'Prometheus', 'Loki', 'Tempo', 'Jaeger', 'Skywalking', 'Alertmanager') THEN 'Direct'
    ELSE COALESCE(NULLIF(resource.config->>'provider', ''), CASE resource.kind
    WHEN 'Artifact' THEN 'Generic'
    WHEN 'Repository' THEN 'Git'
    WHEN 'MCP' THEN 'StreamHTTP'
    ELSE resource.kind END) END)`

func appendResourceSearch(query string, args []any, fields map[string]string) (string, []any) {
	keys := []string{"endpoint", "kind", "label", "level", "name", "form"}
	for _, key := range keys {
		value := strings.TrimSpace(fields[key])
		if value == "" {
			continue
		}
		pattern := "%" + value + "%"
		switch key {
		case "name":
			args = append(args, pattern)
			position := strconv.Itoa(len(args))
			query += " AND (resource.name ILIKE $" + position + " OR resource.id ILIKE $" + position + ")"
		case "kind":
			args = append(args, pattern)
			query += " AND resource.kind ILIKE $" + strconv.Itoa(len(args))
		case "form":
			args = append(args, pattern)
			query += " AND " + resourceFormExpression + " ILIKE $" + strconv.Itoa(len(args))
		case "endpoint":
			args = append(args, pattern)
			query += " AND resource.config::text ILIKE $" + strconv.Itoa(len(args))
		case "level":
			args = append(args, pattern)
			position := strconv.Itoa(len(args))
			query += " AND EXISTS (SELECT 1 FROM scopes scope WHERE scope.id=resource.scope_id AND scope.scope_type ILIKE $" + position + ")"
		case "label":
			if labelKey, labelValue, found := strings.Cut(value, "="); found {
				args = append(args, strings.TrimSpace(labelKey), "%"+strings.TrimSpace(labelValue)+"%")
				query += " AND EXISTS (SELECT 1 FROM jsonb_each_text(resource.labels) AS label WHERE label.key ILIKE $" + strconv.Itoa(len(args)-1) + " AND label.value ILIKE $" + strconv.Itoa(len(args)) + ")"
			} else {
				args = append(args, pattern)
				query += " AND resource.labels::text ILIKE $" + strconv.Itoa(len(args))
			}
		}
	}
	return query, args
}

func (s *store) Get(ctx context.Context, id string) (Resource, error) {
	query, args := visibleQuery(resourceSelect+" AND resource.id = $1::text", "resource", ctx, id)
	return scanResource(s.pool.QueryRow(ctx, query, args...))
}

func (s *store) GetMetadataMany(ctx context.Context, ids []string) ([]Resource, error) {
	if len(ids) == 0 {
		return []Resource{}, nil
	}
	query, args := visibleQuery(`SELECT resource.id::text,resource.scope_id::text,resource.kind,resource.name,
		resource.status,resource.form,resource.agent_ref::text
		FROM resources resource WHERE resource.deleted_at IS NULL AND resource.id=ANY($1::text[])`, "resource", ctx, ids)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get resource metadata: %w", err)
	}
	defer rows.Close()
	items := make([]Resource, 0, len(ids))
	for rows.Next() {
		var item Resource
		if err := rows.Scan(&item.ID, &item.ScopeID, &item.Kind, &item.Name, &item.Status, &item.Form, &item.AgentRef); err != nil {
			return nil, fmt.Errorf("scan resource metadata: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate resource metadata: %w", err)
	}
	return items, nil
}

func (s *store) GetKnowledgeBaseSource(ctx context.Context, id string) (KnowledgeBaseSource, error) {
	query, args := visibleQuery(`SELECT resource.id::text,resource.scope_id::text,resource.kind,resource.status,resource.form,COALESCE(resource.agent_ref::text,''),
		resource.knowledge_source_hash,resource.knowledge_embedding_provider_id,resource.knowledge_embedding_model,
		resource.knowledge_document_count,COALESCE(resource.config->>'source_type','local'),COALESCE(resource.config->>'base_url',''),COALESCE(resource.config->>'dataset_id',''),COALESCE(resource.config->>'search_tool','knowledge_search'),COALESCE(resource.config->>'search_method','hybrid_search'),COALESCE((resource.config->>'top_k')::integer,5),COALESCE((resource.config->>'score_threshold')::double precision,0),COALESCE((resource.config->>'score_threshold_enabled')::boolean,false)
		FROM resources resource WHERE resource.deleted_at IS NULL AND resource.id=$1::text`, "resource", ctx, id)
	var item KnowledgeBaseSource
	if err := s.pool.QueryRow(ctx, query, args...).Scan(&item.ID, &item.ScopeID, &item.Kind, &item.Status, &item.Form, &item.AgentRef, &item.SourceHash,
		&item.EmbeddingProviderID, &item.EmbeddingModel, &item.DocumentCount, &item.SourceType, &item.BaseURL, &item.DatasetID, &item.SearchTool, &item.SearchMethod, &item.TopK, &item.ScoreThreshold, &item.ScoreThresholdOn); err != nil {
		return KnowledgeBaseSource{}, mapStoreError(err)
	}
	return item, nil
}

func (s *store) IsReferenced(ctx context.Context, id string) (bool, error) {
	var referenced bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM application_instances WHERE target_resource_id=$1::text
		UNION ALL SELECT 1 FROM resources WHERE deleted_at IS NULL AND (agent_ref=$1::text OR (kind IN ('Nginx','TongHttpServer') AND (config->'replica_refs') ? $1::text))
 UNION ALL SELECT 1 FROM application_dependencies WHERE target_resource_id=$1::text
		UNION ALL SELECT 1 FROM resource_relations WHERE source_resource_id=$1::text OR target_resource_id=$1::text
		UNION ALL SELECT 1 FROM inspection_task_targets target JOIN inspection_tasks task ON task.id=target.task_id WHERE target.resource_id=$1::text AND task.deleted_at IS NULL
		UNION ALL SELECT 1 FROM diagnosis_targets target JOIN diagnosis_sessions session ON session.id=target.session_id WHERE target.resource_id=$1::text AND session.deleted_at IS NULL
	)`, id).Scan(&referenced)
	return referenced, mapStoreError(err)
}

func (s *store) ListApplicationReferences(ctx context.Context, id string) ([]ApplicationReference, error) {
	query := `SELECT application.id::text, application.name, project.id::text, project.name, reference.relation_type
      FROM (
        SELECT instance.application_id, instance.target_resource_id, 'instance'::text AS relation_type FROM application_instances instance
        UNION ALL
        SELECT dependency.application_id, dependency.target_resource_id, 'dependency'::text FROM application_dependencies dependency
      ) reference
      JOIN applications application ON application.id = reference.application_id
      JOIN projects project ON project.id = application.project_id
      JOIN resources resource ON resource.id = reference.target_resource_id
     WHERE resource.id = $1::text AND resource.deleted_at IS NULL
       AND application.deleted_at IS NULL AND project.deleted_at IS NULL`
	query, args := appendResourceVisibility(query, []any{id}, ctx, "resource")
	if scopeIDs, _, restricted := accessFilter(ctx); restricted {
		if len(scopeIDs) == 0 {
			query += " AND FALSE"
		} else {
			query += " AND project.scope_id = ANY($" + strconv.Itoa(len(args)+1) + "::text[])"
			args = append(args, scopeIDs)
		}
	}
	query += " ORDER BY project.name, application.name, reference.relation_type"
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list resource application references: %w", err)
	}
	defer rows.Close()
	items := make([]ApplicationReference, 0)
	for rows.Next() {
		var item ApplicationReference
		if err := rows.Scan(&item.ApplicationID, &item.ApplicationName, &item.ProjectID, &item.ProjectName, &item.RelationType); err != nil {
			return nil, mapStoreError(err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) Update(ctx context.Context, id string, input UpdateInput) (Resource, error) {
	query, queryArgs, err := resourceUpdateStatement(ctx, id, input)
	if err != nil {
		return Resource{}, err
	}
	command, err := s.pool.Exec(ctx, query, queryArgs...)
	if err != nil {
		return Resource{}, mapStoreError(err)
	}
	if command.RowsAffected() != 1 {
		return Resource{}, ErrNotFound
	}
	return s.Get(ctx, id)
}

func resourceUpdateStatement(ctx context.Context, id string, input UpdateInput) (string, []any, error) {
	set := []string{"updated_at = now()"}
	args := []any{id, resourceActorID(ctx)}
	set = append(set, "updated_by = NULLIF($2,'')::text", "updated_by_name = COALESCE((SELECT name FROM users WHERE id=NULLIF($2,'')::text),'系统')")
	appendValue := func(column string, value any, cast string) {
		args = append(args, value)
		set = append(set, column+" = $"+strconv.Itoa(len(args))+cast)
	}
	if input.ScopeID != nil {
		appendValue("scope_id", *input.ScopeID, "::text")
	}
	if input.Form != nil {
		appendValue("form", strings.TrimSpace(*input.Form), "")
	}
	if input.AgentRef != nil {
		appendValue("agent_ref", nullableString(*input.AgentRef), "::text")
	}
	if input.Name != nil {
		appendValue("name", *input.Name, "")
	}
	if input.Status != nil {
		appendValue("status", *input.Status, "")
	}
	if input.ExternalUID != nil {
		appendValue("external_uid", strings.TrimSpace(*input.ExternalUID), "")
	}
	if input.SourceResourceID != nil {
		appendValue("source_resource_id", strings.TrimSpace(*input.SourceResourceID), "")
	}
	if input.Labels != nil {
		encoded, err := json.Marshal(*input.Labels)
		if err != nil {
			return "", nil, fmt.Errorf("encode resource labels: %w", err)
		}
		appendValue("labels", encoded, "::jsonb")
	}
	if input.Config != nil {
		encoded, err := json.Marshal(*input.Config)
		if err != nil {
			return "", nil, fmt.Errorf("encode resource config: %w", err)
		}
		appendValue("config", encoded, "::jsonb")
	}
	if input.ClearCredential {
		set = append(set, "credential_purpose = ''", "credential_ciphertext = NULL", "credential_key_version = ''")
	}
	if input.Credential != nil {
		if input.Credential.Purpose != nil {
			appendValue("credential_purpose", *input.Credential.Purpose, "")
		}
		if input.Credential.Secret != nil {
			appendValue("credential_ciphertext", input.Credential.Ciphertext, "")
			appendValue("credential_key_version", input.Credential.KeyVersion, "")
		}
	}
	query, queryArgs := exactResourceQuery("UPDATE resources resource SET "+strings.Join(set, ", ")+" WHERE resource.id = $1::text AND resource.deleted_at IS NULL", ctx, args...)
	return query, queryArgs, nil
}

func (s *store) Delete(ctx context.Context, id string) error {
	return s.deleteResources(ctx, []string{id})
}

func (s *store) DeleteMany(ctx context.Context, ids []string) error {
	return s.deleteResources(ctx, ids)
}

func (s *store) deleteResources(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin resource deletion: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	lockQuery, lockArgs := exactResourceQuery("SELECT resource.id::text FROM resources resource WHERE resource.id = ANY($1::text[]) AND resource.deleted_at IS NULL", ctx, ids)
	lockQuery += " FOR UPDATE"
	rows, err := tx.Query(ctx, lockQuery, lockArgs...)
	if err != nil {
		return mapStoreError(err)
	}
	locked := make([]string, 0, len(ids))
	for rows.Next() {
		var lockedID string
		if err := rows.Scan(&lockedID); err != nil {
			rows.Close()
			return mapStoreError(err)
		}
		locked = append(locked, lockedID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return mapStoreError(err)
	}
	rows.Close()
	if len(locked) != len(ids) {
		return ErrNotFound
	}

	var inUse bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
        SELECT 1 FROM application_instances instance
        JOIN applications application ON application.id = instance.application_id
        WHERE instance.target_resource_id = ANY($1::text[]) AND application.deleted_at IS NULL
        UNION ALL
        SELECT 1 FROM application_dependencies dependency
        JOIN applications application ON application.id = dependency.application_id
        WHERE dependency.target_resource_id = ANY($1::text[]) AND application.deleted_at IS NULL
 UNION ALL SELECT 1 FROM resources WHERE deleted_at IS NULL AND NOT id=ANY($1::text[]) AND (agent_ref=ANY($1::text[]) OR (kind IN ('Nginx','TongHttpServer') AND (config->'replica_refs') ?| $1::text[]))
    )`, ids).Scan(&inUse); err != nil {
		return fmt.Errorf("check resource application references: %w", err)
	}
	if inUse {
		return ErrInUse
	}
	updateQuery, updateArgs := exactResourceQuery("UPDATE resources resource SET deleted_at = now(), updated_at = now(), updated_by = NULLIF($2,'')::text, updated_by_name = COALESCE((SELECT name FROM users WHERE id=NULLIF($2,'')::text),'系统') WHERE resource.id = ANY($1::text[]) AND resource.deleted_at IS NULL", ctx, ids, resourceActorID(ctx))
	command, err := tx.Exec(ctx, updateQuery, updateArgs...)
	if err != nil {
		return mapStoreError(err)
	}
	if command.RowsAffected() != int64(len(ids)) {
		return ErrNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit resource deletion: %w", err)
	}
	return nil
}

func (s *store) Secret(ctx context.Context, id string) ([]byte, string, error) {
	query, args := visibleQuery("SELECT resource.credential_ciphertext, resource.credential_key_version FROM resources resource WHERE resource.id = $1::text AND resource.deleted_at IS NULL AND resource.credential_ciphertext IS NOT NULL", "resource", ctx, id)
	var ciphertext []byte
	var keyVersion string
	if err := s.pool.QueryRow(ctx, query, args...).Scan(&ciphertext, &keyVersion); err != nil {
		return nil, "", mapStoreError(err)
	}
	return ciphertext, keyVersion, nil
}

func (s *store) GetSchema(ctx context.Context, kind string, version int) (Schema, error) {
	query := `SELECT id::text, kind, version, schema, status, name, description, icon, created_at FROM resource_schemas WHERE kind = $1 AND status = 'active'`
	args := []any{kind}
	if version > 0 {
		query += " AND version = $2"
		args = append(args, version)
	} else {
		query += " ORDER BY version DESC LIMIT 1"
	}
	var item Schema
	var raw []byte
	if err := s.pool.QueryRow(ctx, query, args...).Scan(&item.ID, &item.Kind, &item.Version, &raw, &item.Status, &item.Name, &item.Description, &item.Icon, &item.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Schema{}, ErrSchemaNotFound
		}
		return Schema{}, fmt.Errorf("get resource schema: %w", err)
	}
	if err := json.Unmarshal(raw, &item.Schema); err != nil {
		return Schema{}, fmt.Errorf("decode resource schema: %w", err)
	}
	return item, nil
}

func (s *store) ListSchemas(ctx context.Context) ([]Schema, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT ON (kind) id::text, kind, version, schema, status, name, description, icon, created_at FROM resource_schemas WHERE status = 'active' ORDER BY kind, version DESC`)
	if err != nil {
		return nil, fmt.Errorf("list resource schemas: %w", err)
	}
	defer rows.Close()
	items := make([]Schema, 0)
	for rows.Next() {
		var item Schema
		var raw []byte
		if err := rows.Scan(&item.ID, &item.Kind, &item.Version, &raw, &item.Status, &item.Name, &item.Description, &item.Icon, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan resource schema: %w", err)
		}
		if err := json.Unmarshal(raw, &item.Schema); err != nil {
			return nil, fmt.Errorf("decode resource schema: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) CreateRelation(ctx context.Context, input CreateRelationInput, actorID string) (Relation, error) {
	attributes, err := json.Marshal(input.Attributes)
	if err != nil {
		return Relation{}, fmt.Errorf("encode relation attributes: %w", err)
	}
	var item Relation
	var createdBy *string
	if actorID != "" {
		createdBy = &actorID
	}
	err = s.pool.QueryRow(ctx, `
        INSERT INTO resource_relations (source_resource_id, target_resource_id, relation_type, attributes, discovery_source, confidence, confirmed, created_by)
        VALUES ($1::text, $2::text, $3, $4, $5, $6, $7, $8::text)
        RETURNING id::text, source_resource_id::text, target_resource_id::text, relation_type, attributes, discovery_source, confidence, confirmed, created_by::text, created_at`, input.SourceResourceID, input.TargetResourceID, input.RelationType, attributes, input.DiscoverySource, input.Confidence, input.Confirmed, createdBy).Scan(&item.ID, &item.SourceResourceID, &item.TargetResourceID, &item.RelationType, &attributes, &item.DiscoverySource, &item.Confidence, &item.Confirmed, &item.CreatedBy, &item.CreatedAt)
	if err != nil {
		return Relation{}, mapStoreError(err)
	}
	if err := json.Unmarshal(attributes, &item.Attributes); err != nil {
		return Relation{}, fmt.Errorf("decode relation attributes: %w", err)
	}
	return item, nil
}

func (s *store) ListRelations(ctx context.Context, resourceID string) ([]Relation, error) {
	query, args := visibleRelationListQuery(`
SELECT relation.id::text, relation.source_resource_id::text, relation.target_resource_id::text,
       relation.relation_type, relation.attributes, relation.discovery_source, relation.confidence,
       relation.confirmed, relation.created_by::text, relation.created_at
  FROM resource_relations relation
  JOIN resources source_resource ON source_resource.id = relation.source_resource_id
  JOIN resources target_resource ON target_resource.id = relation.target_resource_id
 WHERE source_resource.deleted_at IS NULL AND target_resource.deleted_at IS NULL AND (relation.source_resource_id = $1::text OR relation.target_resource_id = $1::text)`, []any{resourceID}, ctx)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list resource relations: %w", err)
	}
	defer rows.Close()
	items := make([]Relation, 0)
	for rows.Next() {
		item, err := scanRelation(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) UpdateRelation(ctx context.Context, resourceID, relationID, kind, direction string) error {
	query, args := visibleRelationQuery(`UPDATE resource_relations relation
SET relation_type=$3, attributes=jsonb_set(relation.attributes, '{direction}', to_jsonb($4::text))
FROM resources source_resource WHERE relation.source_resource_id=source_resource.id
AND source_resource.deleted_at IS NULL AND relation.source_resource_id=$1::text AND relation.id=$2::text`, "source_resource", ctx, resourceID, relationID, kind, direction)
	command, err := s.pool.Exec(ctx, query, args...)
	if err != nil {
		return mapStoreError(err)
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *store) DeleteRelation(ctx context.Context, resourceID, relationID string) error {
	query, args := visibleRelationQuery(`DELETE FROM resource_relations relation USING resources source_resource WHERE relation.source_resource_id = source_resource.id AND source_resource.deleted_at IS NULL AND relation.source_resource_id = $1::text AND relation.id = $2::text`, "source_resource", ctx, resourceID, relationID)
	command, err := s.pool.Exec(ctx, query, args...)
	if err != nil {
		return mapStoreError(err)
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *store) Topology(ctx context.Context, resourceID string, depth, maxNodes int) ([]TopologyNode, error) {
	query := `
WITH RECURSIVE walk(id, depth) AS (
    SELECT $1::text, 0
    UNION
    SELECT CASE WHEN relation.source_resource_id = walk.id THEN relation.target_resource_id ELSE relation.source_resource_id END, walk.depth + 1
      FROM walk
      JOIN resource_relations relation ON relation.source_resource_id = walk.id OR relation.target_resource_id = walk.id
     WHERE walk.depth < $2
), selected AS (
    SELECT id, min(depth) AS depth FROM walk GROUP BY id
)
SELECT resource.id::text, resource.scope_id::text, resource.kind, resource.name, resource.form, resource.agent_ref::text, resource.schema_version, resource.external_uid,
	       resource.source_resource_id, resource.labels, resource.config, resource.credential_ciphertext IS NOT NULL,
       resource.created_at, resource.updated_at, resource.updated_by::text, resource.updated_by_name, selected.depth
  FROM selected JOIN resources resource ON resource.id = selected.id
 WHERE resource.deleted_at IS NULL`
	args := []any{resourceID, depth}
	query, args = appendResourceVisibility(query, args, ctx, "resource")
	query += " ORDER BY selected.depth, resource.id LIMIT $" + strconv.Itoa(len(args)+1)
	args = append(args, maxNodes)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query resource topology: %w", err)
	}
	defer rows.Close()
	items := make([]TopologyNode, 0)
	for rows.Next() {
		item, depthValue, err := scanTopologyNode(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, TopologyNode{Resource: item, Depth: depthValue})
	}
	return items, rows.Err()
}

func (s *store) SetDefault(ctx context.Context, scopeID, key, resourceID string) (Default, error) {
	var item Default
	err := s.pool.QueryRow(ctx, `
        INSERT INTO scope_defaults (scope_id, default_key, resource_id)
        VALUES ($1::text, $2, $3::text)
        ON CONFLICT (scope_id, default_key) DO UPDATE SET resource_id = EXCLUDED.resource_id, updated_at = now()
        RETURNING scope_id::text, default_key, resource_id::text, created_at, updated_at`, scopeID, key, resourceID).
		Scan(&item.ScopeID, &item.DefaultKey, &item.ResourceID, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return Default{}, mapStoreError(err)
	}
	return item, nil
}

func (s *store) ResolveDefault(ctx context.Context, scopeID, key string) (Resource, error) {
	query := `
WITH RECURSIVE chain(id, depth) AS (
    SELECT $1::text, 0
    UNION ALL
    SELECT scope.parent_scope_id, chain.depth + 1
      FROM scopes scope JOIN chain ON chain.id = scope.id
     WHERE scope.parent_scope_id IS NOT NULL
)
SELECT resource.id::text, resource.scope_id::text, resource.kind, resource.name, resource.status, resource.form, resource.agent_ref::text, resource.schema_version,
	       resource.external_uid, resource.source_resource_id, resource.labels, resource.config,
	       resource.credential_ciphertext IS NOT NULL,
	       (SELECT COUNT(DISTINCT reference.application_id) FROM (SELECT instance.application_id FROM application_instances instance WHERE instance.target_resource_id = resource.id UNION SELECT dependency.application_id FROM application_dependencies dependency WHERE dependency.target_resource_id = resource.id) reference JOIN applications application ON application.id = reference.application_id WHERE application.deleted_at IS NULL),
	       resource.created_at, resource.updated_at, resource.created_by::text, resource.updated_by::text, resource.updated_by_name
  FROM chain
  JOIN scope_defaults defaults ON defaults.scope_id = chain.id AND defaults.default_key = $2
  JOIN resources resource ON resource.id = defaults.resource_id
 WHERE resource.deleted_at IS NULL
 ORDER BY chain.depth
 LIMIT 1`
	return scanResource(s.pool.QueryRow(ctx, query, scopeID, key))
}

func scanTopologyNode(row rowScanner) (Resource, int, error) {
	var item Resource
	var labelsRaw, configRaw []byte
	var depth int
	if err := row.Scan(&item.ID, &item.ScopeID, &item.Kind, &item.Name, &item.Form, &item.AgentRef, &item.SchemaVersion, &item.ExternalUID, &item.SourceResourceID, &labelsRaw, &configRaw, &item.CredentialConfigured, &item.CreatedAt, &item.UpdatedAt, &item.UpdatedBy, &item.UpdatedByName, &depth); err != nil {
		return Resource{}, 0, mapStoreError(err)
	}
	if err := json.Unmarshal(labelsRaw, &item.Labels); err != nil {
		return Resource{}, 0, fmt.Errorf("decode topology labels: %w", err)
	}
	if err := json.Unmarshal(configRaw, &item.Config); err != nil {
		return Resource{}, 0, fmt.Errorf("decode topology config: %w", err)
	}
	return item, depth, nil
}

type rowScanner interface{ Scan(...any) error }

func scanResource(row rowScanner) (Resource, error) {
	var item Resource
	var labelsRaw, configRaw []byte
	if err := row.Scan(&item.ID, &item.ScopeID, &item.Kind, &item.Name, &item.Status, &item.Form, &item.AgentRef, &item.SchemaVersion, &item.ExternalUID, &item.SourceResourceID, &labelsRaw, &configRaw, &item.CredentialConfigured, &item.ApplicationCount, &item.CreatedAt, &item.UpdatedAt, &item.CreatedBy, &item.UpdatedBy, &item.UpdatedByName); err != nil {
		return Resource{}, mapStoreError(err)
	}
	if err := json.Unmarshal(labelsRaw, &item.Labels); err != nil {
		return Resource{}, fmt.Errorf("decode resource labels: %w", err)
	}
	if err := json.Unmarshal(configRaw, &item.Config); err != nil {
		return Resource{}, fmt.Errorf("decode resource config: %w", err)
	}
	return item, nil
}

func resourceActorID(ctx context.Context) string {
	filter, _ := authorization.ScopeFilterFromContext(ctx)
	return strings.TrimSpace(filter.SubjectID)
}

func scanRelation(row rowScanner) (Relation, error) {
	var item Relation
	var attributes []byte
	if err := row.Scan(&item.ID, &item.SourceResourceID, &item.TargetResourceID, &item.RelationType, &attributes, &item.DiscoverySource, &item.Confidence, &item.Confirmed, &item.CreatedBy, &item.CreatedAt); err != nil {
		return Relation{}, mapStoreError(err)
	}
	if err := json.Unmarshal(attributes, &item.Attributes); err != nil {
		return Relation{}, fmt.Errorf("decode relation attributes: %w", err)
	}
	return item, nil
}

func visibleQuery(query, alias string, ctx context.Context, args ...any) (string, []any) {
	return appendResourceVisibility(query, args, ctx, alias)
}

func exactResourceQuery(query string, ctx context.Context, args ...any) (string, []any) {
	scopeIDs, resourceIDs, restricted := accessFilter(ctx)
	if !restricted {
		return query, args
	}
	scopePosition := len(args) + 1
	resourcePosition := len(args) + 2
	query += " AND (resource.scope_id = ANY($" + strconv.Itoa(scopePosition) + "::text[]) OR resource.id = ANY($" + strconv.Itoa(resourcePosition) + "::text[]))"
	return query, append(args, scopeIDs, resourceIDs)
}

func appendResourceVisibility(query string, args []any, ctx context.Context, alias string) (string, []any) {
	scopeIDs, resourceIDs, restricted := accessFilter(ctx)
	if !restricted {
		return query, args
	}
	scopePosition := len(args) + 1
	resourcePosition := len(args) + 2
	clause := fmt.Sprintf(` AND (%s.id = ANY($%d::text[]) OR %s.scope_id = ANY($%d::text[]) OR EXISTS (
        WITH RECURSIVE ancestors(id) AS (
            SELECT unnest($%d::text[])
            UNION
            SELECT scope.parent_scope_id FROM scopes scope JOIN ancestors ON ancestors.id = scope.id WHERE scope.parent_scope_id IS NOT NULL
        ) SELECT 1 FROM ancestors WHERE ancestors.id = %s.scope_id
    ))`, alias, resourcePosition, alias, scopePosition, scopePosition, alias)
	return query + clause, append(args, scopeIDs, resourceIDs)
}

func visibleRelationQuery(query, sourceAlias string, ctx context.Context, args ...any) (string, []any) {
	scopeIDs, resourceIDs, restricted := accessFilter(ctx)
	if !restricted {
		return query, args
	}
	scopePosition := len(args) + 1
	resourcePosition := len(args) + 2
	clause := fmt.Sprintf(" AND (%s.id = ANY($%d::text[]) OR %s.scope_id = ANY($%d::text[]) OR EXISTS (WITH RECURSIVE ancestors(id) AS (SELECT unnest($%d::text[]) UNION SELECT scope.parent_scope_id FROM scopes scope JOIN ancestors ON ancestors.id = scope.id WHERE scope.parent_scope_id IS NOT NULL) SELECT 1 FROM ancestors WHERE ancestors.id = %s.scope_id))", sourceAlias, resourcePosition, sourceAlias, scopePosition, scopePosition, sourceAlias)
	return query + clause, append(args, scopeIDs, resourceIDs)
}

func visibleRelationListQuery(query string, args []any, ctx context.Context) (string, []any) {
	scopeIDs, resourceIDs, restricted := accessFilter(ctx)
	if !restricted {
		return query, args
	}
	scopePosition := len(args) + 1
	resourcePosition := len(args) + 2
	clause := fmt.Sprintf(` AND ((source_resource.id = ANY($%d::text[]) OR source_resource.scope_id = ANY($%d::text[]) OR EXISTS (
        WITH RECURSIVE ancestors(id) AS (
            SELECT unnest($%d::text[])
            UNION
            SELECT scope.parent_scope_id FROM scopes scope JOIN ancestors ON ancestors.id = scope.id WHERE scope.parent_scope_id IS NOT NULL
        ) SELECT 1 FROM ancestors WHERE ancestors.id = source_resource.scope_id
	)) OR (target_resource.id = ANY($%d::text[]) OR target_resource.scope_id = ANY($%d::text[]) OR EXISTS (
        WITH RECURSIVE ancestors(id) AS (
            SELECT unnest($%d::text[])
            UNION
            SELECT scope.parent_scope_id FROM scopes scope JOIN ancestors ON ancestors.id = scope.id WHERE scope.parent_scope_id IS NOT NULL
        ) SELECT 1 FROM ancestors WHERE ancestors.id = target_resource.scope_id
	)))`, resourcePosition, scopePosition, scopePosition, resourcePosition, scopePosition, scopePosition)
	return query + clause, append(args, scopeIDs, resourceIDs)
}

func accessFilter(ctx context.Context) ([]string, []string, bool) {
	if filter, ok := authorization.ResourceUseFilterFromContext(ctx); ok {
		return filter.ScopeIDs, filter.ResourceIDs, true
	}
	if filter, ok := authorization.ResourceFilterFromContext(ctx); ok {
		return filter.ScopeIDs, filter.ResourceIDs, true
	}
	if filter, ok := authorization.ScopeFilterFromContext(ctx); ok {
		return filter.ScopeIDs, nil, true
	}
	return nil, nil, false
}

func nullableString(value *string) any {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	return strings.TrimSpace(*value)
}

func mapStoreError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return ErrConflict
		case "23503":
			return ErrNotFound
		case "23514":
			if strings.Contains(pgErr.Message, "cycle") {
				return ErrRelationCycle
			}
			return invalid("resource violates a scope or relation constraint")
		}
	}
	return err
}
