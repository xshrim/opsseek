package authorization

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const bootstrapAdvisoryLockID int64 = 0x4f50534b42535452

type store struct {
	pool  *pgxpool.Pool
	cache ScopeCache
}

var _ Store = (*store)(nil)

func NewStore(pool *pgxpool.Pool, cache ScopeCache) Store {
	return &store{pool: pool, cache: cache}
}

func (s *store) ResolveScopes(ctx context.Context, subject Subject, permission Permission) (ScopeFilter, error) {
	return s.resolveCached(ctx, subject, permission, false)
}

func accessKey(permission Permission, resource bool) Permission {
	if resource {
		return "access/" + permission
	}
	return permission
}

func (s *store) resolveCached(ctx context.Context, subject Subject, permission Permission, resource bool) (ScopeFilter, error) {
	if s.cache == nil {
		return s.resolveAccess(ctx, subject, permission, resource)
	}
	key := accessKey(permission, resource)
	var revision int64
	if pg, ok := s.cache.(*PostgresScopeCache); ok {
		rev, filter, hit, err := pg.GetCurrent(ctx, subject.UserID, key)
		if err == nil {
			if hit && filter.SubjectID == subject.UserID && filter.Permission == permission {
				return filter, nil
			}
			revision = rev
		}
	}
	if revision == 0 {
		if err := s.pool.QueryRow(ctx, "SELECT revision FROM authorization_revision WHERE id=true").Scan(&revision); err != nil {
			return ScopeFilter{}, err
		}
	}
	cacheKey := fmt.Sprintf("opsseek:authorization:%d:%s:%s", revision, subject.UserID, key)
	if _, pg := s.cache.(*PostgresScopeCache); !pg {
		if filter, hit, err := s.cache.Get(ctx, cacheKey); err == nil && hit && filter.SubjectID == subject.UserID && filter.Permission == permission {
			return filter, nil
		}
	}
	filter, err := s.resolveAccess(ctx, subject, permission, resource)
	if err == nil {
		_ = s.cache.Set(ctx, cacheKey, filter, authorizationCacheTTL)
	}
	return filter, err
}

// The actor is $1. A nil $2 resolves all permissions for a batch of grant checks.
const effectiveGrants = `
		WITH RECURSIVE active_ancestors(scope_id, ancestor_id, ancestor_status, ancestor_deleted_at) AS (
			SELECT id, id, status, deleted_at
			  FROM scopes
			 UNION ALL
			SELECT chain.scope_id, parent.id, parent.status, parent.deleted_at
			  FROM active_ancestors chain
			  JOIN scopes current_scope ON current_scope.id = chain.ancestor_id
			  JOIN scopes parent ON parent.id = current_scope.parent_scope_id
		), eligible(scope_id) AS (
			SELECT scope.id
			  FROM scopes scope
			 WHERE scope.status = 'active'
			   AND scope.deleted_at IS NULL
			   AND NOT EXISTS (
					SELECT 1
					  FROM active_ancestors chain
					 WHERE chain.scope_id = scope.id
					   AND (chain.ancestor_status <> 'active' OR chain.ancestor_deleted_at IS NOT NULL)
				)
		), granted(scope_id,permission) AS (
			SELECT scope.id,role_permission.permission
			  FROM role_bindings binding
			  JOIN roles role ON role.id = binding.role_id
			  JOIN role_permissions role_permission ON role_permission.role_id = role.id
			  JOIN scopes scope ON scope.id = binding.scope_id
			  JOIN eligible ON eligible.scope_id = scope.id
			 WHERE (
				binding.subject_type = 'user'
			   AND EXISTS (
					SELECT 1 FROM users
					 WHERE users.id = binding.subject_id
					   AND users.id = $1::text
					   AND users.status = 'active'
					   AND users.deleted_at IS NULL
				)
			    OR binding.subject_type = 'group'
			   AND EXISTS (
					SELECT 1
					  FROM group_members member
					  JOIN groups group_record ON group_record.id = member.group_id
					  JOIN users ON users.id = member.user_id
					 WHERE member.group_id = binding.subject_id
					   AND member.user_id = $1::text
					   AND group_record.status = 'active'
					   AND group_record.deleted_at IS NULL
					   AND users.status = 'active'
					   AND users.deleted_at IS NULL
				)
			   )
			   AND ($2::text IS NULL OR role_permission.permission = $2)
			   AND scope.status = 'active'
			   AND scope.deleted_at IS NULL
			 UNION
			SELECT child.id,parent.permission
			  FROM scopes child
			  JOIN granted parent ON parent.scope_id = child.parent_scope_id
			  JOIN eligible ON eligible.scope_id = child.id
		)`

func (s *store) resolveAccess(ctx context.Context, subject Subject, permission Permission, resource bool) (ScopeFilter, error) {
	var filter ScopeFilter
	filter.SubjectID, filter.Permission = subject.UserID, permission
	err := s.pool.QueryRow(ctx, effectiveGrants+`, visible(scope_id) AS (
			SELECT scope_id FROM granted
			 UNION
			SELECT scope.parent_scope_id
			  FROM scopes scope
			  JOIN visible child ON child.scope_id = scope.id
			 WHERE ($2 = 'organization:read' OR $3) AND scope.parent_scope_id IS NOT NULL
		)
		SELECT ARRAY(SELECT scope_id::text FROM visible ORDER BY scope_id),
		       CASE WHEN $4 THEN ARRAY(SELECT DISTINCT binding.resource_id::text
		  FROM resource_role_bindings binding
		  JOIN resource_roles role ON role.id = binding.role_id
		  JOIN resource_role_permissions role_permission ON role_permission.role_id = role.id
		  JOIN resources resource ON resource.id = binding.resource_id AND resource.deleted_at IS NULL
		 WHERE role_permission.permission = $2
		   AND resource.scope_id IN (SELECT scope_id FROM eligible)
		   AND (
			(binding.subject_type = 'user' AND binding.subject_id = $1::text
			 AND EXISTS (SELECT 1 FROM users WHERE id = $1::text AND status = 'active' AND deleted_at IS NULL))
			 OR
			(binding.subject_type = 'group' AND EXISTS (
				SELECT 1 FROM group_members member
				JOIN groups group_record ON group_record.id = member.group_id
				JOIN users user_record ON user_record.id = member.user_id
				WHERE member.group_id = binding.subject_id AND member.user_id = $1::text
				  AND group_record.status = 'active' AND group_record.deleted_at IS NULL
				  AND user_record.status = 'active' AND user_record.deleted_at IS NULL
			))
		   )
		 ORDER BY binding.resource_id::text) ELSE '{}'::text[] END`, subject.UserID, string(permission), resource && (permission == ResourceRead || permission == ResourceUse), resource).Scan(&filter.ScopeIDs, &filter.ResourceIDs)
	if err != nil {
		return ScopeFilter{}, fmt.Errorf("resolve authorization: %w", err)
	}
	return filter, nil
}

func (s *store) ResolveResourceAccess(ctx context.Context, subject Subject, permission Permission) (ResourceFilter, error) {
	filter, err := s.resolveCached(ctx, subject, permission, true)
	return ResourceFilter(filter), err
}

func (s *store) EnsureBootstrapAdmin(ctx context.Context, userID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin bootstrap role binding: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", bootstrapAdvisoryLockID); err != nil {
		return fmt.Errorf("lock bootstrap role binding: %w", err)
	}
	var users int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM users WHERE deleted_at IS NULL").Scan(&users); err != nil {
		return fmt.Errorf("count bootstrap users: %w", err)
	}
	if users != 1 {
		return ErrBootstrapNotAllowed
	}
	var platformScopeID string
	if err := tx.QueryRow(ctx, `
		SELECT scope.id::text
		  FROM platforms platform
		  JOIN scopes scope ON scope.id = platform.scope_id
			 WHERE platform.id = 'default' AND platform.deleted_at IS NULL
		   AND scope.deleted_at IS NULL`).Scan(&platformScopeID); err != nil {
		return mapStoreError(err)
	}
	var roleID string
	if err := tx.QueryRow(ctx, "SELECT id::text FROM roles WHERE name = 'PlatformAdmin' AND builtin").Scan(&roleID); err != nil {
		return mapStoreError(err)
	}
	var onlyUserID string
	if err := tx.QueryRow(ctx, "SELECT id::text FROM users WHERE deleted_at IS NULL").Scan(&onlyUserID); err != nil {
		return fmt.Errorf("find bootstrap user: %w", err)
	}
	if onlyUserID != userID {
		return ErrBootstrapNotAllowed
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO role_bindings (subject_type, subject_id, role_id, scope_id)
		VALUES ('user', $1::text, $2::text, $3::text)
		ON CONFLICT (subject_type, subject_id, role_id, scope_id) DO NOTHING`, userID, roleID, platformScopeID); err != nil {
		return mapStoreError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit bootstrap role binding: %w", err)
	}
	return nil
}

func mapStoreError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrBootstrapNotAllowed
	}
	return err
}
