package expert

import (
	"context"
	"encoding/json"
	"fmt"
	"opsseek/backend/internal/patch"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/pagination"
)

// ResolveGroup freezes a published group version and each pinned expert
// version for one execution. Member restrictions are kept separate; callers
// must execute members through their own Engine requests.
func (r ExpertResolver) ResolveGroup(ctx context.Context, scopeID, groupID string) (engine.ExpertGroup, error) {
	return r.resolveGroup(ctx, scopeID, groupID, "")
}

func (r ExpertResolver) ResolveGroupVersion(ctx context.Context, scopeID, groupID, versionID string) (engine.ExpertGroup, error) {
	return r.resolveGroup(ctx, scopeID, groupID, strings.TrimSpace(versionID))
}

func (r ExpertResolver) resolveGroup(ctx context.Context, scopeID, groupID, versionID string) (engine.ExpertGroup, error) {
	scopeID, groupID = strings.TrimSpace(scopeID), strings.TrimSpace(groupID)
	groups, ok := r.Catalog.(ExpertGroupCatalog)
	if !ok || scopeID == "" || groupID == "" {
		return engine.ExpertGroup{}, invalid("scope_id and expert_group_id are required")
	}
	if !allowsScope(ctx, scopeID) {
		return engine.ExpertGroup{}, authorization.ErrForbidden
	}
	item, err := groups.GetVisibleExpertGroup(ctx, scopeID, groupID)
	if err != nil {
		return engine.ExpertGroup{}, err
	}
	if item.Status != "active" || item.Source == "" {
		return engine.ExpertGroup{}, invalid("Expert group is not active")
	}
	if authorization.CapabilityContextPresent(ctx) {
		filter, restricted := authorization.CapabilityFilterFromContext(ctx, authorization.ExpertGroupUse)
		if !restricted || !filter.Allows(scopeID) {
			return engine.ExpertGroup{}, authorization.ErrForbidden
		}
	}
	published, err := groups.ResolveExpertGroupVersion(ctx, item.ID, versionID)
	if err != nil {
		if err == ErrNotFound {
			return engine.ExpertGroup{}, invalid("Expert group has no published version")
		}
		return engine.ExpertGroup{}, err
	}
	config, err := parseExpertGroupConfig(published.Config)
	if err != nil {
		return engine.ExpertGroup{}, err
	}
	if validator, ok := r.Catalog.(expertReferenceValidator); ok {
		if err := validator.ValidateExpertReferences(ctx, scopeID, expertConfig{Description: config.Description, Version: 1, Enabled: config.Enabled, AuxiliaryResourceIDs: config.AuxiliaryResourceIDs}); err != nil {
			return engine.ExpertGroup{}, err
		}
	}
	if config.Version != published.Version {
		return engine.ExpertGroup{}, invalid("expert group version metadata does not match its published version")
	}
	mcpResourceIDs, knowledgeBaseIDs, err := classifyAuxiliaryResources(ctx, r.Catalog, scopeID, config.AuxiliaryResourceIDs)
	if err != nil {
		return engine.ExpertGroup{}, err
	}
	resolved := engine.ExpertGroup{GroupID: item.ID, ExpertGroupVersionID: published.ID, ScopeID: item.ScopeID, Name: item.Name, Version: published.Version, Description: config.Description, AuxiliaryResourceIDs: mcpResourceIDs, KnowledgeBaseIDs: knowledgeBaseIDs}
	resolved.Revision = published.Revision
	resolved.Members = make([]engine.ExpertGroupMember, 0, len(published.Members))
	for _, member := range published.Members {
		profile, resolveErr := r.ResolveVersion(ctx, scopeID, member.ExpertID, member.ExpertVersionID)
		if resolveErr != nil {
			return engine.ExpertGroup{}, fmt.Errorf("resolve Expert group member: %w", resolveErr)
		}
		resolved.Members = append(resolved.Members, engine.ExpertGroupMember{Position: member.Position, Responsibility: member.Responsibility, Expert: profile})
	}
	return resolved, nil
}

// ExpertGroup is a stable identity for a versioned, ordered set of experts.
// It does not itself execute or delegate; R004 wires published snapshots into
// diagnosis and inspection execution.
type ExpertGroup struct {
	ID          string         `json:"id"`
	ScopeID     string         `json:"scope_id"`
	Source      string         `json:"source"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Tags        []string       `json:"tags"`
	Config      map[string]any `json:"config"`
	Status      string         `json:"status"`
	CreatedBy   string         `json:"created_by,omitempty"`
	UpdatedBy   string         `json:"updated_by,omitempty"`
}

type ExpertGroupMember struct {
	Position        int    `json:"position"`
	ExpertID        string `json:"expert_id"`
	ExpertVersionID string `json:"expert_version_id"`
	Responsibility  string `json:"responsibility"`
}

type ExpertGroupVersion struct {
	ID          string              `json:"id"`
	GroupID     string              `json:"group_id"`
	Version     int                 `json:"version"`
	Config      map[string]any      `json:"config"`
	Members     []ExpertGroupMember `json:"members"`
	Status      string              `json:"status"`
	CreatedBy   *string             `json:"created_by,omitempty"`
	UpdatedBy   *string             `json:"updated_by,omitempty"`
	CreatedAt   time.Time           `json:"created_at"`
	PublishedAt *time.Time          `json:"published_at,omitempty"`
	Revision    int64               `json:"revision"`
}

type ExpertGroupInput struct {
	ScopeID     string
	ID          string
	Name        string
	Description string
	Tags        []string
	Config      map[string]any
	Status      string
}

type ExpertGroupPatch struct {
	Description *string
	Tags        *[]string
	Status      *string
}

type ExpertGroupCatalog interface {
	GetVisibleExpertGroup(context.Context, string, string) (ExpertGroup, error)
	ResolveExpertGroupVersion(context.Context, string, string) (ExpertGroupVersion, error)
	ListExpertGroups(context.Context, string) ([]ExpertGroup, error)
	GetExpertGroup(context.Context, string) (ExpertGroup, error)
	CreateExpertGroup(context.Context, ExpertGroupInput) (ExpertGroup, error)
	UpdateExpertGroup(context.Context, string, ExpertGroupPatch) (ExpertGroup, error)
	CreateExpertGroupVersion(context.Context, string, map[string]any, []ExpertGroupMember, string) (ExpertGroupVersion, error)
	ListExpertGroupVersions(context.Context, string) ([]ExpertGroupVersion, error)
	PublishExpertGroupVersion(context.Context, string, string) (ExpertGroupVersion, error)
	DisableExpertGroupVersion(context.Context, string, string) (ExpertGroupVersion, error)
	ValidateExpertGroupMembers(context.Context, string, []ExpertGroupMember) error
}

type ExpertGroupPage = pagination.PageEnvelope[ExpertGroup]

type PagedExpertGroupCatalog interface {
	ListExpertGroupsPage(context.Context, string, string, int, int) (ExpertGroupPage, error)
}

func NewExpertGroupCatalog(pool *pgxpool.Pool) ExpertGroupCatalog { return &expertCatalog{pool: pool} }

type expertGroupConfig struct {
	Version              int      `json:"version"`
	Description          string   `json:"description"`
	Enabled              bool     `json:"enabled"`
	AuxiliaryResourceIDs []string `json:"auxiliary_resource_ids"`
}

func (s *ExpertService) ListExpertGroups(ctx context.Context, scopeID string) ([]ExpertGroup, error) {
	groups, ok := s.Catalog.(ExpertGroupCatalog)
	if !ok || !allowsScope(ctx, strings.TrimSpace(scopeID)) {
		return nil, authorization.ErrForbidden
	}
	items, err := groups.ListExpertGroups(ctx, strings.TrimSpace(scopeID))
	if err != nil {
		return nil, err
	}
	if authorization.CapabilityContextPresent(ctx) {
		filter, restricted := authorization.CapabilityFilterFromContext(ctx, authorization.ExpertGroupUse)
		if !restricted || !filter.Allows(scopeID) {
			return []ExpertGroup{}, nil
		}
	}
	return items, nil
}

func (s *ExpertService) ListExpertGroupsPage(ctx context.Context, scopeID, query string, page, pageSize int) (ExpertGroupPage, error) {
	groups, ok := s.Catalog.(ExpertGroupCatalog)
	if !ok || !allowsScope(ctx, strings.TrimSpace(scopeID)) {
		return ExpertGroupPage{}, authorization.ErrForbidden
	}
	catalog, ok := groups.(PagedExpertGroupCatalog)
	if !ok {
		return ExpertGroupPage{}, invalid("paged Expert group catalog is unavailable")
	}
	if authorization.CapabilityContextPresent(ctx) {
		filter, restricted := authorization.CapabilityFilterFromContext(ctx, authorization.ExpertGroupUse)
		if !restricted || !filter.Allows(scopeID) {
			return ExpertGroupPage{Items: []ExpertGroup{}, Page: max(page, 1), PageSize: pageSize, Total: 0}, nil
		}
	}
	return catalog.ListExpertGroupsPage(ctx, strings.TrimSpace(scopeID), query, page, pageSize)
}

func (s *ExpertService) CreateExpertGroup(ctx context.Context, input ExpertGroupInput) (ExpertGroup, error) {
	groups, ok := s.Catalog.(ExpertGroupCatalog)
	if !ok {
		return ExpertGroup{}, invalid("Expert group catalog is unavailable")
	}
	input.ScopeID = strings.TrimSpace(input.ScopeID)
	input.ID = strings.TrimSpace(input.ID)
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	input.Status = strings.TrimSpace(input.Status)
	if input.Status == "" {
		input.Status = "active"
	}
	if input.ScopeID == "" || input.ID == "" || input.Name == "" {
		return ExpertGroup{}, invalid("scope_id, id and name are required")
	}
	if len(strings.Fields(input.ID)) != 1 || len(strings.Fields(input.Name)) != 1 {
		return ExpertGroup{}, invalid("Expert group id and name must not contain whitespace")
	}
	if input.Status != "active" && input.Status != "disabled" {
		return ExpertGroup{}, invalid("Expert group status is invalid")
	}
	config, err := parseExpertGroupConfig(input.Config)
	if err != nil {
		return ExpertGroup{}, err
	}
	if validator, ok := s.Catalog.(expertReferenceCatalog); ok {
		if err := validator.ValidateExpertReferences(ctx, input.ScopeID, expertConfig{Description: config.Description, Version: 1, Enabled: config.Enabled, AuxiliaryResourceIDs: config.AuxiliaryResourceIDs}); err != nil {
			return ExpertGroup{}, err
		}
	}
	if !allowsScope(ctx, input.ScopeID) {
		return ExpertGroup{}, authorization.ErrForbidden
	}
	input.Config = map[string]any{}
	return groups.CreateExpertGroup(ctx, input)
}

func (s *ExpertService) UpdateExpertGroup(ctx context.Context, id string, patch ExpertGroupPatch) (ExpertGroup, error) {
	groups, item, err := s.expertGroup(ctx, id)
	if err != nil {
		return ExpertGroup{}, err
	}
	if item.Source == "built-in" {
		return ExpertGroup{}, authorization.ErrForbidden
	}
	if patch.Description != nil {
		value := strings.TrimSpace(*patch.Description)
		if len(value) > 2000 {
			return ExpertGroup{}, invalid("Expert group description is too long")
		}
		patch.Description = &value
	}
	if patch.Tags != nil {
		tags, err := normalizeTags(*patch.Tags)
		if err != nil {
			return ExpertGroup{}, err
		}
		patch.Tags = &tags
	}
	if patch.Status != nil {
		status := strings.TrimSpace(*patch.Status)
		if status != "active" && status != "disabled" {
			return ExpertGroup{}, invalid("Expert group status is invalid")
		}
		patch.Status = &status
	}
	return groups.UpdateExpertGroup(ctx, item.ID, patch)
}

func (s *ExpertService) CreateExpertGroupVersion(ctx context.Context, actorID, groupID string, config map[string]any, members []ExpertGroupMember) (ExpertGroupVersion, error) {
	return s.saveGroupVersion(ctx, actorID, groupID, "", config, members)
}
func (s *ExpertService) UpdateGroupVersion(ctx context.Context, groupID, versionID string, config map[string]any, members []ExpertGroupMember) (ExpertGroupVersion, error) {
	if strings.TrimSpace(versionID) == "" {
		return ExpertGroupVersion{}, invalid("version_id is required")
	}
	return s.saveGroupVersion(ctx, "", groupID, versionID, config, members)
}
func (s *ExpertService) saveGroupVersion(ctx context.Context, actorID, groupID, versionID string, config map[string]any, members []ExpertGroupMember) (ExpertGroupVersion, error) {
	groups, item, err := s.expertGroup(ctx, groupID)
	if err != nil {
		return ExpertGroupVersion{}, err
	}
	if item.Source == "built-in" {
		return ExpertGroupVersion{}, authorization.ErrForbidden
	}
	if versionID != "" {
		reader, ok := groups.(interface {
			GetGroupVersion(context.Context, string, string) (ExpertGroupVersion, error)
		})
		if !ok {
			return ExpertGroupVersion{}, invalid("version lookup unavailable")
		}
		current, err := reader.GetGroupVersion(ctx, item.ID, versionID)
		if err != nil {
			return ExpertGroupVersion{}, err
		}
		config = patch.Config(current.Config, config)
		if members == nil {
			members = current.Members
		}
	}
	configValue, err := parseExpertGroupConfig(config)
	if err != nil {
		return ExpertGroupVersion{}, err
	}
	if validator, ok := s.Catalog.(expertReferenceCatalog); ok {
		if err := validator.ValidateExpertReferences(ctx, item.ScopeID, expertConfig{Description: configValue.Description, Version: 1, Enabled: configValue.Enabled, AuxiliaryResourceIDs: configValue.AuxiliaryResourceIDs}); err != nil {
			return ExpertGroupVersion{}, err
		}
	}
	if err := normalizeGroupMembers(members); err != nil {
		return ExpertGroupVersion{}, err
	}
	if err := groups.ValidateExpertGroupMembers(ctx, item.ScopeID, members); err != nil {
		return ExpertGroupVersion{}, err
	}
	if versionID != "" {
		return groups.(interface {
			UpdateGroupVersion(context.Context, string, string, map[string]any, []ExpertGroupMember) (ExpertGroupVersion, error)
		}).UpdateGroupVersion(ctx, item.ID, versionID, expertGroupConfigMap(configValue), members)
	}
	return groups.CreateExpertGroupVersion(ctx, item.ID, expertGroupConfigMap(configValue), members, strings.TrimSpace(actorID))
}

func (s *ExpertService) ListExpertGroupVersions(ctx context.Context, groupID string) ([]ExpertGroupVersion, error) {
	groups, item, err := s.expertGroup(ctx, groupID)
	if err != nil {
		return nil, err
	}
	return groups.ListExpertGroupVersions(ctx, item.ID)
}

func (s *ExpertService) PublishExpertGroupVersion(ctx context.Context, groupID, versionID string) (ExpertGroupVersion, error) {
	groups, item, err := s.expertGroup(ctx, groupID)
	if err != nil {
		return ExpertGroupVersion{}, err
	}
	if item.Source == "built-in" {
		return ExpertGroupVersion{}, authorization.ErrForbidden
	}
	return groups.PublishExpertGroupVersion(ctx, item.ID, strings.TrimSpace(versionID))
}

func (s *ExpertService) DisableExpertGroupVersion(ctx context.Context, groupID, versionID string) (ExpertGroupVersion, error) {
	groups, item, err := s.expertGroup(ctx, groupID)
	if err != nil {
		return ExpertGroupVersion{}, err
	}
	if item.Source == "built-in" {
		return ExpertGroupVersion{}, authorization.ErrForbidden
	}
	return groups.DisableExpertGroupVersion(ctx, item.ID, strings.TrimSpace(versionID))
}

func (s *ExpertService) expertGroup(ctx context.Context, id string) (ExpertGroupCatalog, ExpertGroup, error) {
	groups, ok := s.Catalog.(ExpertGroupCatalog)
	if !ok || strings.TrimSpace(id) == "" {
		return nil, ExpertGroup{}, invalid("expert_group_id is required")
	}
	item, err := groups.GetExpertGroup(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, ExpertGroup{}, err
	}
	if !allowsScope(ctx, item.ScopeID) {
		return nil, ExpertGroup{}, authorization.ErrForbidden
	}
	return groups, item, nil
}

func parseExpertGroupConfig(value map[string]any) (expertGroupConfig, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return expertGroupConfig{}, invalid("Expert group config is invalid")
	}
	var config expertGroupConfig
	if err := json.Unmarshal(encoded, &config); err != nil {
		return expertGroupConfig{}, invalid("Expert group config is invalid")
	}
	if !config.Enabled {
		return expertGroupConfig{}, invalid("Expert group must be enabled")
	}
	if config.Version < 1 {
		return expertGroupConfig{}, invalid("Expert group version must be positive")
	}
	normalized := expertConfig{Description: config.Description, Version: 1, Enabled: config.Enabled, AuxiliaryResourceIDs: config.AuxiliaryResourceIDs}
	if err := normalizeExpertConfig(&normalized); err != nil {
		return expertGroupConfig{}, err
	}
	config.Description = normalized.Description
	config.AuxiliaryResourceIDs = normalized.AuxiliaryResourceIDs
	return config, nil
}

func expertGroupConfigMap(config expertGroupConfig) map[string]any {
	encoded, _ := json.Marshal(config)
	var value map[string]any
	_ = json.Unmarshal(encoded, &value)
	return value
}

func normalizeGroupMembers(members []ExpertGroupMember) error {
	if len(members) == 0 || len(members) > 20 {
		return invalid("Expert group must contain between 1 and 20 experts")
	}
	seen := make(map[string]struct{}, len(members))
	for index := range members {
		member := &members[index]
		member.ExpertID = strings.TrimSpace(member.ExpertID)
		member.ExpertVersionID = strings.TrimSpace(member.ExpertVersionID)
		member.Responsibility = strings.TrimSpace(member.Responsibility)
		member.Position = index
		if member.ExpertID == "" || member.ExpertVersionID == "" || len(member.Responsibility) > 1000 {
			return invalid("Expert group member is invalid")
		}
		if _, exists := seen[member.ExpertID]; exists {
			return invalid("Expert group members must be unique")
		}
		seen[member.ExpertID] = struct{}{}
	}
	return nil
}

func normalizeTags(values []string) ([]string, error) {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if len(value) > 100 {
			return nil, invalid("Expert tag is too long")
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result, nil
}
