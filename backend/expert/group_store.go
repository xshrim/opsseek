package expert

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/capability"
)

func (s *expertCatalog) ListExpertGroups(ctx context.Context, scopeID string) ([]ExpertGroup, error) {
	rows, err := s.pool.Query(ctx, `SELECT g.id::text,g.scope_id::text,g.source,g.name,COALESCE(v.config->>'description',g.description),g.tags,COALESCE(v.config,g.config),g.status,COALESCE(g.created_by,''),COALESCE(g.updated_by,'')
 FROM expert_groups g LEFT JOIN LATERAL (
   SELECT config FROM expert_group_versions WHERE group_id=g.id AND status='published' AND deleted_at IS NULL ORDER BY version DESC LIMIT 1
 ) v ON true WHERE g.deleted_at IS NULL AND resource_scope_contains(g.scope_id,$1::text) ORDER BY g.name`, scopeID)
	if err != nil {
		return nil, fmt.Errorf("list expert groups: %w", err)
	}
	defer rows.Close()
	items := make([]ExpertGroup, 0)
	for rows.Next() {
		item, err := scanExpertGroup(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *expertCatalog) GetVisibleExpertGroup(ctx context.Context, scopeID, id string) (ExpertGroup, error) {
	var item ExpertGroup
	var tags, config []byte
	err := s.pool.QueryRow(ctx, `SELECT id::text,scope_id::text,source,name,description,tags,config,status,COALESCE(created_by,''),COALESCE(updated_by,'')
		FROM expert_groups WHERE id=$1::text AND deleted_at IS NULL AND resource_scope_contains(scope_id,$2::text)`, id, scopeID).
		Scan(&item.ID, &item.ScopeID, &item.Source, &item.Name, &item.Description, &tags, &config, &item.Status, &item.CreatedBy, &item.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return ExpertGroup{}, authorization.ErrForbidden
	}
	if err != nil {
		return ExpertGroup{}, err
	}
	if err := json.Unmarshal(tags, &item.Tags); err != nil {
		return ExpertGroup{}, err
	}
	if err := json.Unmarshal(config, &item.Config); err != nil {
		return ExpertGroup{}, err
	}
	return item, nil
}

func (s *expertCatalog) ResolveExpertGroupVersion(ctx context.Context, groupID, versionID string) (ExpertGroupVersion, error) {
	query := expertGroupVersionSelect + ` WHERE group_id=$1::text AND deleted_at IS NULL AND status='published'`
	if versionID != "" {
		query += ` AND id=$2::text`
	} else {
		query += ` ORDER BY version DESC LIMIT 1`
	}
	version, err := scanExpertGroupVersion(s.pool.QueryRow(ctx, query, groupID, versionID))
	if err != nil {
		return ExpertGroupVersion{}, err
	}
	version.Members, err = getExpertGroupMembers(ctx, s.pool, version.ID)
	return version, err
}

func (s *expertCatalog) ListExpertGroupsPage(ctx context.Context, scopeID, query string, page, pageSize int) (ExpertGroupPage, error) {
	paged := page != 0 || pageSize != 0
	if paged && (page < 1 || pageSize < 1 || pageSize > 200) {
		return ExpertGroupPage{}, invalid("page must be positive and page_size must be between 1 and 200")
	}
	where := ` WHERE g.deleted_at IS NULL AND resource_scope_contains(g.scope_id,$1::text)`
	args := []any{scopeID}
	for _, term := range strings.Fields(query) {
		args = append(args, "%"+term+"%")
		position := fmt.Sprint(len(args))
		where += ` AND (g.id ILIKE $` + position + ` OR g.name ILIKE $` + position + ` OR g.description ILIKE $` + position + ` OR g.tags::text ILIKE $` + position + ` OR g.config::text ILIKE $` + position + ` OR EXISTS (SELECT 1 FROM expert_group_versions v WHERE v.group_id=g.id AND v.deleted_at IS NULL AND v.config::text ILIKE $` + position + `))`
	}
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM expert_groups g`+where, args...).Scan(&total); err != nil {
		return ExpertGroupPage{}, fmt.Errorf("count expert groups: %w", err)
	}
	queryText := `SELECT g.id::text,g.scope_id::text,g.source,g.name,COALESCE(v.config->>'description',g.description),g.tags,COALESCE(v.config,g.config),g.status,COALESCE(g.created_by,''),COALESCE(g.updated_by,'') FROM expert_groups g LEFT JOIN LATERAL (SELECT config FROM expert_group_versions WHERE group_id=g.id AND status='published' AND deleted_at IS NULL ORDER BY version DESC LIMIT 1) v ON true` + where + ` ORDER BY g.name,g.id`
	queryArgs := append([]any{}, args...)
	if paged {
		queryText += ` LIMIT $` + fmt.Sprint(len(args)+1) + ` OFFSET $` + fmt.Sprint(len(args)+2)
		queryArgs = append(queryArgs, pageSize, (page-1)*pageSize)
	}
	rows, err := s.pool.Query(ctx, queryText, queryArgs...)
	if err != nil {
		return ExpertGroupPage{}, fmt.Errorf("list expert groups page: %w", err)
	}
	defer rows.Close()
	items := make([]ExpertGroup, 0)
	for rows.Next() {
		item, err := scanExpertGroup(rows)
		if err != nil {
			return ExpertGroupPage{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return ExpertGroupPage{}, err
	}
	if page == 0 {
		page, pageSize = 1, len(items)
	}
	return ExpertGroupPage{Items: items, Page: page, PageSize: pageSize, Total: total}, nil
}

func (s *expertCatalog) GetExpertGroup(ctx context.Context, id string) (ExpertGroup, error) {
	return scanExpertGroup(s.pool.QueryRow(ctx, `SELECT id::text,scope_id::text,source,name,description,tags,config,status,COALESCE(created_by,''),COALESCE(updated_by,'') FROM expert_groups WHERE id=$1::text AND deleted_at IS NULL`, id))
}

func (s *expertCatalog) CreateExpertGroup(ctx context.Context, input ExpertGroupInput) (ExpertGroup, error) {
	tags, err := json.Marshal(input.Tags)
	if err != nil {
		return ExpertGroup{}, fmt.Errorf("encode expert group tags: %w", err)
	}
	config, err := json.Marshal(input.Config)
	if err != nil {
		return ExpertGroup{}, fmt.Errorf("encode expert group config: %w", err)
	}
	var id string
	if err := s.pool.QueryRow(ctx, `INSERT INTO expert_groups(id,scope_id,source,name,description,tags,config,status,created_by,updated_by)
	VALUES($1,$2::text,'user',$3,$4,$5::jsonb,$6::jsonb,$7,NULLIF($8,'')::text,NULLIF($8,'')::text) RETURNING id::text`, input.ID, input.ScopeID, input.Name, input.Description, tags, config, input.Status, authorization.ActorID(ctx)).Scan(&id); err != nil {
		return ExpertGroup{}, mapStoreError(err)
	}
	return s.GetExpertGroup(ctx, id)
}

func (s *expertCatalog) UpdateExpertGroup(ctx context.Context, id string, patch ExpertGroupPatch) (ExpertGroup, error) {
	set, args := make([]string, 0, 4), make([]any, 0, 5)
	if patch.Description != nil {
		set, args = append(set, "description=$1"), append(args, *patch.Description)
	}
	if patch.Tags != nil {
		encoded, err := json.Marshal(*patch.Tags)
		if err != nil {
			return ExpertGroup{}, fmt.Errorf("encode expert group tags: %w", err)
		}
		set, args = append(set, fmt.Sprintf("tags=$%d::jsonb", len(args)+1)), append(args, encoded)
	}
	if patch.Status != nil {
		set, args = append(set, fmt.Sprintf("status=$%d", len(args)+1)), append(args, *patch.Status)
	}
	if len(set) == 0 {
		return s.GetExpertGroup(ctx, id)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ExpertGroup{}, err
	}
	defer tx.Rollback(ctx)
	if err = capability.Lock(ctx, tx); err != nil {
		return ExpertGroup{}, err
	}
	if patch.Status != nil && *patch.Status == "disabled" {
		var currentStatus string
		if err = tx.QueryRow(ctx, `SELECT status FROM expert_groups WHERE id=$1::text AND deleted_at IS NULL FOR UPDATE`, id).Scan(&currentStatus); err != nil {
			return ExpertGroup{}, mapStoreError(err)
		}
		if currentStatus != "disabled" {
			var referenced bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM capability_reference_sources WHERE target_kind='expert_group' AND object_id=$1::text AND kind<>'execution')`, id).Scan(&referenced); err != nil {
				return ExpertGroup{}, err
			}
			if referenced {
				return ExpertGroup{}, &capability.ReferencedError{}
			}
		}
	}
	set = append(set, fmt.Sprintf("updated_by=NULLIF($%d,'')::text", len(args)+1))
	args = append(args, authorization.ActorID(ctx))
	args = append(args, id)
	query := `UPDATE expert_groups SET ` + strings.Join(set, ", ") + `,updated_at=now() WHERE id=$` + fmt.Sprint(len(args)) + `::text AND source<>'built-in' AND deleted_at IS NULL`
	tag, err := tx.Exec(ctx, query, args...)
	if err != nil {
		return ExpertGroup{}, mapStoreError(err)
	}
	if tag.RowsAffected() == 0 {
		return ExpertGroup{}, ErrNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return ExpertGroup{}, err
	}
	return s.GetExpertGroup(ctx, id)
}

func (s *expertCatalog) ValidateExpertGroupMembers(ctx context.Context, scopeID string, members []ExpertGroupMember) error {
	for _, member := range members {
		var valid bool
		err := s.pool.QueryRow(ctx, `SELECT EXISTS(
 SELECT 1 FROM experts e JOIN expert_versions v ON v.expert_id=e.id
 WHERE e.id=$1::text AND v.id=$2::text AND e.deleted_at IS NULL AND e.status='active'
   AND v.status='published' AND v.deleted_at IS NULL AND resource_scope_contains(e.scope_id,$3::text))`, member.ExpertID, member.ExpertVersionID, scopeID).Scan(&valid)
		if err != nil {
			return mapStoreError(err)
		}
		if !valid {
			return invalid("Expert group member is unavailable in its scope")
		}
	}
	return nil
}

func (s *expertCatalog) CreateExpertGroupVersion(ctx context.Context, groupID string, config map[string]any, members []ExpertGroupMember, actorID string) (ExpertGroupVersion, error) {
	encoded, err := json.Marshal(config)
	if err != nil {
		return ExpertGroupVersion{}, invalid("Expert group config is invalid")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ExpertGroupVersion{}, fmt.Errorf("begin expert group version: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, groupID); err != nil {
		return ExpertGroupVersion{}, fmt.Errorf("lock expert group versions: %w", err)
	}
	var version int
	if err = tx.QueryRow(ctx, `SELECT COALESCE(max(version),0)+1 FROM expert_group_versions WHERE group_id=$1::text`, groupID).Scan(&version); err != nil {
		return ExpertGroupVersion{}, err
	}
	var requested struct {
		Version int `json:"version"`
	}
	if err = json.Unmarshal(encoded, &requested); err != nil || requested.Version != version {
		return ExpertGroupVersion{}, invalid("expert group version must be the next sequential version")
	}
	var versionID string
	if err = tx.QueryRow(ctx, `INSERT INTO expert_group_versions(group_id,version,config,status,created_by,updated_by)
	VALUES($1::text,$2,$3::jsonb,'draft',NULLIF($4,'')::text,NULLIF($4,'')::text)
	RETURNING id::text`, groupID, version, encoded, actorID).Scan(&versionID); err != nil {
		return ExpertGroupVersion{}, mapStoreError(err)
	}
	for _, member := range members {
		if _, err = tx.Exec(ctx, `INSERT INTO expert_group_members(group_version_id,position,expert_id,expert_version_id,responsibility)
 VALUES($1::text,$2,$3::text,$4::text,$5)`, versionID, member.Position, member.ExpertID, member.ExpertVersionID, member.Responsibility); err != nil {
			return ExpertGroupVersion{}, mapStoreError(err)
		}
	}
	item, err := getExpertGroupVersion(ctx, tx, versionID)
	if err != nil {
		return ExpertGroupVersion{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return ExpertGroupVersion{}, fmt.Errorf("commit expert group version: %w", err)
	}
	return item, nil
}

func (s *expertCatalog) ListExpertGroupVersions(ctx context.Context, groupID string) ([]ExpertGroupVersion, error) {
	rows, err := s.pool.Query(ctx, expertGroupVersionSelect+` WHERE group_id=$1::text AND deleted_at IS NULL ORDER BY version DESC`, groupID)
	if err != nil {
		return nil, fmt.Errorf("list expert group versions: %w", err)
	}
	defer rows.Close()
	items := make([]ExpertGroupVersion, 0)
	for rows.Next() {
		item, err := scanExpertGroupVersion(rows)
		if err != nil {
			return nil, err
		}
		item.Members, err = getExpertGroupMembers(ctx, s.pool, item.ID)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *expertCatalog) PublishExpertGroupVersion(ctx context.Context, groupID, versionID string) (ExpertGroupVersion, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ExpertGroupVersion{}, fmt.Errorf("begin expert group publish: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, groupID); err != nil {
		return ExpertGroupVersion{}, err
	}
	var latestID string
	var latestVersion, publishedVersion int
	if err = tx.QueryRow(ctx, `SELECT id::text,version FROM expert_group_versions WHERE group_id=$1::text AND deleted_at IS NULL ORDER BY version DESC LIMIT 1`, groupID).Scan(&latestID, &latestVersion); err != nil {
		return ExpertGroupVersion{}, mapStoreError(err)
	}
	if latestID != versionID {
		return ExpertGroupVersion{}, invalid("only the newest expert group version can be published")
	}
	if err = tx.QueryRow(ctx, `SELECT COALESCE(max(version),0) FROM expert_group_versions WHERE group_id=$1::text AND status='published' AND deleted_at IS NULL`, groupID).Scan(&publishedVersion); err != nil {
		return ExpertGroupVersion{}, err
	}
	if latestVersion <= publishedVersion {
		return ExpertGroupVersion{}, invalid("expert group version must increase before publishing")
	}
	var members int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM expert_group_members WHERE group_version_id=$1::text`, versionID).Scan(&members); err != nil {
		return ExpertGroupVersion{}, mapStoreError(err)
	}
	if members == 0 {
		return ExpertGroupVersion{}, invalid("Expert group version must contain at least one member")
	}
	if tag, err := tx.Exec(ctx, `UPDATE expert_group_versions SET status='published',updated_by=NULLIF($3,'')::text,published_at=now() WHERE id=$1::text AND group_id=$2::text AND status IN ('draft','disabled')`, versionID, groupID, authorization.ActorID(ctx)); err != nil {
		return ExpertGroupVersion{}, mapStoreError(err)
	} else if tag.RowsAffected() == 0 {
		return ExpertGroupVersion{}, ErrNotFound
	}
	item, err := getExpertGroupVersion(ctx, tx, versionID)
	if err != nil {
		return ExpertGroupVersion{}, err
	}
	item.Members, err = getExpertGroupMembers(ctx, tx, item.ID)
	if err != nil {
		return ExpertGroupVersion{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return ExpertGroupVersion{}, fmt.Errorf("commit expert group publish: %w", err)
	}
	return item, nil
}

func (s *expertCatalog) DisableExpertGroupVersion(ctx context.Context, groupID, versionID string) (ExpertGroupVersion, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE expert_group_versions SET status='disabled' WHERE id=$1::text AND group_id=$2::text AND status<>'disabled'`, versionID, groupID)
	if err != nil {
		return ExpertGroupVersion{}, mapStoreError(err)
	}
	if tag.RowsAffected() == 0 {
		return ExpertGroupVersion{}, ErrNotFound
	}
	return getExpertGroupVersion(ctx, s.pool, versionID)
}

const expertGroupVersionSelect = `SELECT id::text,group_id::text,version,config,status,created_by::text,updated_by::text,created_at,published_at,revision FROM expert_group_versions`

type groupRowScanner interface{ Scan(...any) error }

func scanExpertGroup(row groupRowScanner) (ExpertGroup, error) {
	var item ExpertGroup
	var tags, config []byte
	if err := row.Scan(&item.ID, &item.ScopeID, &item.Source, &item.Name, &item.Description, &tags, &config, &item.Status, &item.CreatedBy, &item.UpdatedBy); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ExpertGroup{}, ErrNotFound
		}
		return ExpertGroup{}, err
	}
	if err := json.Unmarshal(tags, &item.Tags); err != nil {
		return ExpertGroup{}, fmt.Errorf("decode expert group tags: %w", err)
	}
	if err := json.Unmarshal(config, &item.Config); err != nil {
		return ExpertGroup{}, fmt.Errorf("decode expert group config: %w", err)
	}
	return item, nil
}

func scanExpertGroupVersion(row groupRowScanner) (ExpertGroupVersion, error) {
	var item ExpertGroupVersion
	var config []byte
	if err := row.Scan(&item.ID, &item.GroupID, &item.Version, &config, &item.Status, &item.CreatedBy, &item.UpdatedBy, &item.CreatedAt, &item.PublishedAt, &item.Revision); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ExpertGroupVersion{}, ErrNotFound
		}
		return ExpertGroupVersion{}, err
	}
	if err := json.Unmarshal(config, &item.Config); err != nil {
		return ExpertGroupVersion{}, fmt.Errorf("decode expert group version: %w", err)
	}
	return item, nil
}

func (s *expertCatalog) GetGroupVersion(ctx context.Context, groupID, id string) (ExpertGroupVersion, error) {
	v, err := getExpertGroupVersion(ctx, s.pool, id)
	if err != nil {
		return ExpertGroupVersion{}, err
	}
	if v.GroupID != groupID {
		return ExpertGroupVersion{}, ErrNotFound
	}
	v.Members, err = getExpertGroupMembers(ctx, s.pool, id)
	return v, err
}
func getExpertGroupVersion(ctx context.Context, query interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id string) (ExpertGroupVersion, error) {
	return scanExpertGroupVersion(query.QueryRow(ctx, expertGroupVersionSelect+` WHERE id=$1::text AND deleted_at IS NULL`, id))
}

func getExpertGroupMembers(ctx context.Context, query interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, versionID string) ([]ExpertGroupMember, error) {
	rows, err := query.Query(ctx, `SELECT position,expert_id::text,expert_version_id::text,responsibility FROM expert_group_members WHERE group_version_id=$1::text ORDER BY position`, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	members := make([]ExpertGroupMember, 0)
	for rows.Next() {
		var member ExpertGroupMember
		if err := rows.Scan(&member.Position, &member.ExpertID, &member.ExpertVersionID, &member.Responsibility); err != nil {
			return nil, err
		}
		members = append(members, member)
	}
	return members, rows.Err()
}
