package expert

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/authorization"
	"opsseek/backend/capability"
)

// ExpertVersion is a publishable snapshot, immutable once referenced by an
// Expert contract. The expert remains the stable identity while this
// record pins the exact prompt and policy used by an execution.
type ExpertVersion struct {
	ID          string         `json:"id"`
	ExpertID    string         `json:"expert_id"`
	Version     int            `json:"version"`
	Config      map[string]any `json:"config"`
	Status      string         `json:"status"`
	CreatedBy   *string        `json:"created_by,omitempty"`
	UpdatedBy   *string        `json:"updated_by,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	PublishedAt *time.Time     `json:"published_at,omitempty"`
	Revision    int64          `json:"revision"`
}

type ExpertVersionStore interface {
	CreateExpertVersion(context.Context, string, map[string]any, string) (ExpertVersion, error)
	ListExpertVersions(context.Context, string) ([]ExpertVersion, error)
	GetPublishedExpertVersion(context.Context, string) (ExpertVersion, error)
	PublishExpertVersion(context.Context, string, string) (ExpertVersion, error)
	DisableExpertVersion(context.Context, string, string) (ExpertVersion, error)
}

type expertVersionStore struct{ pool *pgxpool.Pool }

type expertCatalog struct{ pool *pgxpool.Pool }

func NewExpertCatalog(pool *pgxpool.Pool) ExpertCatalog { return &expertCatalog{pool: pool} }

func (s *expertCatalog) GetExpert(ctx context.Context, id string) (Expert, error) {
	var item Expert
	var encoded, tags []byte
	err := s.pool.QueryRow(ctx, `SELECT id::text, scope_id::text, source, name, description, tags, config, status,COALESCE(created_by,''),COALESCE(updated_by,'') FROM experts WHERE id = $1::text AND deleted_at IS NULL`, id).
		Scan(&item.ID, &item.ScopeID, &item.Source, &item.Name, &item.Description, &tags, &encoded, &item.Status, &item.CreatedBy, &item.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return Expert{}, ErrNotFound
	}
	if err != nil {
		return Expert{}, fmt.Errorf("get expert: %w", err)
	}
	if err := json.Unmarshal(encoded, &item.Config); err != nil {
		return Expert{}, fmt.Errorf("decode expert config: %w", err)
	}
	if err := json.Unmarshal(tags, &item.Tags); err != nil {
		return Expert{}, fmt.Errorf("decode expert tags: %w", err)
	}
	return item, nil
}

func (s *expertCatalog) GetVisibleExpert(ctx context.Context, scopeID, id string) (Expert, error) {
	var item Expert
	var encoded, tags []byte
	err := s.pool.QueryRow(ctx, `SELECT id::text, scope_id::text, source, name, description, tags, config, status,COALESCE(created_by,''),COALESCE(updated_by,'')
		FROM experts WHERE id=$1::text AND deleted_at IS NULL AND resource_scope_contains(scope_id,$2::text)`, id, scopeID).
		Scan(&item.ID, &item.ScopeID, &item.Source, &item.Name, &item.Description, &tags, &encoded, &item.Status, &item.CreatedBy, &item.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return Expert{}, authorization.ErrForbidden
	}
	if err != nil {
		return Expert{}, err
	}
	if err := json.Unmarshal(tags, &item.Tags); err != nil {
		return Expert{}, err
	}
	if err := json.Unmarshal(encoded, &item.Config); err != nil {
		return Expert{}, err
	}
	return item, nil
}

func (s *expertCatalog) ListExperts(ctx context.Context, scopeID string) ([]Expert, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id::text, p.scope_id::text, p.source, p.name, COALESCE(published.config->>'description',p.description), p.tags,
			COALESCE(published.config, p.config), p.status,COALESCE(p.created_by,''),COALESCE(p.updated_by,'')
		FROM experts p
		LEFT JOIN LATERAL (
			SELECT config FROM expert_versions
			WHERE expert_id = p.id AND status = 'published' AND deleted_at IS NULL
			ORDER BY version DESC LIMIT 1
		) published ON true
		WHERE p.deleted_at IS NULL AND resource_scope_contains(p.scope_id,$1::text)
		ORDER BY p.name`, scopeID)
	if err != nil {
		return nil, fmt.Errorf("list experts: %w", err)
	}
	defer rows.Close()
	items := make([]Expert, 0)
	for rows.Next() {
		var item Expert
		var encoded, tags []byte
		if err := rows.Scan(&item.ID, &item.ScopeID, &item.Source, &item.Name, &item.Description, &tags, &encoded, &item.Status, &item.CreatedBy, &item.UpdatedBy); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(encoded, &item.Config); err != nil {
			return nil, fmt.Errorf("decode expert config: %w", err)
		}
		if err := json.Unmarshal(tags, &item.Tags); err != nil {
			return nil, fmt.Errorf("decode expert tags: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *expertCatalog) ListExpertsPage(ctx context.Context, scopeID, query string, page, pageSize int) (ExpertPage, error) {
	paged := page != 0 || pageSize != 0
	if paged && (page < 1 || pageSize < 1 || pageSize > 200) {
		return ExpertPage{}, invalid("page must be positive and page_size must be between 1 and 200")
	}
	where := ` WHERE p.deleted_at IS NULL AND resource_scope_contains(p.scope_id,$1::text)`
	args := []any{scopeID}
	for _, term := range strings.Fields(query) {
		args = append(args, "%"+term+"%")
		position := fmt.Sprint(len(args))
		where += ` AND (p.id ILIKE $` + position + ` OR p.name ILIKE $` + position + ` OR p.description ILIKE $` + position + ` OR p.tags::text ILIKE $` + position + ` OR p.config::text ILIKE $` + position + ` OR EXISTS (SELECT 1 FROM expert_versions v WHERE v.expert_id=p.id AND v.deleted_at IS NULL AND v.config::text ILIKE $` + position + `))`
	}
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM experts p`+where, args...).Scan(&total); err != nil {
		return ExpertPage{}, fmt.Errorf("count experts: %w", err)
	}
	queryText := `SELECT p.id::text,p.scope_id::text,p.source,p.name,COALESCE(published.config->>'description',p.description),p.tags,COALESCE(published.config,p.config),p.status,COALESCE(p.created_by,''),COALESCE(p.updated_by,'') FROM experts p LEFT JOIN LATERAL (SELECT config FROM expert_versions WHERE expert_id=p.id AND status='published' AND deleted_at IS NULL ORDER BY version DESC LIMIT 1) published ON true` + where + ` ORDER BY p.name,p.id`
	queryArgs := append([]any{}, args...)
	if paged {
		queryText += ` LIMIT $` + fmt.Sprint(len(args)+1) + ` OFFSET $` + fmt.Sprint(len(args)+2)
		queryArgs = append(queryArgs, pageSize, (page-1)*pageSize)
	}
	rows, err := s.pool.Query(ctx, queryText, queryArgs...)
	if err != nil {
		return ExpertPage{}, fmt.Errorf("list experts page: %w", err)
	}
	defer rows.Close()
	items := make([]Expert, 0)
	for rows.Next() {
		var item Expert
		var encoded, tags []byte
		if err := rows.Scan(&item.ID, &item.ScopeID, &item.Source, &item.Name, &item.Description, &tags, &encoded, &item.Status, &item.CreatedBy, &item.UpdatedBy); err != nil {
			return ExpertPage{}, err
		}
		if err := json.Unmarshal(encoded, &item.Config); err != nil {
			return ExpertPage{}, fmt.Errorf("decode expert config: %w", err)
		}
		if err := json.Unmarshal(tags, &item.Tags); err != nil {
			return ExpertPage{}, fmt.Errorf("decode expert tags: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return ExpertPage{}, err
	}
	if page == 0 {
		page, pageSize = 1, len(items)
	}
	return ExpertPage{Items: items, Page: page, PageSize: pageSize, Total: total}, nil
}

func (s *expertCatalog) CreateExpert(ctx context.Context, input ExpertInput) (Expert, error) {
	tags, err := json.Marshal(input.Tags)
	if err != nil {
		return Expert{}, fmt.Errorf("encode expert tags: %w", err)
	}
	config, err := json.Marshal(input.Config)
	if err != nil {
		return Expert{}, fmt.Errorf("encode expert config: %w", err)
	}
	var id string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO experts (id, scope_id, source, name, description, tags, config, status,created_by,updated_by)
		VALUES ($1, $2::text, 'user', $3, $4, $5::jsonb, $6::jsonb, $7,NULLIF($8,'')::text,NULLIF($8,'')::text)
		RETURNING id::text`, input.ID, input.ScopeID, input.Name, input.Description, tags, config, input.Status, authorization.ActorID(ctx)).Scan(&id)
	if err != nil {
		return Expert{}, mapStoreError(err)
	}
	return s.GetExpert(ctx, id)
}

func (s *expertCatalog) ValidateExpertReferences(ctx context.Context, scopeID string, config expertConfig) error {
	if len(config.AuxiliaryResourceIDs) > 0 {
		var count int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM resources r WHERE r.id=ANY($1::text[]) AND r.deleted_at IS NULL AND r.status='active' AND r.kind IN ('MCP','KnowledgeBase') AND resource_scope_contains($2::text,r.scope_id)`, config.AuxiliaryResourceIDs, scopeID).Scan(&count); err != nil {
			return mapStoreError(err)
		}
		if count != len(config.AuxiliaryResourceIDs) {
			return invalid("Expert auxiliary resources must be active MCP or knowledge base resources in its scope")
		}
	}
	for _, binding := range config.SkillBindings {
		var valid bool
		err := s.pool.QueryRow(ctx, `SELECT EXISTS(
 SELECT 1 FROM skills s JOIN skill_versions v ON v.skill_id=s.id
 WHERE s.id=$1::text AND v.id=$2::text AND s.deleted_at IS NULL AND s.status='active'
   AND v.status='published' AND v.deleted_at IS NULL AND resource_scope_contains(s.scope_id,$3::text))`, binding.SkillID, binding.SkillVersionID, scopeID).Scan(&valid)
		if err != nil {
			return mapStoreError(err)
		}
		if !valid {
			return invalid("Expert skill binding is unavailable in its scope")
		}
	}
	return nil
}

func (s *expertCatalog) ClassifyAuxiliaryResources(ctx context.Context, scopeID string, ids []string) ([]string, []string, error) {
	if len(ids) == 0 {
		return nil, nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text,kind FROM resources WHERE id=ANY($1::text[]) AND deleted_at IS NULL AND status='active' AND kind IN ('MCP','KnowledgeBase') AND resource_scope_contains($2::text,scope_id)`, ids, scopeID)
	if err != nil {
		return nil, nil, mapStoreError(err)
	}
	defer rows.Close()
	mcpIDs, knowledgeBaseIDs := make([]string, 0), make([]string, 0)
	for rows.Next() {
		var id, kind string
		if err := rows.Scan(&id, &kind); err != nil {
			return nil, nil, err
		}
		if kind == "KnowledgeBase" {
			knowledgeBaseIDs = append(knowledgeBaseIDs, id)
		} else {
			mcpIDs = append(mcpIDs, id)
		}
	}
	return mcpIDs, knowledgeBaseIDs, rows.Err()
}

func (s *expertCatalog) UpdateExpert(ctx context.Context, id string, patch ExpertPatch) (Expert, error) {
	set := make([]string, 0, 3)
	args := make([]any, 0, 3)
	arg := 1
	if patch.Description != nil {
		set = append(set, fmt.Sprintf("description = $%d", arg))
		args = append(args, *patch.Description)
		arg++
	}
	if patch.Tags != nil {
		encoded, err := json.Marshal(*patch.Tags)
		if err != nil {
			return Expert{}, fmt.Errorf("encode expert tags: %w", err)
		}
		set = append(set, fmt.Sprintf("tags = $%d::jsonb", arg))
		args = append(args, encoded)
		arg++
	}
	if patch.Status != nil {
		set = append(set, fmt.Sprintf("status = $%d", arg))
		args = append(args, *patch.Status)
		arg++
	}
	if len(set) == 0 {
		return s.GetExpert(ctx, id)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Expert{}, err
	}
	defer tx.Rollback(ctx)
	if err = capability.Lock(ctx, tx); err != nil {
		return Expert{}, err
	}
	if patch.Status != nil && *patch.Status == "disabled" {
		var currentStatus string
		if err = tx.QueryRow(ctx, `SELECT status FROM experts WHERE id=$1::text AND deleted_at IS NULL FOR UPDATE`, id).Scan(&currentStatus); err != nil {
			return Expert{}, mapStoreError(err)
		}
		if currentStatus != "disabled" {
			var referenced bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM capability_reference_sources WHERE target_kind='expert' AND object_id=$1::text AND kind<>'execution')`, id).Scan(&referenced); err != nil {
				return Expert{}, err
			}
			if referenced {
				return Expert{}, &capability.ReferencedError{}
			}
		}
	}
	set = append(set, fmt.Sprintf("updated_by=NULLIF($%d,'')::text", len(args)+1))
	args = append(args, authorization.ActorID(ctx))
	arg++
	args = append(args, id)
	query := `UPDATE experts SET ` + strings.Join(set, ", ") + `, updated_at = now() WHERE id = $` + fmt.Sprint(arg) + `::text AND deleted_at IS NULL`
	result, err := tx.Exec(ctx, query, args...)
	if err != nil {
		return Expert{}, mapStoreError(err)
	}
	if result.RowsAffected() == 0 {
		return Expert{}, ErrNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return Expert{}, err
	}
	return s.GetExpert(ctx, id)
}

func NewExpertVersionStore(pool *pgxpool.Pool) ExpertVersionStore {
	return &expertVersionStore{pool: pool}
}

func NewVersionStore(pool *pgxpool.Pool) ExpertVersionStore {
	return NewExpertVersionStore(pool)
}

func (s *expertVersionStore) CreateExpertVersion(ctx context.Context, expertID string, config map[string]any, actorID string) (ExpertVersion, error) {
	encoded, err := json.Marshal(config)
	if err != nil {
		return ExpertVersion{}, invalid("Expert config is invalid")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ExpertVersion{}, fmt.Errorf("begin Expert version: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, expertID); err != nil {
		return ExpertVersion{}, fmt.Errorf("lock Expert versions: %w", err)
	}
	var version int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(version),0)+1 FROM expert_versions WHERE expert_id=$1::text`, expertID).Scan(&version); err != nil {
		return ExpertVersion{}, err
	}
	var requested struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(encoded, &requested); err != nil || requested.Version != version {
		return ExpertVersion{}, invalid("expert version must be the next sequential version")
	}
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO expert_versions (expert_id, version, config, status, created_by,updated_by)
		VALUES ($1::text, $2, $3::jsonb, 'draft', NULLIF($4, '')::text,NULLIF($4, '')::text)
		RETURNING id::text`, expertID, version, encoded, actorID).Scan(&id); err != nil {
		return ExpertVersion{}, mapStoreError(err)
	}
	item, err := getExpertVersion(ctx, tx, id)
	if err != nil {
		return ExpertVersion{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ExpertVersion{}, fmt.Errorf("commit Expert version: %w", err)
	}
	return item, nil
}

func (s *expertVersionStore) ListExpertVersions(ctx context.Context, expertID string) ([]ExpertVersion, error) {
	rows, err := s.pool.Query(ctx, expertVersionSelect+` WHERE expert_id = $1::text AND deleted_at IS NULL ORDER BY version DESC`, expertID)
	if err != nil {
		return nil, fmt.Errorf("list Expert versions: %w", err)
	}
	defer rows.Close()
	items := make([]ExpertVersion, 0)
	for rows.Next() {
		item, scanErr := scanExpertVersion(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *expertVersionStore) GetExpertVersion(ctx context.Context, expertID, versionID string) (ExpertVersion, error) {
	item, err := getExpertVersion(ctx, s.pool, versionID)
	if err != nil {
		return ExpertVersion{}, err
	}
	if item.ExpertID != expertID {
		return ExpertVersion{}, ErrNotFound
	}
	return item, nil
}

func (s *expertVersionStore) GetPublishedExpertVersion(ctx context.Context, expertID string) (ExpertVersion, error) {
	row := s.pool.QueryRow(ctx, expertVersionSelect+` WHERE expert_id = $1::text AND status = 'published' AND deleted_at IS NULL ORDER BY version DESC LIMIT 1`, expertID)
	return scanExpertVersion(row)
}

func (s *expertVersionStore) PublishExpertVersion(ctx context.Context, expertID, versionID string) (ExpertVersion, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ExpertVersion{}, fmt.Errorf("begin Expert publish: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, expertID); err != nil {
		return ExpertVersion{}, err
	}
	var latestID string
	var latestVersion, publishedVersion int
	if err := tx.QueryRow(ctx, `SELECT id::text,version FROM expert_versions WHERE expert_id=$1::text AND deleted_at IS NULL ORDER BY version DESC LIMIT 1`, expertID).Scan(&latestID, &latestVersion); err != nil {
		return ExpertVersion{}, mapStoreError(err)
	}
	if latestID != versionID {
		return ExpertVersion{}, invalid("only the newest expert version can be published")
	}
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(version),0) FROM expert_versions WHERE expert_id=$1::text AND status='published' AND deleted_at IS NULL`, expertID).Scan(&publishedVersion); err != nil {
		return ExpertVersion{}, err
	}
	if latestVersion <= publishedVersion {
		return ExpertVersion{}, invalid("expert version must increase before publishing")
	}
	if tag, err := tx.Exec(ctx, `UPDATE expert_versions SET status = 'published',updated_by=NULLIF($3,'')::text, published_at = now() WHERE id = $1::text AND expert_id = $2::text AND status IN ('draft', 'disabled')`, versionID, expertID, authorization.ActorID(ctx)); err != nil {
		return ExpertVersion{}, mapStoreError(err)
	} else if tag.RowsAffected() == 0 {
		return ExpertVersion{}, ErrNotFound
	}
	item, err := getExpertVersion(ctx, tx, versionID)
	if err != nil {
		return ExpertVersion{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ExpertVersion{}, fmt.Errorf("commit Expert publish: %w", err)
	}
	return item, nil
}

func (s *expertVersionStore) DisableExpertVersion(ctx context.Context, expertID, versionID string) (ExpertVersion, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE expert_versions SET status = 'disabled' WHERE id = $1::text AND expert_id = $2::text AND status <> 'disabled'`, versionID, expertID)
	if err != nil {
		return ExpertVersion{}, mapStoreError(err)
	}
	if tag.RowsAffected() == 0 {
		return ExpertVersion{}, ErrNotFound
	}
	return getExpertVersion(ctx, s.pool, versionID)
}

const expertVersionSelect = `SELECT id::text, expert_id::text, version, config, status, created_by::text,updated_by::text, created_at, published_at,revision FROM expert_versions`

type rowScanner interface{ Scan(...any) error }

func scanExpertVersion(row rowScanner) (ExpertVersion, error) {
	var item ExpertVersion
	var encoded []byte
	if err := row.Scan(&item.ID, &item.ExpertID, &item.Version, &encoded, &item.Status, &item.CreatedBy, &item.UpdatedBy, &item.CreatedAt, &item.PublishedAt, &item.Revision); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ExpertVersion{}, ErrNotFound
		}
		return ExpertVersion{}, err
	}
	if err := json.Unmarshal(encoded, &item.Config); err != nil {
		return ExpertVersion{}, fmt.Errorf("decode Expert version: %w", err)
	}
	return item, nil
}

func getExpertVersion(ctx context.Context, query interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id string) (ExpertVersion, error) {
	return scanExpertVersion(query.QueryRow(ctx, expertVersionSelect+` WHERE id = $1::text AND deleted_at IS NULL`, id))
}
