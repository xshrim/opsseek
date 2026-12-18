package expert

import (
	"context"
	"errors"
	"strings"
	"testing"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
)

type fakeExpertCatalog struct{ items map[string]Expert }

func (f fakeExpertCatalog) GetExpert(_ context.Context, id string) (Expert, error) {
	item, ok := f.items[id]
	if !ok {
		return Expert{}, ErrNotFound
	}
	return item, nil
}
func (f fakeExpertCatalog) ListExperts(context.Context, string) ([]Expert, error) {
	items := make([]Expert, 0, len(f.items))
	for _, item := range f.items {
		items = append(items, item)
	}
	return items, nil
}
func (f fakeExpertCatalog) GetVisibleExpert(_ context.Context, _, id string) (Expert, error) {
	item, ok := f.items[id]
	if !ok {
		return Expert{}, authorization.ErrForbidden
	}
	return item, nil
}

type validatingExpertCatalog struct {
	fakeExpertCatalog
	validatedScope string
	err            error
}

var _ expertReferenceValidator = (*validatingExpertCatalog)(nil)

func (f *validatingExpertCatalog) ValidateExpertReferences(_ context.Context, scopeID string, _ expertConfig) error {
	f.validatedScope = scopeID
	return f.err
}

func TestExpertResolverValidatesAndReturnsContract(t *testing.T) {
	config := map[string]any{
		"version": 2, "description": "Database specialist", "capabilities": []any{"text", "tool_calling"},
		"allowed_tools": []any{"connector_postgresql_inspect"}, "enabled": true,
		"input_schema": map[string]any{"type": "object"},
	}
	catalog := fakeExpertCatalog{items: map[string]Expert{
		"profile-1": {ID: "profile-1", ScopeID: "scope-1", Status: "active", Name: "PostgreSQL-expert", Config: config},
	}}
	profile, err := NewResolver(catalog, fakeExpertVersionStore{published: ExpertVersion{ID: "version-1", ExpertID: "profile-1", Version: 2, Config: config}}).Resolve(context.Background(), "scope-1", "profile-1")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if profile.Name != "PostgreSQL-expert" || profile.Version != 2 || len(profile.AllowedTools) != 1 {
		t.Fatalf("profile = %+v", profile)
	}
}

func TestExpertResolverRejectsWhitespaceName(t *testing.T) {
	catalog := fakeExpertCatalog{items: map[string]Expert{
		"profile-1": {ID: "profile-1", ScopeID: "scope-1", Status: "active", Name: "PostgreSQL expert", Config: map[string]any{"version": 1, "description": "x", "enabled": true}},
	}}
	if _, err := NewResolver(catalog, nil).Resolve(context.Background(), "scope-1", "profile-1"); err == nil || !strings.Contains(err.Error(), "must not contain whitespace") {
		t.Fatalf("whitespace expert name error = %v", err)
	}
}

func TestExpertResolverRejectsUnauthorizedAndDisabledProfiles(t *testing.T) {
	catalog := fakeExpertCatalog{items: map[string]Expert{
		"profile-1": {ID: "profile-1", ScopeID: "scope-1", Status: "active", Config: map[string]any{"version": 1, "description": "x", "enabled": true}},
		"profile-2": {ID: "profile-2", ScopeID: "scope-1", Status: "disabled", Config: map[string]any{"version": 1, "description": "x", "enabled": true}},
	}}
	resolver := NewResolver(catalog, nil)
	denied := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{ScopeIDs: []string{"other"}})
	if _, err := resolver.Resolve(denied, "scope-1", "profile-1"); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("unauthorized Resolve() error = %v", err)
	}
	if _, err := resolver.Resolve(context.Background(), "scope-1", "profile-2"); err == nil {
		t.Fatal("disabled profile was accepted")
	}
}

func TestExpertExecutionVisibilityRequiresUseCapability(t *testing.T) {
	catalog := fakeExpertCatalog{items: map[string]Expert{
		"allowed": {ID: "allowed", ScopeID: "scope-1", Status: "active", Name: "allowed"},
	}}
	service := NewService(nil, catalog)
	ctx := authorization.WithCapabilityFilter(context.Background(), authorization.ScopeFilter{
		SubjectID: "user-1", Permission: authorization.ExpertUse, ScopeIDs: []string{"scope-1"},
	})
	items, err := service.ListExperts(ctx, "scope-1")
	if err != nil || len(items) != 1 || items[0].ID != "allowed" {
		t.Fatalf("visible experts = %+v, err = %v", items, err)
	}
	denied := authorization.WithCapabilityFilter(context.Background(), authorization.ScopeFilter{
		SubjectID: "user-1", Permission: authorization.ExpertManage, ScopeIDs: []string{"scope-1"},
	})
	items, err = service.ListExperts(denied, "scope-1")
	if err != nil || len(items) != 0 {
		t.Fatalf("experts without use capability = %+v, err = %v", items, err)
	}
}

func TestExpertResolverRejectsMissingUseCapability(t *testing.T) {
	catalog := fakeExpertCatalog{items: map[string]Expert{
		"expert": {ID: "expert", ScopeID: "scope-1", Status: "active", Name: "expert"},
	}}
	ctx := authorization.WithCapabilityFilter(context.Background(), authorization.ScopeFilter{
		SubjectID: "user-1", Permission: authorization.ExpertManage, ScopeIDs: []string{"scope-1"},
	})
	_, err := NewResolver(catalog, fakeExpertVersionStore{published: ExpertVersion{
		ID: "version-1", ExpertID: "expert", Version: 1,
		Config: map[string]any{"version": 1, "description": "x", "enabled": true},
	}}).Resolve(ctx, "scope-1", "expert")
	if !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("missing ExpertUse error = %v", err)
	}
}

func TestExpertResolverRejectsInvalidContract(t *testing.T) {
	config := map[string]any{"version": 1, "description": "x", "allowed_tools": []any{"bad tool"}, "enabled": true}
	catalog := fakeExpertCatalog{items: map[string]Expert{
		"profile-1": {ID: "profile-1", ScopeID: "scope-1", Status: "active", Name: "expert", Config: config},
	}}
	_, err := NewResolver(catalog, fakeExpertVersionStore{published: ExpertVersion{ID: "version-1", ExpertID: "profile-1", Version: 1, Config: config}}).Resolve(context.Background(), "scope-1", "profile-1")
	if err == nil || !strings.Contains(err.Error(), "invalid allowed tool") {
		t.Fatalf("invalid contract error = %v", err)
	}
}

func TestExpertResolverUsesPublishedVersion(t *testing.T) {
	catalog := fakeExpertCatalog{items: map[string]Expert{
		"profile-1": {ID: "profile-1", ScopeID: "scope-1", Status: "active", Name: "expert", Config: map[string]any{"version": 1, "description": "old", "enabled": true}},
	}}
	versions := fakeExpertVersionStore{published: ExpertVersion{ID: "version-2", ExpertID: "profile-1", Version: 2, Config: map[string]any{"version": 2, "description": "new", "enabled": true}}}
	profile, err := NewResolver(catalog, versions).Resolve(context.Background(), "scope-1", "profile-1")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if profile.Version != 2 || profile.Description != "new" {
		t.Fatalf("published profile = %+v", profile)
	}
}

func TestExpertResolverRevalidatesPublishedReferencesForExecutionScope(t *testing.T) {
	catalog := &validatingExpertCatalog{fakeExpertCatalog: fakeExpertCatalog{items: map[string]Expert{
		"profile-1": {ID: "profile-1", ScopeID: "platform", Status: "active", Name: "expert", Config: map[string]any{
			"version": 1, "description": "inspect", "enabled": true,
		}},
	}}}
	versions := fakeExpertVersionStore{published: ExpertVersion{ID: "version-2", ExpertID: "profile-1", Version: 2, Config: map[string]any{
		"version": 2, "description": "published", "enabled": true,
		"skill_bindings": []map[string]any{{"skill_id": "skill-1", "skill_version_id": "skill-version-2"}},
	}}}
	if _, err := NewResolver(catalog, versions).Resolve(context.Background(), "project-1", "profile-1"); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if catalog.validatedScope != "project-1" {
		t.Fatalf("validated scope = %q, want execution scope", catalog.validatedScope)
	}
}

func TestExpertResolverAllowsPlatformExpertFromAuthorizedProjectScope(t *testing.T) {
	config := map[string]any{"version": 1, "description": "inspect", "enabled": true}
	catalog := fakeExpertCatalog{items: map[string]Expert{
		"platform-expert": {ID: "platform-expert", ScopeID: "platform", Status: "active", Name: "expert", Config: config},
	}}
	ctx := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{ScopeIDs: []string{"project"}})
	profile, err := NewResolver(catalog, fakeExpertVersionStore{published: ExpertVersion{ID: "version-1", ExpertID: "platform-expert", Version: 1, Config: config}}).Resolve(ctx, "project", "platform-expert")
	if err != nil || profile.ExpertID != "platform-expert" {
		t.Fatalf("platform expert must be usable from an authorized child scope: profile=%+v err=%v", profile, err)
	}
}

func TestExpertResolverRejectsReferencesUnavailableAtExecution(t *testing.T) {
	config := map[string]any{"version": 1, "description": "inspect", "enabled": true}
	catalog := &validatingExpertCatalog{
		fakeExpertCatalog: fakeExpertCatalog{items: map[string]Expert{
			"profile-1": {ID: "profile-1", ScopeID: "scope-1", Status: "active", Name: "expert", Config: config},
		}},
		err: errors.New("skill version is unavailable"),
	}
	_, err := NewResolver(catalog, fakeExpertVersionStore{published: ExpertVersion{ID: "version-1", ExpertID: "profile-1", Version: 1, Config: config}}).Resolve(context.Background(), "scope-1", "profile-1")
	if err == nil || !strings.Contains(err.Error(), "skill version is unavailable") {
		t.Fatalf("Resolve() error = %v", err)
	}
}

func TestExpertResolverDoesNotRestrictExecutionTargets(t *testing.T) {
	config := map[string]any{"version": 1, "description": "Inspect selected systems and summarize.", "enabled": true}
	catalog := fakeExpertCatalog{items: map[string]Expert{
		"expert": {ID: "expert", ScopeID: "scope-1", Status: "active", Name: "OperationsLead", Config: config},
	}}
	profile, err := NewResolver(catalog, fakeExpertVersionStore{published: ExpertVersion{ID: "version-1", ExpertID: "expert", Version: 1, Config: config}}).Resolve(context.Background(), "scope-1", "expert")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if profile.Description == "" || len(profile.AuxiliaryResourceIDs) != 0 {
		t.Fatalf("resolved expert contains unexpected target restrictions: %+v", profile)
	}
}

func TestParseExpertGroupConfigUsesDescription(t *testing.T) {
	config, err := parseExpertGroupConfig(map[string]any{
		"version":     1,
		"description": "  coordinate evidence  ",
		"enabled":     true,
	})
	if err != nil {
		t.Fatalf("parseExpertGroupConfig() error = %v", err)
	}
	if config.Description != "coordinate evidence" {
		t.Fatalf("normalized config = %+v", config)
	}
}

func TestValidateExpertChecksDirectRunnerProfiles(t *testing.T) {
	profile := engine.Expert{ExpertID: "profile-1", ScopeID: "scope-1", Name: "expert", Version: 1, Description: "x", Enabled: false}
	if err := validateExpert(profile, "scope-1"); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("expected disabled profile error, got %v", err)
	}
	profile.Enabled = true
	profile.ScopeID = "scope-2"
	if err := validateExpert(profile, "scope-1"); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("expected scope mismatch forbidden, got %v", err)
	}
}

type fakeExpertVersionStore struct{ published ExpertVersion }

func (f fakeExpertVersionStore) CreateExpertVersion(context.Context, string, map[string]any, string) (ExpertVersion, error) {
	return ExpertVersion{}, nil
}
func (f fakeExpertVersionStore) ListExpertVersions(context.Context, string) ([]ExpertVersion, error) {
	return nil, nil
}
func (f fakeExpertVersionStore) GetPublishedExpertVersion(context.Context, string) (ExpertVersion, error) {
	return f.published, nil
}
func (f fakeExpertVersionStore) PublishExpertVersion(context.Context, string, string) (ExpertVersion, error) {
	return f.published, nil
}
func (f fakeExpertVersionStore) DisableExpertVersion(context.Context, string, string) (ExpertVersion, error) {
	return f.published, nil
}
