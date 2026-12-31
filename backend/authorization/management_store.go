package authorization

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type managementStore struct {
	pool *pgxpool.Pool
}

var _ ManagementStore = (*managementStore)(nil)

func NewManagementStore(pool *pgxpool.Pool) ManagementStore {
	return &managementStore{pool: pool}
}

func (s *managementStore) CreateGroup(ctx context.Context, input CreateGroupInput) (Group, error) {
	var group Group
	err := s.pool.QueryRow(ctx, `
		INSERT INTO groups (scope_id, name, description,created_by,updated_by)
		VALUES ($1::text, $2, $3,NULLIF($4,'')::text,NULLIF($4,'')::text)
		RETURNING id::text, scope_id::text, name, description, status, created_at, updated_at,COALESCE(created_by,''),COALESCE(updated_by,'')`,
		input.ScopeID, input.Name, input.Description, ActorID(ctx)).
		Scan(&group.ID, &group.ScopeID, &group.Name, &group.Description, &group.Status, &group.CreatedAt, &group.UpdatedAt, &group.CreatedBy, &group.UpdatedBy)
	return group, mapManagementError(err)
}

func (s *managementStore) ListGroups(ctx context.Context, scopeIDs []string) ([]Group, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, scope_id::text, name, description, status, created_at, updated_at,COALESCE(created_by,''),COALESCE(updated_by,''),
		       ARRAY(SELECT gm.user_id FROM group_members gm WHERE gm.group_id = g.id ORDER BY gm.created_at, gm.user_id)
		  FROM groups g
		 WHERE deleted_at IS NULL AND scope_id = ANY($1::text[])
		 ORDER BY name, id`, scopeIDs)
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	defer rows.Close()
	groups := make([]Group, 0)
	for rows.Next() {
		var group Group
		if err := rows.Scan(&group.ID, &group.ScopeID, &group.Name, &group.Description, &group.Status, &group.CreatedAt, &group.UpdatedAt, &group.CreatedBy, &group.UpdatedBy, &group.MemberIDs); err != nil {
			return nil, fmt.Errorf("scan group: %w", err)
		}
		groups = append(groups, group)
	}
	return groups, rows.Err()
}

func (s *managementStore) GetGroup(ctx context.Context, groupID string) (Group, error) {
	var group Group
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, scope_id::text, name, description, status, created_at, updated_at,COALESCE(created_by,''),COALESCE(updated_by,'')
		  FROM groups WHERE id = $1::text AND deleted_at IS NULL`, groupID).
		Scan(&group.ID, &group.ScopeID, &group.Name, &group.Description, &group.Status, &group.CreatedAt, &group.UpdatedAt, &group.CreatedBy, &group.UpdatedBy)
	return group, mapManagementError(err)
}

func (s *managementStore) UpdateGroup(ctx context.Context, groupID string, input UpdateGroupInput) (Group, error) {
	current, err := s.GetGroup(ctx, groupID)
	if err != nil {
		return Group{}, err
	}
	if input.Name != nil {
		current.Name = *input.Name
	}
	if input.Description != nil {
		current.Description = *input.Description
	}
	if input.Status != nil {
		current.Status = *input.Status
	}
	var group Group
	err = s.pool.QueryRow(ctx, `
		UPDATE groups
		   SET name = $2, description = $3, status = $4,updated_by=NULLIF($5,'')::text, updated_at = now()
		 WHERE id = $1::text AND deleted_at IS NULL
		RETURNING id::text, scope_id::text, name, description, status, created_at, updated_at,COALESCE(created_by,''),COALESCE(updated_by,'')`,
		groupID, current.Name, current.Description, current.Status, ActorID(ctx)).
		Scan(&group.ID, &group.ScopeID, &group.Name, &group.Description, &group.Status, &group.CreatedAt, &group.UpdatedAt, &group.CreatedBy, &group.UpdatedBy)
	return group, mapManagementError(err)
}

func (s *managementStore) DeleteGroup(ctx context.Context, groupID string) error {
	command, err := s.pool.Exec(ctx, `UPDATE groups SET deleted_at = now(), updated_at = now() WHERE id = $1::text AND deleted_at IS NULL`, groupID)
	if err != nil {
		return fmt.Errorf("delete group: %w", err)
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *managementStore) AddGroupMember(ctx context.Context, groupID, userID, createdBy string) (GroupMember, error) {
	var member GroupMember
	err := s.pool.QueryRow(ctx, `
		INSERT INTO group_members (group_id, user_id, created_by)
		SELECT $1::text, users.id, $3::text
		  FROM users
		 WHERE users.id = $2::text AND users.status = 'active' AND users.deleted_at IS NULL
		RETURNING group_id::text, user_id::text, created_at`, groupID, userID, createdBy).
		Scan(&member.GroupID, &member.UserID, &member.CreatedAt)
	return member, mapManagementError(err)
}

func (s *managementStore) RemoveGroupMember(ctx context.Context, groupID, userID string) error {
	command, err := s.pool.Exec(ctx, `DELETE FROM group_members WHERE group_id = $1::text AND user_id = $2::text`, groupID, userID)
	if err != nil {
		return fmt.Errorf("remove group member: %w", err)
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *managementStore) ListGroupMembers(ctx context.Context, groupID string) ([]GroupMember, error) {
	rows, err := s.pool.Query(ctx, `SELECT group_id::text, user_id::text, created_at FROM group_members WHERE group_id = $1::text ORDER BY created_at, user_id`, groupID)
	if err != nil {
		return nil, fmt.Errorf("list group members: %w", err)
	}
	defer rows.Close()
	members := make([]GroupMember, 0)
	for rows.Next() {
		var member GroupMember
		if err := rows.Scan(&member.GroupID, &member.UserID, &member.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan group member: %w", err)
		}
		members = append(members, member)
	}
	return members, rows.Err()
}

// Filter before counting, then check direct and inherited roles only for the
// selected users. A single-user mutation uses the same grant rules as the list.
func (s *managementStore) ListManagedUsers(ctx context.Context, q ManagedUserQuery) ([]ManagedUser, int64, error) {
	var total int64
	var items []ManagedUser
	err := s.pool.QueryRow(ctx, effectiveGrants+`,
 visible AS (
   SELECT u.id,u.created_at FROM users u
   WHERE u.deleted_at IS NULL AND ($3 OR u.id IN (
     SELECT subject_id FROM role_bindings WHERE subject_type='user' AND scope_id=ANY($4::text[])
     UNION ALL
     SELECT m.user_id FROM group_members m JOIN groups g ON g.id=m.group_id
     WHERE g.scope_id=ANY($4::text[]) AND g.status='active' AND g.deleted_at IS NULL
   ))
   AND ($5='' OR u.id=$5)
   AND ($6='' OR strpos(lower(concat_ws(' ',u.id,u.name,u.email,u.phone)),lower($6))>0)
 ), selected AS (
   SELECT id FROM visible ORDER BY created_at,id LIMIT $7 OFFSET $8
 ), assigned AS (
   SELECT s.id,b.role_id,b.scope_id FROM selected s
   JOIN role_bindings b ON b.subject_type='user' AND b.subject_id=s.id
   UNION ALL
   SELECT s.id,b.role_id,b.scope_id FROM selected s
   JOIN group_members m ON m.user_id=s.id
   JOIN groups g ON g.id=m.group_id AND g.status='active' AND g.deleted_at IS NULL
   JOIN role_bindings b ON b.subject_type='group' AND b.subject_id=g.id
 ), blocked AS (
   SELECT a.id FROM assigned a
   JOIN scopes sc ON sc.id=a.scope_id AND sc.deleted_at IS NULL
   JOIN roles r ON r.id=a.role_id
   LEFT JOIN role_permissions rp ON rp.role_id=a.role_id
   WHERE sc.scope_type<>r.scope_type OR NOT EXISTS (
     SELECT 1 FROM granted WHERE scope_id=a.scope_id AND permission=$9
   ) OR (rp.permission IS NOT NULL AND NOT EXISTS (
     SELECT 1 FROM granted WHERE scope_id=a.scope_id AND permission=rp.permission
   ))
 ), page AS (
    SELECT u.id,COALESCE(u.email,'') AS email,COALESCE(u.phone,'') AS phone,u.name,u.status,
      u.must_change_password,u.created_at,u.updated_at,u.created_by,u.updated_by,
      u.id<>$1 AND ($3 OR u.id NOT IN (SELECT id FROM blocked)) AS can_manage
    FROM selected JOIN users u USING(id)
 )
 SELECT (SELECT count(*) FROM visible),COALESCE(jsonb_agg(page ORDER BY created_at,id),'[]') FROM page
 `, q.ActorID, nil, q.Admin, q.ScopeIDs, q.UserID, q.Search, q.Limit, q.Offset, string(MemberGrant)).Scan(&total, &items)
	if err != nil {
		return nil, 0, fmt.Errorf("list managed users: %w", err)
	}
	return items, total, nil
}

func (s *managementStore) ListRoles(ctx context.Context) ([]RoleDefinition, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT role.id::text, role.name, role.scope_type, role.builtin,
		       COALESCE(array_agg(role_permission.permission ORDER BY role_permission.permission) FILTER (WHERE role_permission.permission IS NOT NULL), '{}')
		  FROM roles role
		  LEFT JOIN role_permissions role_permission ON role_permission.role_id = role.id
		 GROUP BY role.id ORDER BY role.scope_type, role.name`)
	if err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	defer rows.Close()
	roles := make([]RoleDefinition, 0)
	for rows.Next() {
		var role RoleDefinition
		var permissions []string
		if err := rows.Scan(&role.ID, &role.Name, &role.ScopeType, &role.Builtin, &permissions); err != nil {
			return nil, fmt.Errorf("scan role: %w", err)
		}
		for _, permission := range permissions {
			role.Permissions = append(role.Permissions, Permission(permission))
		}
		roles = append(roles, role)
	}
	return roles, rows.Err()
}

func (s *managementStore) ScopeType(ctx context.Context, scopeID string) (string, error) {
	var scopeType string
	if err := s.pool.QueryRow(ctx, `
		SELECT scope_type FROM scopes
		 WHERE id = $1::text AND status = 'active' AND deleted_at IS NULL`, scopeID).Scan(&scopeType); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("get scope type: %w", err)
	}
	return scopeType, nil
}

func (s *managementStore) ListActiveScopeIDs(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		WITH RECURSIVE scope_chain(scope_id, ancestor_id, ancestor_status, ancestor_deleted_at) AS (
			SELECT id, id, status, deleted_at FROM scopes
			UNION ALL
			SELECT chain.scope_id, parent.id, parent.status, parent.deleted_at
			  FROM scope_chain chain
			  JOIN scopes current_scope ON current_scope.id = chain.ancestor_id
			  JOIN scopes parent ON parent.id = current_scope.parent_scope_id
		)
		SELECT scope.id::text
		  FROM scopes scope
		 WHERE scope.status = 'active' AND scope.deleted_at IS NULL
		   AND NOT EXISTS (
			SELECT 1 FROM scope_chain chain
			 WHERE chain.scope_id = scope.id
			   AND (chain.ancestor_status <> 'active' OR chain.ancestor_deleted_at IS NOT NULL)
		 )
		 ORDER BY scope.id`)
	if err != nil {
		return nil, fmt.Errorf("list active scopes: %w", err)
	}
	defer rows.Close()
	scopeIDs := make([]string, 0)
	for rows.Next() {
		var scopeID string
		if err := rows.Scan(&scopeID); err != nil {
			return nil, fmt.Errorf("scan active scope: %w", err)
		}
		scopeIDs = append(scopeIDs, scopeID)
	}
	return scopeIDs, rows.Err()
}

func (s *managementStore) ListUserRoleBindings(ctx context.Context, userID string) ([]RoleBinding, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT binding.id::text, binding.subject_type, binding.subject_id::text,
		       role.id::text, role.name, binding.scope_id::text, scope.scope_type,
		       binding.created_at
		  FROM role_bindings binding
		  JOIN roles role ON role.id = binding.role_id
		  JOIN scopes scope ON scope.id = binding.scope_id
		 WHERE scope.deleted_at IS NULL
		   AND (
			(binding.subject_type = 'user' AND binding.subject_id = $1::text)
			OR (binding.subject_type = 'group' AND EXISTS (
				SELECT 1 FROM group_members member
				JOIN groups group_record ON group_record.id = member.group_id
				WHERE member.group_id = binding.subject_id
				  AND member.user_id = $1::text
				  AND group_record.status = 'active'
				  AND group_record.deleted_at IS NULL
			))
		   )
		 ORDER BY binding.created_at, binding.id`, userID)
	if err != nil {
		return nil, fmt.Errorf("list user role bindings: %w", err)
	}
	defer rows.Close()
	bindings := make([]RoleBinding, 0)
	for rows.Next() {
		var binding RoleBinding
		if err := rows.Scan(&binding.ID, &binding.SubjectType, &binding.SubjectID, &binding.RoleID, &binding.RoleName, &binding.ScopeID, &binding.ScopeType, &binding.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan user role binding: %w", err)
		}
		bindings = append(bindings, binding)
	}
	return bindings, rows.Err()
}

func (s *managementStore) GetRole(ctx context.Context, roleID string) (RoleDefinition, error) {
	roles, err := s.ListRoles(ctx)
	if err != nil {
		return RoleDefinition{}, err
	}
	for _, role := range roles {
		if role.ID == roleID {
			return role, nil
		}
	}
	return RoleDefinition{}, ErrInvalidRole
}

func (s *managementStore) CreateRoleBinding(ctx context.Context, input GrantRoleInput) (RoleBinding, error) {
	var binding RoleBinding
	err := s.pool.QueryRow(ctx, `
		INSERT INTO role_bindings (subject_type, subject_id, role_id, scope_id)
		VALUES ($1, $2::text, $3::text, $4::text)
		RETURNING id::text, subject_type, subject_id::text, role_id::text, scope_id::text, created_at`,
		input.SubjectType, input.SubjectID, input.RoleID, input.ScopeID).
		Scan(&binding.ID, &binding.SubjectType, &binding.SubjectID, &binding.RoleID, &binding.ScopeID, &binding.CreatedAt)
	if err != nil {
		return RoleBinding{}, mapManagementError(err)
	}
	full, err := s.GetRoleBinding(ctx, binding.ID)
	return full, err
}

func (s *managementStore) ListRoleBindings(ctx context.Context, scopeIDs []string) ([]RoleBinding, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT binding.id::text, binding.subject_type, binding.subject_id::text, binding.role_id::text,
		       role.name, binding.scope_id::text, scope.scope_type, binding.created_at
		  FROM role_bindings binding
		  JOIN roles role ON role.id = binding.role_id
		  JOIN scopes scope ON scope.id = binding.scope_id
		 WHERE binding.scope_id = ANY($1::text[])
		 ORDER BY binding.created_at DESC, binding.id`, scopeIDs)
	if err != nil {
		return nil, fmt.Errorf("list role bindings: %w", err)
	}
	defer rows.Close()
	return scanRoleBindings(rows)
}

func (s *managementStore) GetRoleBinding(ctx context.Context, bindingID string) (RoleBinding, error) {
	var binding RoleBinding
	err := s.pool.QueryRow(ctx, `
		SELECT binding.id::text, binding.subject_type, binding.subject_id::text, binding.role_id::text,
		       role.name, binding.scope_id::text, scope.scope_type, binding.created_at
		  FROM role_bindings binding
		  JOIN roles role ON role.id = binding.role_id
		  JOIN scopes scope ON scope.id = binding.scope_id
		 WHERE binding.id = $1::text`, bindingID).
		Scan(&binding.ID, &binding.SubjectType, &binding.SubjectID, &binding.RoleID, &binding.RoleName, &binding.ScopeID, &binding.ScopeType, &binding.CreatedAt)
	return binding, mapManagementError(err)
}

func (s *managementStore) DeleteRoleBinding(ctx context.Context, bindingID string) error {
	command, err := s.pool.Exec(ctx, `DELETE FROM role_bindings WHERE id = $1::text`, bindingID)
	if err != nil {
		return fmt.Errorf("delete role binding: %w", err)
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *managementStore) IsPlatformAdmin(ctx context.Context, userID string) (bool, error) {
	return s.hasPlatformRole(ctx, userID, []string{"PlatformAdmin"})
}

func (s *managementStore) HasPlatformRole(ctx context.Context, userID string) (bool, error) {
	return s.hasPlatformRole(ctx, userID, []string{"PlatformAdmin", "PlatformOperator", "PlatformViewer", "PlatformNotificationChannelManager", "PlatformNotificationRuleManager"})
}

func (s *managementStore) hasPlatformRole(ctx context.Context, userID string, roleNames []string) (bool, error) {
	var allowed bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			  FROM role_bindings binding
			  JOIN roles role ON role.id = binding.role_id
			  JOIN scopes scope ON scope.id = binding.scope_id
			 WHERE binding.subject_type = 'user'
			   AND binding.subject_id = $1::text
			   AND role.name = ANY($2::text[])
			   AND scope.scope_type = 'platform'
			   AND scope.status = 'active' AND scope.deleted_at IS NULL
			   AND EXISTS (SELECT 1 FROM users WHERE users.id = $1::text AND users.status = 'active' AND users.deleted_at IS NULL)
			 UNION ALL
			SELECT 1
			  FROM role_bindings binding
			  JOIN roles role ON role.id = binding.role_id
			  JOIN scopes scope ON scope.id = binding.scope_id
			  JOIN group_members member ON member.group_id = binding.subject_id
			  JOIN groups group_record ON group_record.id = member.group_id
			 WHERE binding.subject_type = 'group'
			   AND member.user_id = $1::text
			   AND role.name = ANY($2::text[])
			   AND scope.scope_type = 'platform'
			   AND scope.status = 'active' AND scope.deleted_at IS NULL
			   AND group_record.status = 'active' AND group_record.deleted_at IS NULL
			   AND EXISTS (SELECT 1 FROM users WHERE users.id = $1::text AND users.status = 'active' AND users.deleted_at IS NULL)
		)`, userID, roleNames).Scan(&allowed)
	return allowed, err
}

func scanRoleBindings(rows pgx.Rows) ([]RoleBinding, error) {
	bindings := make([]RoleBinding, 0)
	for rows.Next() {
		var binding RoleBinding
		if err := rows.Scan(&binding.ID, &binding.SubjectType, &binding.SubjectID, &binding.RoleID, &binding.RoleName, &binding.ScopeID, &binding.ScopeType, &binding.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan role binding: %w", err)
		}
		bindings = append(bindings, binding)
	}
	return bindings, rows.Err()
}

func mapManagementError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var databaseError *pgconn.PgError
	if errors.As(err, &databaseError) {
		switch databaseError.Code {
		case "23505":
			return ErrConflict
		case "23503", "23514":
			return ErrNotFound
		}
	}
	return err
}
