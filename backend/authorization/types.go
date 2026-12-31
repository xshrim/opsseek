package authorization

import "context"

type Permission string

const (
	OrganizationRead  Permission = "organization:read"
	TeamManage        Permission = "team:manage"
	ProjectManage     Permission = "project:manage"
	MemberGrant       Permission = "member:grant"
	ResourceRead      Permission = "resource:read"
	ResourceCreate    Permission = "resource:create"
	ResourceUpdate    Permission = "resource:update"
	ResourceDelete    Permission = "resource:delete"
	ResourceUse       Permission = "resource:use"
	ProviderRead      Permission = "provider:read"
	ProviderManage    Permission = "provider:manage"
	ProviderUse       Permission = "provider:use"
	EngineRead        Permission = "engine:read"
	EngineManage      Permission = "engine:manage"
	EngineUse         Permission = "engine:use"
	SkillRead         Permission = "skill:read"
	SkillManage       Permission = "skill:manage"
	SkillExecute      Permission = "skill:execute"
	ExpertRead        Permission = "expert:read"
	ExpertManage      Permission = "expert:manage"
	ExpertUse         Permission = "expert:use"
	ExpertGroupRead   Permission = "expert_group:read"
	ExpertGroupManage Permission = "expert_group:manage"
	ExpertGroupUse    Permission = "expert_group:use"
	RelationManage    Permission = "relation:manage"
	DiagnosisStart    Permission = "diagnosis:start"
	DiagnosisRead     Permission = "diagnosis:read"
	InspectionManage  Permission = "inspection:manage"
	InspectionExecute Permission = "inspection:execute"
	AuditRead         Permission = "audit:read"

	NotificationRead          Permission = "notification:read"
	NotificationChannelManage Permission = "notification:channel:manage"
	NotificationChannelUse    Permission = "notification:channel:use"
	NotificationRuleManage    Permission = "notification:rule:manage"
	NotificationDeliveryRead  Permission = "notification:delivery:read"
	NotificationTest          Permission = "notification:test"
	NotificationRetry         Permission = "notification:retry"
)

type Subject struct {
	UserID string
}

type ScopeFilter struct {
	SubjectID   string
	Permission  Permission
	ScopeIDs    []string
	ResourceIDs []string `json:"resource_ids,omitempty"`
}

type ResourceFilter struct {
	SubjectID   string
	Permission  Permission
	ScopeIDs    []string
	ResourceIDs []string
}

func (f ResourceFilter) Allows(scopeID, resourceID string) bool {
	for _, allowed := range f.ScopeIDs {
		if allowed == scopeID {
			return true
		}
	}
	for _, allowed := range f.ResourceIDs {
		if allowed == resourceID {
			return true
		}
	}
	return false
}

func (f ScopeFilter) Allows(scopeID string) bool {
	for _, allowed := range f.ScopeIDs {
		if allowed == scopeID {
			return true
		}
	}
	return false
}

type contextKey struct{}
type resourceContextKey struct{}
type resourceUseContextKey struct{}
type resourceReadContextKey struct{}
type capabilityContextKey struct{}

func WithScopeFilter(ctx context.Context, filter ScopeFilter) context.Context {
	return context.WithValue(ctx, contextKey{}, filter)
}

func ScopeFilterFromContext(ctx context.Context) (ScopeFilter, bool) {
	filter, ok := ctx.Value(contextKey{}).(ScopeFilter)
	return filter, ok
}

// ActorID returns the authenticated subject for audit metadata. It must never
// be used as an authorization decision; callers must continue to use the
// permission filters attached to the context for access control.
func ActorID(ctx context.Context) string {
	if filter, ok := ScopeFilterFromContext(ctx); ok {
		return filter.SubjectID
	}
	if filter, ok := ResourceFilterFromContext(ctx); ok {
		return filter.SubjectID
	}
	return ""
}

func WithResourceFilter(ctx context.Context, filter ResourceFilter) context.Context {
	ctx = WithScopeFilter(ctx, ScopeFilter{SubjectID: filter.SubjectID, Permission: filter.Permission, ScopeIDs: filter.ScopeIDs})
	return context.WithValue(ctx, resourceContextKey{}, filter)
}

func ResourceFilterFromContext(ctx context.Context) (ResourceFilter, bool) {
	filter, ok := ctx.Value(resourceContextKey{}).(ResourceFilter)
	return filter, ok
}

func WithResourceUseFilter(ctx context.Context, filter ResourceFilter) context.Context {
	return context.WithValue(ctx, resourceUseContextKey{}, filter)
}

func ResourceUseFilterFromContext(ctx context.Context) (ResourceFilter, bool) {
	filter, ok := ctx.Value(resourceUseContextKey{}).(ResourceFilter)
	return filter, ok
}

func WithResourceReadFilter(ctx context.Context, filter ResourceFilter) context.Context {
	return context.WithValue(ctx, resourceReadContextKey{}, filter)
}

func ResourceReadFilterFromContext(ctx context.Context) (ResourceFilter, bool) {
	filter, ok := ctx.Value(resourceReadContextKey{}).(ResourceFilter)
	return filter, ok
}

// WithCapabilityFilter records a scope-limited execution permission without
// replacing the primary scope or resource filters used by the request.
func WithCapabilityFilter(ctx context.Context, filter ScopeFilter) context.Context {
	filters, _ := ctx.Value(capabilityContextKey{}).(map[Permission]ScopeFilter)
	copy := make(map[Permission]ScopeFilter, len(filters)+1)
	for permission, item := range filters {
		copy[permission] = item
	}
	copy[filter.Permission] = filter
	return context.WithValue(ctx, capabilityContextKey{}, copy)
}

func CapabilityFilterFromContext(ctx context.Context, permission Permission) (ScopeFilter, bool) {
	filters, ok := ctx.Value(capabilityContextKey{}).(map[Permission]ScopeFilter)
	if !ok {
		return ScopeFilter{}, false
	}
	filter, ok := filters[permission]
	return filter, ok
}

func CapabilityContextPresent(ctx context.Context) bool {
	_, ok := ctx.Value(capabilityContextKey{}).(map[Permission]ScopeFilter)
	return ok
}

// CapabilityAllowed is permissive only for management/read-only contexts that
// carry no capability filters. Once execution capabilities are attached, a
// missing permission filter is a denial.
func CapabilityAllowed(ctx context.Context, permission Permission, scopeID string) bool {
	if !CapabilityContextPresent(ctx) {
		return true
	}
	filter, restricted := CapabilityFilterFromContext(ctx, permission)
	return restricted && filter.Allows(scopeID)
}
