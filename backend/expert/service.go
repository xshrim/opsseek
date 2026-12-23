package expert

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"opsseek/backend/internal/patch"
	"regexp"
	"strings"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/pagination"
)

type ExpertResolver struct {
	Versions ExpertVersionStore
	Catalog  ExpertCatalog
}

// ExpertService provides the management boundary for versioned experts.
type ExpertService struct {
	Versions ExpertVersionStore
	Catalog  ExpertCatalog
}

type Expert struct {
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

type ExpertCatalog interface {
	GetExpert(context.Context, string) (Expert, error)
	ListExperts(context.Context, string) ([]Expert, error)
	GetVisibleExpert(context.Context, string, string) (Expert, error)
}

type ExpertPage = pagination.PageEnvelope[Expert]

type PagedExpertCatalog interface {
	ListExpertsPage(context.Context, string, string, int, int) (ExpertPage, error)
}

type ExpertInput struct {
	ScopeID     string
	ID          string
	Name        string
	Description string
	Tags        []string
	Config      map[string]any
	Status      string
}

type ExpertPatch struct {
	Description *string
	Tags        *[]string
	Status      *string
}

type ExpertCatalogWriter interface {
	ExpertCatalog
	CreateExpert(context.Context, ExpertInput) (Expert, error)
	UpdateExpert(context.Context, string, ExpertPatch) (Expert, error)
}

type expertReferenceCatalog interface {
	ValidateExpertReferences(context.Context, string, expertConfig) error
}

type expertReferenceValidator interface {
	ValidateExpertReferences(context.Context, string, expertConfig) error
}

type auxiliaryResourceClassifier interface {
	ClassifyAuxiliaryResources(context.Context, string, []string) ([]string, []string, error)
}

func classifyAuxiliaryResources(ctx context.Context, catalog ExpertCatalog, scopeID string, ids []string) ([]string, []string, error) {
	if len(ids) == 0 {
		return nil, nil, nil
	}
	classifier, ok := catalog.(auxiliaryResourceClassifier)
	if !ok {
		return nil, nil, invalid("expert auxiliary resource classifier is unavailable")
	}
	return classifier.ClassifyAuxiliaryResources(ctx, scopeID, ids)
}

func NewService(versions ExpertVersionStore, catalog ExpertCatalog) *ExpertService {
	return &ExpertService{Versions: versions, Catalog: catalog}
}

func (s *ExpertService) ListExperts(ctx context.Context, scopeID string) ([]Expert, error) {
	if s.Catalog == nil || !allowsScope(ctx, strings.TrimSpace(scopeID)) {
		return nil, authorization.ErrForbidden
	}
	items, err := s.Catalog.ListExperts(ctx, strings.TrimSpace(scopeID))
	if err != nil {
		return nil, err
	}
	if authorization.CapabilityContextPresent(ctx) {
		filter, restricted := authorization.CapabilityFilterFromContext(ctx, authorization.ExpertUse)
		if !restricted || !filter.Allows(scopeID) {
			return []Expert{}, nil
		}
	}
	return items, nil
}

func (s *ExpertService) ListExpertsPage(ctx context.Context, scopeID, query string, page, pageSize int) (ExpertPage, error) {
	if s.Catalog == nil || !allowsScope(ctx, strings.TrimSpace(scopeID)) {
		return ExpertPage{}, authorization.ErrForbidden
	}
	catalog, ok := s.Catalog.(PagedExpertCatalog)
	if !ok {
		return ExpertPage{}, invalid("paged Expert catalog is unavailable")
	}
	if authorization.CapabilityContextPresent(ctx) {
		filter, restricted := authorization.CapabilityFilterFromContext(ctx, authorization.ExpertUse)
		if !restricted || !filter.Allows(scopeID) {
			return ExpertPage{Items: []Expert{}, Page: max(page, 1), PageSize: pageSize, Total: 0}, nil
		}
	}
	return catalog.ListExpertsPage(ctx, strings.TrimSpace(scopeID), query, page, pageSize)
}

func (s *ExpertService) CreateExpert(ctx context.Context, input ExpertInput) (Expert, error) {
	writer, ok := s.Catalog.(ExpertCatalogWriter)
	if !ok {
		return Expert{}, invalid("Expert catalog is read-only")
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
		return Expert{}, invalid("scope_id, id and name are required")
	}
	if len(strings.Fields(input.ID)) != 1 || len(strings.Fields(input.Name)) != 1 {
		return Expert{}, invalid("Expert id and name must not contain whitespace")
	}
	if input.Status != "active" && input.Status != "disabled" {
		return Expert{}, invalid("Expert status is invalid")
	}
	if input.Config == nil {
		input.Config = map[string]any{}
	}
	encoded, err := json.Marshal(input.Config)
	if err != nil {
		return Expert{}, invalid("Expert config is invalid")
	}
	config, err := parseExpertConfig(encoded)
	if err != nil {
		return Expert{}, err
	}
	if err := normalizeExpertConfig(&config); err != nil {
		return Expert{}, err
	}
	if validator, ok := s.Catalog.(expertReferenceCatalog); ok {
		if err := validator.ValidateExpertReferences(ctx, input.ScopeID, config); err != nil {
			return Expert{}, err
		}
	}
	versionConfig := expertConfigMap(config)
	input.Config = map[string]any{}
	if !allowsScope(ctx, input.ScopeID) {
		return Expert{}, authorization.ErrForbidden
	}
	item, err := writer.CreateExpert(ctx, input)
	if err != nil {
		return Expert{}, err
	}
	if _, err = s.Versions.CreateExpertVersion(ctx, item.ID, versionConfig, ""); err != nil {
		return Expert{}, err
	}
	return item, nil
}

func (s *ExpertService) UpdateExpert(ctx context.Context, id string, patch ExpertPatch) (Expert, error) {
	writer, ok := s.Catalog.(ExpertCatalogWriter)
	if !ok {
		return Expert{}, invalid("Expert catalog is read-only")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return Expert{}, invalid("expert_id is required")
	}
	item, err := s.expert(ctx, id)
	if err != nil {
		return Expert{}, err
	}
	if patch.Description != nil {
		value := strings.TrimSpace(*patch.Description)
		if len(value) > 2000 {
			return Expert{}, invalid("Expert description is too long")
		}
		patch.Description = &value
	}
	if patch.Tags != nil {
		tags := make([]string, 0, len(*patch.Tags))
		seen := make(map[string]struct{}, len(*patch.Tags))
		for _, raw := range *patch.Tags {
			tag := strings.TrimSpace(raw)
			if tag == "" {
				continue
			}
			if len(tag) > 100 {
				return Expert{}, invalid("Expert tag is too long")
			}
			if _, exists := seen[tag]; exists {
				continue
			}
			seen[tag] = struct{}{}
			tags = append(tags, tag)
		}
		patch.Tags = &tags
	}
	if patch.Status != nil {
		status := strings.TrimSpace(*patch.Status)
		if status != "active" && status != "disabled" {
			return Expert{}, invalid("Expert status is invalid")
		}
		patch.Status = &status
	}
	if patch.Description == nil && patch.Tags == nil && patch.Status == nil {
		return item, nil
	}
	if item.Source == "built-in" {
		return Expert{}, authorization.ErrForbidden
	}
	return writer.UpdateExpert(ctx, id, patch)
}

func (s *ExpertService) expert(ctx context.Context, id string) (Expert, error) {
	if s == nil || s.Versions == nil {
		return Expert{}, invalid("Expert service is unavailable")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return Expert{}, invalid("expert_id is required")
	}
	if s.Catalog == nil {
		return Expert{}, invalid("Expert catalog is unavailable")
	}
	item, err := s.Catalog.GetExpert(ctx, id)
	if err != nil {
		return Expert{}, err
	}
	if !allowsScope(ctx, item.ScopeID) {
		return Expert{}, authorization.ErrForbidden
	}
	return item, nil
}

func (s *ExpertService) CreateVersion(ctx context.Context, actorID, expertID string, config map[string]any) (ExpertVersion, error) {
	return s.saveVersion(ctx, actorID, expertID, "", config)
}
func (s *ExpertService) UpdateVersion(ctx context.Context, expertID, versionID string, config map[string]any) (ExpertVersion, error) {
	if strings.TrimSpace(versionID) == "" {
		return ExpertVersion{}, invalid("version_id is required")
	}
	return s.saveVersion(ctx, "", expertID, versionID, config)
}
func (s *ExpertService) saveVersion(ctx context.Context, actorID, expertID, versionID string, config map[string]any) (ExpertVersion, error) {
	item, err := s.expert(ctx, expertID)
	if err != nil {
		return ExpertVersion{}, err
	}
	if item.Status != "active" {
		return ExpertVersion{}, invalid("Expert is not active")
	}
	if item.Source == "built-in" {
		return ExpertVersion{}, authorization.ErrForbidden
	}
	if versionID != "" {
		reader, ok := s.Versions.(interface {
			GetExpertVersion(context.Context, string, string) (ExpertVersion, error)
		})
		if !ok {
			return ExpertVersion{}, invalid("version lookup unavailable")
		}
		current, err := reader.GetExpertVersion(ctx, item.ID, versionID)
		if err != nil {
			return ExpertVersion{}, err
		}
		config = patch.Config(current.Config, config)

	}
	encoded, err := json.Marshal(config)
	if err != nil {
		return ExpertVersion{}, invalid("Expert config is invalid")
	}
	parsed, err := parseExpertConfig(encoded)
	if err != nil {
		return ExpertVersion{}, err
	}
	if err := normalizeExpertConfig(&parsed); err != nil {
		return ExpertVersion{}, err
	}
	if validator, ok := s.Catalog.(expertReferenceCatalog); ok {
		if err := validator.ValidateExpertReferences(ctx, item.ScopeID, parsed); err != nil {
			return ExpertVersion{}, err
		}
	}
	if versionID != "" {
		return s.Versions.(interface {
			UpdateExpertVersion(context.Context, string, string, map[string]any) (ExpertVersion, error)
		}).UpdateExpertVersion(ctx, item.ID, versionID, expertConfigMap(parsed))
	}
	return s.Versions.CreateExpertVersion(ctx, item.ID, expertConfigMap(parsed), strings.TrimSpace(actorID))
}

func (s *ExpertService) ListVersions(ctx context.Context, expertID string) ([]ExpertVersion, error) {
	item, err := s.expert(ctx, expertID)
	if err != nil {
		return nil, err
	}
	return s.Versions.ListExpertVersions(ctx, item.ID)
}

func (s *ExpertService) PublishVersion(ctx context.Context, expertID, versionID string) (ExpertVersion, error) {
	item, err := s.expert(ctx, expertID)
	if err != nil {
		return ExpertVersion{}, err
	}
	if item.Source == "built-in" {
		return ExpertVersion{}, authorization.ErrForbidden
	}
	return s.Versions.PublishExpertVersion(ctx, item.ID, strings.TrimSpace(versionID))
}

func (s *ExpertService) DisableVersion(ctx context.Context, expertID, versionID string) (ExpertVersion, error) {
	item, err := s.expert(ctx, expertID)
	if err != nil {
		return ExpertVersion{}, err
	}
	if item.Source == "built-in" {
		return ExpertVersion{}, authorization.ErrForbidden
	}
	return s.Versions.DisableExpertVersion(ctx, item.ID, strings.TrimSpace(versionID))
}

func NewResolver(catalog ExpertCatalog, versions ExpertVersionStore) ExpertResolver {
	return ExpertResolver{Catalog: catalog, Versions: versions}
}

func (r ExpertResolver) Resolve(ctx context.Context, scopeID, expertID string) (engine.Expert, error) {
	return r.resolve(ctx, scopeID, expertID, "")
}

func (r ExpertResolver) ResolveVersion(ctx context.Context, scopeID, expertID, versionID string) (engine.Expert, error) {
	return r.resolve(ctx, scopeID, expertID, strings.TrimSpace(versionID))
}

func (r ExpertResolver) resolve(ctx context.Context, scopeID, expertID, versionID string) (engine.Expert, error) {
	scopeID, expertID = strings.TrimSpace(scopeID), strings.TrimSpace(expertID)
	if scopeID == "" || expertID == "" || r.Catalog == nil {
		return engine.Expert{}, invalid("scope_id and expert_id are required")
	}
	if !allowsScope(ctx, scopeID) {
		return engine.Expert{}, authorization.ErrForbidden
	}
	var item Expert
	var configSource map[string]any
	var err error
	item, err = r.Catalog.GetVisibleExpert(ctx, scopeID, expertID)
	if err != nil {
		return engine.Expert{}, err
	}
	if len(strings.Fields(item.Name)) != 1 {
		return engine.Expert{}, invalid("Expert name must not contain whitespace")
	}
	if item.Status != "active" {
		return engine.Expert{}, invalid("Expert is not active")
	}
	if authorization.CapabilityContextPresent(ctx) {
		filter, restricted := authorization.CapabilityFilterFromContext(ctx, authorization.ExpertUse)
		if !restricted || !filter.Allows(scopeID) {
			return engine.Expert{}, authorization.ErrForbidden
		}
	}
	if r.Versions == nil {
		return engine.Expert{}, invalid("expert version resolver is unavailable")
	}
	var published ExpertVersion
	var versionErr error
	if versionID != "" {
		reader, ok := r.Versions.(interface {
			GetExpertVersion(context.Context, string, string) (ExpertVersion, error)
		})
		if !ok {
			return engine.Expert{}, invalid("expert version resolver is unavailable")
		}
		published, versionErr = reader.GetExpertVersion(ctx, item.ID, versionID)
		if versionErr == nil && published.Status != "published" {
			versionErr = invalid("expert version is not published")
		}
	} else {
		published, versionErr = r.Versions.GetPublishedExpertVersion(ctx, item.ID)
	}
	if versionErr != nil {
		if errors.Is(versionErr, ErrNotFound) {
			return engine.Expert{}, invalid("Expert has no published version")
		}
		return engine.Expert{}, fmt.Errorf("resolve Expert version: %w", versionErr)
	}
	configSource = published.Config
	encoded, err := json.Marshal(configSource)
	if err != nil {
		return engine.Expert{}, fmt.Errorf("encode Expert config: %w", err)
	}
	config, err := parseExpertConfig(encoded)
	if err != nil {
		return engine.Expert{}, err
	}
	if config.Version != published.Version {
		return engine.Expert{}, invalid("expert version metadata does not match its published version")
	}
	if err := normalizeExpertConfig(&config); err != nil {
		return engine.Expert{}, err
	}
	// Published references are revalidated at execution time so disabled skills
	// and unavailable auxiliary resources cannot remain usable through snapshots.
	if validator, ok := r.Catalog.(expertReferenceValidator); ok {
		if err := validator.ValidateExpertReferences(ctx, scopeID, config); err != nil {
			return engine.Expert{}, err
		}
	}
	mcpResourceIDs, knowledgeBaseIDs, err := classifyAuxiliaryResources(ctx, r.Catalog, scopeID, config.AuxiliaryResourceIDs)
	if err != nil {
		return engine.Expert{}, err
	}
	profile := engine.Expert{
		ExpertID: item.ID, ExpertVersionID: published.ID, Revision: published.Revision, ScopeID: item.ScopeID, Name: item.Name,
		Description: config.Description, Version: published.Version, Capabilities: config.Capabilities,
		AllowedTools: config.AllowedTools, InputSchema: config.InputSchema,
		OutputSchema: config.OutputSchema, Enabled: config.Enabled,
		SkillBindings:        toEngineSkillBindings(config.SkillBindings),
		AuxiliaryResourceIDs: mcpResourceIDs, KnowledgeBaseIDs: knowledgeBaseIDs,
	}
	profile.Version = published.Version
	return profile, nil
}

type expertConfig struct {
	Description          string          `json:"description"`
	Version              int             `json:"version"`
	Capabilities         []string        `json:"capabilities"`
	AllowedTools         []string        `json:"allowed_tools"`
	InputSchema          json.RawMessage `json:"input_schema"`
	OutputSchema         json.RawMessage `json:"output_schema"`
	Enabled              bool            `json:"enabled"`
	SkillBindings        []skillBinding  `json:"skill_bindings"`
	AuxiliaryResourceIDs []string        `json:"auxiliary_resource_ids"`
}

type skillBinding struct {
	SkillID        string `json:"skill_id"`
	SkillVersionID string `json:"skill_version_id"`
}

func parseExpertConfig(encoded []byte) (expertConfig, error) {
	if !json.Valid(encoded) {
		return expertConfig{}, invalid("Expert config is invalid")
	}
	var config expertConfig
	if err := json.Unmarshal(encoded, &config); err != nil {
		return expertConfig{}, invalid("Expert config is invalid")
	}
	return config, nil
}

var expertToolNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:_-]{0,119}$`)

func normalizeExpertConfig(config *expertConfig) error {
	config.Description = strings.TrimSpace(config.Description)
	if config.Description == "" || len(config.Description) > 8000 {
		return invalid("Expert description is required and must be at most 8000 characters")
	}
	if config.Version < 1 {
		return invalid("Expert version must be positive")
	}
	if len(config.Capabilities) > 30 {
		return invalid("Expert declares at most 30 capabilities")
	}
	seen := make(map[string]struct{}, len(config.Capabilities))
	for index, capability := range config.Capabilities {
		capability = strings.TrimSpace(capability)
		if capability == "" || len(capability) > 80 {
			return invalid("Expert capability is invalid")
		}
		if _, exists := seen[capability]; exists {
			return invalid("Expert capabilities must be unique")
		}
		seen[capability] = struct{}{}
		config.Capabilities[index] = capability
	}
	if len(config.AllowedTools) > 50 {
		return invalid("Expert allows at most 50 tools")
	}
	seen = make(map[string]struct{}, len(config.AllowedTools))
	for index, name := range config.AllowedTools {
		name = strings.TrimSpace(name)
		if !expertToolNamePattern.MatchString(name) {
			return invalid("Expert contains an invalid allowed tool")
		}
		if _, exists := seen[name]; exists {
			return invalid("Expert allowed tools must be unique")
		}
		seen[name] = struct{}{}
		config.AllowedTools[index] = name
	}
	if err := validateObjectSchema(config.InputSchema); err != nil {
		return invalid("Expert input_schema must be an object schema")
	}
	if err := validateObjectSchema(config.OutputSchema); err != nil {
		return invalid("Expert output_schema must be an object schema")
	}
	if !config.Enabled {
		return invalid("Expert is disabled")
	}
	if len(config.SkillBindings) > 3 || len(config.AuxiliaryResourceIDs) > 100 {
		return invalid("Expert selection exceeds the maximum supported size")
	}
	bindings := make([]skillBinding, 0, len(config.SkillBindings))
	seenBindings := make(map[string]struct{}, len(config.SkillBindings))
	for _, binding := range config.SkillBindings {
		binding.SkillID, binding.SkillVersionID = strings.TrimSpace(binding.SkillID), strings.TrimSpace(binding.SkillVersionID)
		if binding.SkillID == "" || binding.SkillVersionID == "" {
			return invalid("Expert skill bindings require skill_id and skill_version_id")
		}
		key := binding.SkillID + ":" + binding.SkillVersionID
		if _, exists := seenBindings[key]; exists {
			return invalid("Expert skill bindings must be unique")
		}
		seenBindings[key] = struct{}{}
		bindings = append(bindings, binding)
	}
	config.SkillBindings = bindings
	seenIDs := make(map[string]struct{}, len(config.AuxiliaryResourceIDs))
	for index, value := range config.AuxiliaryResourceIDs {
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 128 {
			return invalid("Expert auxiliary resource is invalid")
		}
		if _, exists := seenIDs[value]; exists {
			return invalid("Expert auxiliary resources must be unique")
		}
		seenIDs[value] = struct{}{}
		config.AuxiliaryResourceIDs[index] = value
	}
	return nil
}

func validateExpert(profile engine.Expert, scopeID string) error {
	if strings.TrimSpace(profile.ExpertID) == "" || strings.TrimSpace(profile.Name) == "" {
		return invalid("Expert expert_id and name are required")
	}
	if len(strings.Fields(profile.Name)) != 1 {
		return invalid("Expert name must not contain whitespace")
	}
	if scopeID != "" && profile.ScopeID != "" && profile.ScopeID != scopeID {
		return authorization.ErrForbidden
	}
	return normalizeExpertConfig(&expertConfig{
		Description: profile.Description, Version: profile.Version,
		Capabilities: profile.Capabilities, AllowedTools: profile.AllowedTools,
		InputSchema: profile.InputSchema, OutputSchema: profile.OutputSchema, Enabled: profile.Enabled,
		SkillBindings: fromEngineSkillBindings(profile.SkillBindings), AuxiliaryResourceIDs: profile.AuxiliaryResourceIDs,
	})
}

func expertConfigMap(config expertConfig) map[string]any {
	encoded, _ := json.Marshal(config)
	var value map[string]any
	_ = json.Unmarshal(encoded, &value)
	return value
}

func toEngineSkillBindings(bindings []skillBinding) []engine.SkillBinding {
	result := make([]engine.SkillBinding, 0, len(bindings))
	for _, binding := range bindings {
		result = append(result, engine.SkillBinding{SkillID: binding.SkillID, SkillVersionID: binding.SkillVersionID})
	}
	return result
}

func fromEngineSkillBindings(bindings []engine.SkillBinding) []skillBinding {
	result := make([]skillBinding, 0, len(bindings))
	for _, binding := range bindings {
		result = append(result, skillBinding{SkillID: binding.SkillID, SkillVersionID: binding.SkillVersionID})
	}
	return result
}

func validateObjectSchema(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		return err
	}
	if root, ok := schema["type"]; ok && root != "object" {
		return fmt.Errorf("schema root must be object")
	}
	return nil
}
