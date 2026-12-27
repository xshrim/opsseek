package diagnosis

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	appdomain "opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/resource"
)

type scopeToolApplications struct{ fakeApplications }

func (scopeToolApplications) DiagnosticScopeTeams(context.Context, string, int, int) (appdomain.DiagnosticScopePage[appdomain.DiagnosticScopeTeam], error) {
	return appdomain.DiagnosticScopePage[appdomain.DiagnosticScopeTeam]{Items: []appdomain.DiagnosticScopeTeam{{Name: "Payments", Status: "active", ProjectCount: 2}}}, nil
}
func (scopeToolApplications) DiagnosticScopeContext(context.Context, string) (appdomain.DiagnosticScopeContext, error) {
	return appdomain.DiagnosticScopeContext{ScopeType: "project", TeamName: "Commerce Team", ProjectName: "Commerce", ProjectID: "commerce"}, nil
}
func (scopeToolApplications) DiagnosticScopeProjects(context.Context, string, string, int, int) (appdomain.DiagnosticScopePage[appdomain.DiagnosticScopeProject], error) {
	return appdomain.DiagnosticScopePage[appdomain.DiagnosticScopeProject]{Items: []appdomain.DiagnosticScopeProject{{ID: "checkout", Name: "Checkout", Status: "active", ApplicationCount: 1}}}, nil
}
func (scopeToolApplications) DiagnosticScopeApplications(context.Context, string, string, string, string, int, int) (appdomain.DiagnosticScopePage[appdomain.DiagnosticScopeApplication], error) {
	return appdomain.DiagnosticScopePage[appdomain.DiagnosticScopeApplication]{Items: []appdomain.DiagnosticScopeApplication{{ID: "orders", Name: "Orders", RuntimeKind: appdomain.RuntimeDocker}}, Total: 1, Limit: 100}, nil
}
func (scopeToolApplications) DiagnosticApplicationContextByLocator(context.Context, string, string, string) (appdomain.DiagnosticContext, error) {
	return appdomain.DiagnosticContext{Application: appdomain.DiagnosticApplication{ID: "internal-app-id", Name: "Orders"}, Resources: []appdomain.DiagnosticResource{{ID: "internal-resource-id", Name: "Postgres", Kind: "postgresql"}}}, nil
}

type missingScopeToolApplications struct{ scopeToolApplications }

func (missingScopeToolApplications) DiagnosticApplicationContextByLocator(context.Context, string, string, string) (appdomain.DiagnosticContext, error) {
	return appdomain.DiagnosticContext{}, appdomain.ErrNotFound
}

type multiScopeToolApplications struct{ scopeToolApplications }

func (multiScopeToolApplications) DiagnosticApplicationContextByLocator(context.Context, string, string, string) (appdomain.DiagnosticContext, error) {
	return appdomain.DiagnosticContext{Application: appdomain.DiagnosticApplication{ID: "app-1", Name: "Orders"}, Resources: []appdomain.DiagnosticResource{
		{ID: "resource-1", Name: "visible", Kind: "PostgreSQL", Status: "active"},
		{ID: "resource-2", Name: "hidden", Kind: "Redis", Status: "active"},
		{ID: "resource-3", Name: "disabled", Kind: "Host", Status: "disabled"},
	}}, nil
}

type scopeToolResources struct {
	items map[string]resource.Resource
	calls int
}

func (r *scopeToolResources) Get(_ context.Context, id string) (resource.Resource, error) {
	item, ok := r.items[id]
	if !ok {
		return resource.Resource{}, resource.ErrNotFound
	}
	return item, nil
}

func (r *scopeToolResources) GetMetadataMany(_ context.Context, ids []string) ([]resource.Resource, error) {
	r.calls++
	items := make([]resource.Resource, 0, len(ids))
	for _, id := range ids {
		if item, ok := r.items[id]; ok {
			items = append(items, item)
		}
	}
	return items, nil
}

type recordingScopeApplications struct {
	scopeToolApplications
	teamName    string
	projectName string
}

func (s *recordingScopeApplications) DiagnosticScopeApplications(_ context.Context, _, teamName, projectName, _ string, _, _ int) (appdomain.DiagnosticScopePage[appdomain.DiagnosticScopeApplication], error) {
	s.teamName = teamName
	s.projectName = projectName
	return appdomain.DiagnosticScopePage[appdomain.DiagnosticScopeApplication]{Limit: 100}, nil
}

func TestDiagnosticScopeToolsAreBoundedAndStripInternalIDs(t *testing.T) {
	service := &Service{applications: scopeToolApplications{}}
	tools := service.diagnosticScopeTools(context.Background(), "scope-1")
	if len(tools) != 4 {
		t.Fatalf("tool count = %d", len(tools))
	}
	applicationsSchema := string(tools[2].Definition().InputSchema)
	if !strings.Contains(applicationsSchema, `"project_name"`) || !strings.Contains(applicationsSchema, `绝不能填写项目名`) {
		t.Fatalf("application scope tool does not distinguish project and team names: %s", applicationsSchema)
	}
	applicationsDescription := tools[2].Definition().Description
	if !strings.Contains(applicationsDescription, "当前团队") || !strings.Contains(applicationsDescription, "diagnosis_application_context") || !strings.Contains(tools[3].Definition().Description, "绝不能用于列出团队/项目") {
		t.Fatalf("application-list and application-detail tools are not clearly distinguished: %q / %q", applicationsDescription, tools[3].Definition().Description)
	}
	for _, item := range tools {
		definition := item.Definition()
		if definition.Source != scopeToolSource || !definition.ReadOnly {
			t.Fatalf("definition = %#v", definition)
		}
	}
	result, err := tools[3].Invoke(context.Background(), map[string]any{"application_id": "orders"})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(result.Output)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "internal-app-id") || strings.Contains(string(encoded), "internal-resource-id") {
		t.Fatalf("internal IDs leaked from scope tool: %v", result.Output)
	}
	if result.SkillContext == nil || len(result.SkillContext.ResourceIDs) != 1 || result.SkillContext.ResourceIDs[0] != "internal-resource-id" {
		t.Fatalf("server-side skill context missing: %#v", result.SkillContext)
	}
	encoded, err = json.Marshal(result)
	if err != nil || strings.Contains(string(encoded), "internal-resource-id") {
		t.Fatalf("server-only facts serialized: %s %v", encoded, err)
	}
}

func TestDiagnosticScopeApplicationToolPassesTeamAndProjectNamesSeparately(t *testing.T) {
	applications := &recordingScopeApplications{}
	tools := (&Service{applications: applications}).diagnosticScopeTools(context.Background(), "scope-1")
	tool := tools[2]
	if _, err := tool.Invoke(context.Background(), map[string]any{"team_name": "Commerce Team"}); err != nil {
		t.Fatal(err)
	}
	if applications.teamName != "Commerce Team" || applications.projectName != "" {
		t.Fatalf("team query filters = team %q, project %q", applications.teamName, applications.projectName)
	}
	if _, err := tool.Invoke(context.Background(), map[string]any{"project_name": "Commerce"}); err != nil {
		t.Fatal(err)
	}
	if applications.teamName != "" || applications.projectName != "Commerce" {
		t.Fatalf("project query filters = team %q, project %q", applications.teamName, applications.projectName)
	}
}

func TestDiagnosticApplicationContextMissDoesNotTerminateObjectResolution(t *testing.T) {
	service := &Service{applications: missingScopeToolApplications{}}
	tools := service.diagnosticScopeTools(context.Background(), "scope-1")
	definition := tools[3].Definition()
	if !strings.Contains(definition.Description, "targets") || !strings.Contains(string(definition.InputSchema), "application_name") {
		t.Fatalf("application lookup definition is ambiguous: %#v", definition)
	}
	result, err := tools[3].Invoke(context.Background(), map[string]any{"application_name": "git"})
	if err != nil {
		t.Fatalf("not-found application should be a recoverable result: %v", err)
	}
	encoded, err := json.Marshal(result.Output)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"found":false`) || !strings.Contains(string(encoded), "resource-specific tools") {
		t.Fatalf("application miss did not direct the model to continue object resolution: %s", encoded)
	}
}

func TestDiagnosticApplicationContextBatchesAndFiltersResourceMetadata(t *testing.T) {
	resources := &scopeToolResources{items: map[string]resource.Resource{
		"resource-1": {ID: "resource-1", ScopeID: "scope-1", Status: "active"},
		"resource-2": {ID: "resource-2", ScopeID: "scope-2", Status: "active"},
		"resource-3": {ID: "resource-3", ScopeID: "scope-1", Status: "disabled"},
	}}
	service := &Service{applications: multiScopeToolApplications{}, resources: resources}
	ctx := authorization.WithResourceUseFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"scope-1"}})
	result, err := service.diagnosticScopeTools(ctx, "scope-1")[3].Invoke(ctx, map[string]any{"application_id": "app-1"})
	if err != nil {
		t.Fatalf("application context tool error = %v", err)
	}
	if resources.calls != 1 {
		t.Fatalf("metadata batch calls = %d, want one", resources.calls)
	}
	if len(result.DiscoveredResources) != 1 || result.DiscoveredResources[0].ID != "resource-1" {
		t.Fatalf("discovered resources = %+v, want only the active authorized resource", result.DiscoveredResources)
	}
}

func TestDiagnosticScopeApplicationPageSerializationStaysBounded(t *testing.T) {
	page := appdomain.DiagnosticScopePage[appdomain.DiagnosticScopeApplication]{Items: make([]appdomain.DiagnosticScopeApplication, 0, 100), Total: 50000, Limit: 100}
	for index := 0; index < 100; index++ {
		page.Items = append(page.Items, appdomain.DiagnosticScopeApplication{
			TeamName: fmt.Sprintf("team-%d", index%50), ProjectName: fmt.Sprintf("project-%d", index), ProjectID: fmt.Sprintf("project-%d", index),
			ID: fmt.Sprintf("app-%d", index), Name: fmt.Sprintf("application-%d", index), RuntimeKind: appdomain.RuntimeDocker, Status: "active", InstanceCount: 2,
		})
	}
	encoded, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) >= 50000 {
		t.Fatalf("one bounded page is too large: %d bytes", len(encoded))
	}
}

func TestWithAuthorizationContextPreservesServerFilters(t *testing.T) {
	source := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{SubjectID: "user-1", ScopeIDs: []string{"scope-1"}})
	source = authorization.WithResourceFilter(source, authorization.ResourceFilter{SubjectID: "user-1", ScopeIDs: []string{"scope-1"}, ResourceIDs: []string{"resource-1"}})
	source = authorization.WithResourceUseFilter(source, authorization.ResourceFilter{SubjectID: "user-1", ScopeIDs: []string{"scope-1"}, ResourceIDs: []string{"resource-2"}})
	source = authorization.WithResourceReadFilter(source, authorization.ResourceFilter{SubjectID: "user-1", ScopeIDs: []string{"scope-1"}, ResourceIDs: []string{"resource-3"}})
	got := withAuthorizationContext(context.Background(), source)
	if filter, ok := authorization.ScopeFilterFromContext(got); !ok || !filter.Allows("scope-1") {
		t.Fatalf("scope filter was not preserved: %#v, %v", filter, ok)
	}
	if filter, ok := authorization.ResourceFilterFromContext(got); !ok || !filter.Allows("", "resource-1") {
		t.Fatalf("resource filter was not preserved: %#v, %v", filter, ok)
	}
	if filter, ok := authorization.ResourceUseFilterFromContext(got); !ok || !filter.Allows("", "resource-2") {
		t.Fatalf("resource-use filter was not preserved: %#v, %v", filter, ok)
	}
	if filter, ok := authorization.ResourceReadFilterFromContext(got); !ok || !filter.Allows("", "resource-3") {
		t.Fatalf("resource-read filter was not preserved: %#v, %v", filter, ok)
	}
}
