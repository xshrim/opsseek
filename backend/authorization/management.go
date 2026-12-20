package authorization

import (
	"context"
	"errors"
	"strings"
	"time"

	"opsseek/backend/audit"
	"opsseek/backend/pagination"
)

type Group struct {
	MemberIDs   []string  `json:"member_ids,omitempty"`
	ID          string    `json:"id"`
	ScopeID     string    `json:"scope_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	CreatedBy   string    `json:"created_by,omitempty"`
	UpdatedBy   string    `json:"updated_by,omitempty"`
}

type GroupMember struct {
	GroupID   string    `json:"group_id"`
	UserID    string    `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

type RoleDefinition struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	ScopeType   string       `json:"scope_type"`
	Builtin     bool         `json:"builtin"`
	Permissions []Permission `json:"permissions"`
}

type RoleBinding struct {
	ID          string    `json:"id"`
	SubjectType string    `json:"subject_type"`
	SubjectID   string    `json:"subject_id"`
	RoleID      string    `json:"role_id"`
	RoleName    string    `json:"role_name"`
	ScopeID     string    `json:"scope_id"`
	ScopeType   string    `json:"scope_type"`
	CreatedAt   time.Time `json:"created_at"`
}

type ResourceRoleDefinition struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Builtin     bool         `json:"builtin"`
	Permissions []Permission `json:"permissions"`
}

type ResourceRoleBinding struct {
	ID           string    `json:"id"`
	SubjectType  string    `json:"subject_type"`
	SubjectID    string    `json:"subject_id"`
	RoleID       string    `json:"role_id"`
	RoleName     string    `json:"role_name"`
	ResourceID   string    `json:"resource_id"`
	ResourceName string    `json:"resource_name"`
	ResourceKind string    `json:"resource_kind"`
	ScopeID      string    `json:"scope_id"`
	CreatedAt    time.Time `json:"created_at"`
}

type CreateGroupInput struct {
	ScopeID     string
	Name        string
	Description string
}

type UpdateGroupInput struct {
	Name        *string
	Description *string
	Status      *string
}

type GrantRoleInput struct {
	SubjectType string
	SubjectID   string
	RoleID      string
	ScopeID     string
}

type GrantResourceRoleInput struct {
	SubjectType string
	SubjectID   string
	RoleID      string
	ResourceID  string
}

type ManagementStore interface {
	CreateGroup(context.Context, CreateGroupInput) (Group, error)
	ListGroups(context.Context, []string) ([]Group, error)
	GetGroup(context.Context, string) (Group, error)
	UpdateGroup(context.Context, string, UpdateGroupInput) (Group, error)
	DeleteGroup(context.Context, string) error
	AddGroupMember(context.Context, string, string, string) (GroupMember, error)
	RemoveGroupMember(context.Context, string, string) error
	ListGroupMembers(context.Context, string) ([]GroupMember, error)
	ListManagedUsers(context.Context, ManagedUserQuery) ([]ManagedUser, int64, error)
	ListRoles(context.Context) ([]RoleDefinition, error)
	GetRole(context.Context, string) (RoleDefinition, error)
	ScopeType(context.Context, string) (string, error)
	ListActiveScopeIDs(context.Context) ([]string, error)
	ListUserRoleBindings(context.Context, string) ([]RoleBinding, error)
	CreateRoleBinding(context.Context, GrantRoleInput) (RoleBinding, error)
	ListRoleBindings(context.Context, []string) ([]RoleBinding, error)
	GetRoleBinding(context.Context, string) (RoleBinding, error)
	DeleteRoleBinding(context.Context, string) error
	IsPlatformAdmin(context.Context, string) (bool, error)
	ListResourceRoles(context.Context) ([]ResourceRoleDefinition, error)
	GetResourceRole(context.Context, string) (ResourceRoleDefinition, error)
	CreateResourceRoleBinding(context.Context, GrantResourceRoleInput, string) (ResourceRoleBinding, error)
	ListResourceRoleBindings(context.Context, []string) ([]ResourceRoleBinding, error)
	GetResourceRoleBinding(context.Context, string) (ResourceRoleBinding, error)
	DeleteResourceRoleBinding(context.Context, string) error
	ResourceScope(context.Context, string) (string, error)
	SubjectHasScopeViewerRole(context.Context, string, string, string) (bool, error)
}

type ManagementService struct {
	store         ManagementStore
	authorization *Service
	auditor       audit.Logger
}

func NewManagementService(store ManagementStore, authorizationService *Service, auditor audit.Logger) *ManagementService {
	return &ManagementService{store: store, authorization: authorizationService, auditor: auditor}
}

func (s *ManagementService) CreateGroup(ctx context.Context, actorID string, input CreateGroupInput, event audit.Event) (Group, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	if input.ScopeID == "" || input.Name == "" || len([]rune(input.Name)) > 120 || len([]rune(input.Description)) > 500 {
		return Group{}, ErrInvalidInput
	}
	if err := s.authorizeScope(ctx, actorID, MemberGrant, input.ScopeID); err != nil {
		return Group{}, err
	}
	group, err := s.store.CreateGroup(ctx, input)
	if err != nil {
		return Group{}, err
	}
	return group, s.record(ctx, event, "group.create", group.ID, input.ScopeID, map[string]any{"name": group.Name})
}

func (s *ManagementService) ListGroups(ctx context.Context, actorID string) ([]Group, error) {
	filter, err := s.memberVisibilityFilter(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if len(filter.ScopeIDs) == 0 {
		return nil, ErrForbidden
	}
	return s.store.ListGroups(ctx, filter.ScopeIDs)
}

type ManagedUser struct {
	ID                 string    `json:"id"`
	Email              string    `json:"email"`
	Phone              string    `json:"phone"`
	Name               string    `json:"name"`
	Status             string    `json:"status"`
	MustChangePassword bool      `json:"must_change_password"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
	CreatedBy          string    `json:"created_by,omitempty"`
	UpdatedBy          string    `json:"updated_by,omitempty"`
	CanManage          bool      `json:"can_manage"`
}

type ManagedUserQuery struct {
	ActorID, UserID, Search string
	Admin                   bool
	ScopeIDs                []string
	Limit, Offset           int
}

func (s *ManagementService) ListManagedUsers(ctx context.Context, actorID string, search string, page, size int) ([]ManagedUser, int64, error) {
	if page < 1 || size < 1 || size > pagination.MaxLimit {
		return nil, 0, ErrInvalidInput
	}
	return s.managedUsers(ctx, ManagedUserQuery{ActorID: actorID, Search: strings.TrimSpace(search), Limit: size, Offset: (page - 1) * size})
}

func (s *ManagementService) managedUsers(ctx context.Context, q ManagedUserQuery) ([]ManagedUser, int64, error) {
	admin, err := s.store.IsPlatformAdmin(ctx, q.ActorID)
	if err != nil {
		return nil, 0, err
	}
	q.Admin = admin
	if !admin {
		filter, err := s.authorization.ScopeFilter(ctx, Subject{UserID: q.ActorID}, ResourceRead)
		if err != nil {
			return nil, 0, err
		}
		if len(filter.ScopeIDs) == 0 {
			return nil, 0, ErrForbidden
		}
		q.ScopeIDs = filter.ScopeIDs
	}
	return s.store.ListManagedUsers(ctx, q)
}

func (s *ManagementService) GetGroup(ctx context.Context, actorID, groupID string) (Group, error) {
	group, err := s.store.GetGroup(ctx, groupID)
	if err != nil {
		return Group{}, err
	}
	if err := s.authorizeScope(ctx, actorID, ResourceRead, group.ScopeID); err != nil {
		return Group{}, err
	}
	return group, nil
}

func (s *ManagementService) UpdateGroup(ctx context.Context, actorID, groupID string, input UpdateGroupInput, event audit.Event) (Group, error) {
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" || len([]rune(name)) > 120 {
			return Group{}, ErrInvalidInput
		}
		input.Name = &name
	}
	if input.Description != nil {
		description := strings.TrimSpace(*input.Description)
		if len([]rune(description)) > 500 {
			return Group{}, ErrInvalidInput
		}
		input.Description = &description
	}
	if input.Status != nil && *input.Status != "active" && *input.Status != "disabled" {
		return Group{}, ErrInvalidInput
	}
	group, err := s.GetGroup(ctx, actorID, groupID)
	if err != nil {
		return Group{}, err
	}
	if err := s.authorizeScope(ctx, actorID, MemberGrant, group.ScopeID); err != nil {
		return Group{}, err
	}
	updated, err := s.store.UpdateGroup(ctx, group.ID, input)
	if err != nil {
		return Group{}, err
	}
	return updated, s.record(ctx, event, "group.update", group.ID, group.ScopeID, nil)
}

func (s *ManagementService) DeleteGroup(ctx context.Context, actorID, groupID string, event audit.Event) error {
	group, err := s.GetGroup(ctx, actorID, groupID)
	if err != nil {
		return err
	}
	if err := s.authorizeScope(ctx, actorID, MemberGrant, group.ScopeID); err != nil {
		return err
	}
	if err := s.store.DeleteGroup(ctx, group.ID); err != nil {
		return err
	}
	return s.record(ctx, event, "group.delete", group.ID, group.ScopeID, nil)
}

func (s *ManagementService) AddGroupMember(ctx context.Context, actorID, groupID, userID string, event audit.Event) (GroupMember, error) {
	group, err := s.GetGroup(ctx, actorID, groupID)
	if err != nil {
		return GroupMember{}, err
	}
	if err := s.authorizeScope(ctx, actorID, MemberGrant, group.ScopeID); err != nil {
		return GroupMember{}, err
	}
	member, err := s.store.AddGroupMember(ctx, group.ID, userID, actorID)
	if err != nil {
		return GroupMember{}, err
	}
	return member, s.record(ctx, event, "group.member.add", group.ID, group.ScopeID, map[string]any{"user_id": userID})
}

func (s *ManagementService) RemoveGroupMember(ctx context.Context, actorID, groupID, userID string, event audit.Event) error {
	group, err := s.GetGroup(ctx, actorID, groupID)
	if err != nil {
		return err
	}
	if err := s.authorizeScope(ctx, actorID, MemberGrant, group.ScopeID); err != nil {
		return err
	}
	if err := s.store.RemoveGroupMember(ctx, group.ID, userID); err != nil {
		return err
	}
	return s.record(ctx, event, "group.member.remove", group.ID, group.ScopeID, map[string]any{"user_id": userID})
}

func (s *ManagementService) ListGroupMembers(ctx context.Context, actorID, groupID string) ([]GroupMember, error) {
	group, err := s.GetGroup(ctx, actorID, groupID)
	if err != nil {
		return nil, err
	}
	return s.store.ListGroupMembers(ctx, group.ID)
}

func (s *ManagementService) ListRoles(ctx context.Context, actorID string) ([]RoleDefinition, error) {
	platformAdmin, err := s.store.IsPlatformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if platformAdmin {
		return s.store.ListRoles(ctx)
	}
	filter, err := s.memberVisibilityFilter(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if len(filter.ScopeIDs) == 0 {
		return nil, ErrForbidden
	}
	roles, err := s.store.ListRoles(ctx)
	if err != nil {
		return nil, err
	}
	// Role catalog visibility follows the actor's directly effective role
	// bindings, rather than the readable resource hierarchy. A project member
	// can read its parent team metadata, but must not receive team roles in the
	// role-management catalog.
	bindings, err := s.store.ListUserRoleBindings(ctx, actorID)
	if err != nil {
		return nil, err
	}
	maxScopeRank := 0
	for _, binding := range bindings {
		rank := roleScopeRank(binding.ScopeType)
		if rank > maxScopeRank {
			maxScopeRank = rank
		}
	}
	if maxScopeRank == 0 {
		return nil, ErrForbidden
	}
	visible := make([]RoleDefinition, 0, len(roles))
	for _, role := range roles {
		if rank := roleScopeRank(role.ScopeType); rank > 0 && rank <= maxScopeRank {
			visible = append(visible, role)
		}
	}
	return visible, nil
}

func roleScopeRank(scopeType string) int {
	switch scopeType {
	case "platform":
		return 3
	case "team":
		return 2
	case "project":
		return 1
	default:
		return 0
	}
}

func (s *ManagementService) CanManageUser(ctx context.Context, actorID, userID string) (bool, error) {
	if strings.TrimSpace(actorID) == "" || strings.TrimSpace(userID) == "" || actorID == userID {
		return false, nil
	}
	items, _, err := s.managedUsers(ctx, ManagedUserQuery{ActorID: actorID, UserID: userID, Limit: 1})
	return len(items) == 1 && items[0].CanManage, err
}

func (s *ManagementService) ValidateRoleGrants(ctx context.Context, actorID, scopeID string, roleIDs []string) error {
	if strings.TrimSpace(scopeID) == "" || len(roleIDs) == 0 {
		return ErrInvalidInput
	}
	if err := s.authorizeScope(ctx, actorID, MemberGrant, scopeID); err != nil {
		return ErrGrantNotAllowed
	}
	scopeType, err := s.store.ScopeType(ctx, scopeID)
	if err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(roleIDs))
	for _, roleID := range roleIDs {
		roleID = strings.TrimSpace(roleID)
		if roleID == "" {
			return ErrInvalidInput
		}
		if _, exists := seen[roleID]; exists {
			continue
		}
		seen[roleID] = struct{}{}
		role, roleErr := s.store.GetRole(ctx, roleID)
		if roleErr != nil {
			return roleErr
		}
		if role.ScopeType != scopeType {
			return ErrInvalidRole
		}
		for _, permission := range role.Permissions {
			if permissionErr := s.authorizeScope(ctx, actorID, permission, scopeID); permissionErr != nil {
				return ErrGrantNotAllowed
			}
		}
	}
	return nil
}

func (s *ManagementService) CreateRoleBinding(ctx context.Context, actorID string, input GrantRoleInput, event audit.Event) (RoleBinding, error) {
	role, err := s.store.GetRole(ctx, input.RoleID)
	if err != nil {
		return RoleBinding{}, err
	}
	if input.SubjectType != "user" && input.SubjectType != "group" {
		return RoleBinding{}, ErrInvalidRole
	}
	if strings.TrimSpace(input.SubjectID) == "" || strings.TrimSpace(input.RoleID) == "" || strings.TrimSpace(input.ScopeID) == "" {
		return RoleBinding{}, ErrInvalidInput
	}
	if err := s.ValidateRoleGrants(ctx, actorID, input.ScopeID, []string{input.RoleID}); err != nil {
		return RoleBinding{}, err
	}
	existingBindings, err := s.store.ListRoleBindings(ctx, []string{input.ScopeID})
	if err != nil {
		return RoleBinding{}, err
	}
	var dominantBinding *RoleBinding
	var dominantRole RoleDefinition
	for _, existing := range existingBindings {
		if existing.SubjectType != input.SubjectType || existing.SubjectID != input.SubjectID {
			continue
		}
		existingRole, roleErr := s.store.GetRole(ctx, existing.RoleID)
		if roleErr != nil {
			return RoleBinding{}, roleErr
		}
		if roleDominates(existingRole, role) {
			if dominantBinding == nil || roleDominates(existingRole, dominantRole) {
				binding := existing
				dominantBinding = &binding
				dominantRole = existingRole
			}
			continue
		}
		if !roleDominates(role, existingRole) {
			return RoleBinding{}, ErrConflict
		}
	}
	if dominantBinding != nil {
		for _, existing := range existingBindings {
			if existing.SubjectType == input.SubjectType && existing.SubjectID == input.SubjectID && existing.ID != dominantBinding.ID {
				if err := s.store.DeleteRoleBinding(ctx, existing.ID); err != nil {
					return RoleBinding{}, err
				}
			}
		}
		return *dominantBinding, nil
	}
	for _, existing := range existingBindings {
		if existing.SubjectType == input.SubjectType && existing.SubjectID == input.SubjectID {
			if err := s.store.DeleteRoleBinding(ctx, existing.ID); err != nil {
				return RoleBinding{}, err
			}
		}
	}
	binding, err := s.store.CreateRoleBinding(ctx, input)
	if err != nil {
		return RoleBinding{}, err
	}
	return binding, s.record(ctx, event, "role_binding.create", binding.ID, input.ScopeID, map[string]any{
		"role": role.Name, "subject_type": input.SubjectType, "subject_id": input.SubjectID,
	})
}

func roleDominates(stronger, weaker RoleDefinition) bool {
	if stronger.ScopeType != weaker.ScopeType {
		return false
	}
	permissions := make(map[Permission]struct{}, len(stronger.Permissions))
	for _, permission := range stronger.Permissions {
		permissions[permission] = struct{}{}
	}
	for _, permission := range weaker.Permissions {
		if _, ok := permissions[permission]; !ok {
			return false
		}
	}
	return true
}

func (s *ManagementService) ListRoleBindings(ctx context.Context, actorID string) ([]RoleBinding, error) {
	filter, err := s.memberVisibilityFilter(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if len(filter.ScopeIDs) == 0 {
		return nil, ErrForbidden
	}
	return s.store.ListRoleBindings(ctx, filter.ScopeIDs)
}

func (s *ManagementService) DeleteRoleBinding(ctx context.Context, actorID, bindingID string, event audit.Event) error {
	binding, err := s.store.GetRoleBinding(ctx, bindingID)
	if err != nil {
		return err
	}
	if err := s.ValidateRoleGrants(ctx, actorID, binding.ScopeID, []string{binding.RoleID}); err != nil {
		return err
	}
	if err := s.store.DeleteRoleBinding(ctx, binding.ID); err != nil {
		return err
	}
	return s.record(ctx, event, "role_binding.delete", binding.ID, binding.ScopeID, nil)
}

func (s *ManagementService) IsPlatformAdmin(ctx context.Context, userID string) (bool, error) {
	return s.store.IsPlatformAdmin(ctx, userID)
}

func (s *ManagementService) HasPlatformRole(ctx context.Context, userID string) (bool, error) {
	store, ok := s.store.(interface {
		HasPlatformRole(context.Context, string) (bool, error)
	})
	if !ok {
		return false, errors.New("platform role lookup is unavailable")
	}
	return store.HasPlatformRole(ctx, userID)
}

// memberVisibilityFilter keeps people data aligned with the readable resource
// hierarchy: platform roles see every team and project, while team roles only
// see their team and its projects. Mutations use MemberGrant separately.
func (s *ManagementService) memberVisibilityFilter(ctx context.Context, actorID string) (ScopeFilter, error) {
	platformAdmin, err := s.store.IsPlatformAdmin(ctx, actorID)
	if err != nil {
		return ScopeFilter{}, err
	}
	if platformAdmin {
		scopeIDs, listErr := s.store.ListActiveScopeIDs(ctx)
		if listErr != nil {
			return ScopeFilter{}, listErr
		}
		return ScopeFilter{SubjectID: actorID, Permission: ResourceRead, ScopeIDs: scopeIDs}, nil
	}
	return s.authorization.ScopeFilter(ctx, Subject{UserID: actorID}, ResourceRead)
}

func (s *ManagementService) authorizeScope(ctx context.Context, actorID string, permission Permission, scopeID string) error {
	if strings.TrimSpace(actorID) == "" || strings.TrimSpace(scopeID) == "" {
		return ErrInvalidSubject
	}
	platformAdmin, err := s.store.IsPlatformAdmin(ctx, actorID)
	if err != nil {
		return err
	}
	if platformAdmin {
		return nil
	}
	return s.authorization.Authorize(ctx, Subject{UserID: actorID}, permission, scopeID)
}

func (s *ManagementService) record(ctx context.Context, event audit.Event, action, targetID, scopeID string, details map[string]any) error {
	if s.auditor == nil {
		return nil
	}
	event.Action = action
	event.TargetID = targetID
	event.ScopeID = scopeID
	event.Result = "success"
	event.Details = details
	if strings.HasPrefix(action, "group.") {
		event.TargetType = "group"
	} else if strings.HasPrefix(action, "resource_role_binding.") {
		event.TargetType = "resource_role_binding"
	} else if strings.HasPrefix(action, "role_binding.") {
		event.TargetType = "role_binding"
	}
	return s.auditor.Record(ctx, event)
}
