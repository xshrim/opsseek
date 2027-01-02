package skill

import (
	"context"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/resource"
	"testing"
)

type selectionCatalog struct {
	SkillReader
	items []Skill
}

func (c selectionCatalog) ListSkills(context.Context, string) ([]Skill, error) { return c.items, nil }

type selectionResources map[string]resource.Resource

func (r selectionResources) Get(_ context.Context, id string) (resource.Resource, error) {
	return r[id], nil
}

type countingSelectionResources struct {
	items map[string]resource.Resource
	reads int
}

func (r *countingSelectionResources) Get(context.Context, string) (resource.Resource, error) {
	panic("Get should not be used for skill selection")
}

func (r *countingSelectionResources) GetMetadataMany(_ context.Context, ids []string) ([]resource.Resource, error) {
	r.reads++
	items := make([]resource.Resource, 0, len(ids))
	for _, id := range ids {
		if item, ok := r.items[id]; ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func TestResolveBuiltinSkillsReusesResolvedObjectSet(t *testing.T) {
	document := ParsedDocument{FrontMatter: FrontMatter{Description: "database diagnostics", Metadata: map[string]string{"objects": "PostgreSQL", "tags": "诊断,数据库"}}}
	resources := &countingSelectionResources{items: map[string]resource.Resource{
		"database": {ID: "database", ScopeID: "scope", Kind: "PostgreSQL"},
	}}
	service := NewService(
		planStore{version: Version{ID: "version", SkillID: "skill", Status: "published", Document: document}},
		selectionCatalog{items: []Skill{{ID: "skill", Source: "built-in", Status: "active", DefaultVersionID: "version"}}},
		resources,
	)
	catalog, selected, err := service.ResolveBuiltinSkills(context.Background(), "scope", engine.SkillSelectionContext{
		ResourceIDs: []string{"database"}, Purpose: engine.PurposeDiagnosis, Question: "检查数据库",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resources.reads != 1 {
		t.Fatalf("resource metadata read %d times", resources.reads)
	}
	if len(catalog) != 1 || len(selected) != 1 || selected[0].ID != catalog[0].ID {
		t.Fatalf("catalog=%+v selected=%+v", catalog, selected)
	}
}

func (r selectionResources) GetMetadataMany(_ context.Context, ids []string) ([]resource.Resource, error) {
	items := make([]resource.Resource, 0, len(ids))
	for _, id := range ids {
		if item, ok := r[id]; ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func TestAutomaticPoolExcludesUserImportedAndCopiedSkills(t *testing.T) {
	document := ParsedDocument{FrontMatter: FrontMatter{Metadata: map[string]string{"objects": "PostgreSQL", "tags": "诊断,数据库", "source": "built-in"}}}
	for _, source := range []string{"user", "imported", "built-in"} {
		item := Skill{ID: "skill", Name: "custom", Source: source, Status: "active", DefaultVersionID: "version"}
		service := NewService(planStore{version: Version{ID: "version", SkillID: "skill", Status: "published", Document: document}}, selectionCatalog{items: []Skill{item}}, nil)
		selected, err := service.SelectBuiltinSkills(context.Background(), "scope", engine.SkillSelectionContext{ObjectKinds: []string{"PostgreSQL"}, Purpose: engine.PurposeDiagnosis})
		if err != nil {
			t.Fatal(err)
		}
		expected := 0
		if source == "built-in" {
			expected = 1
		}
		if len(selected) != expected {
			t.Fatalf("source %s selected %v; package metadata must not grant built-in status", source, selected)
		}
		catalog, err := service.ListBuiltinSkills(context.Background(), "scope", engine.SkillSelectionContext{})
		if err != nil || len(catalog) != expected {
			t.Fatalf("source %s catalog=%v error=%v", source, catalog, err)
		}
	}
}

func TestBuiltinCatalogUsesVersionTagsInsteadOfCatalogProjection(t *testing.T) {
	service := NewService(
		planStore{version: Version{
			ID:      "version",
			SkillID: "skill",
			Status:  "published",
			Document: ParsedDocument{FrontMatter: FrontMatter{Metadata: map[string]string{
				"objects": "PostgreSQL",
				"tags":    "current",
			}}},
		}},
		selectionCatalog{items: []Skill{{
			ID:               "skill",
			Name:             "database-builtin",
			Source:           "built-in",
			Status:           "active",
			DefaultVersionID: "version",
			Tags:             []string{"stale"},
		}}},
		nil,
	)
	catalog, err := service.ListBuiltinSkills(context.Background(), "scope", engine.SkillSelectionContext{})
	if err != nil || len(catalog) != 1 || catalog[0].Tags != "current" {
		t.Fatalf("catalog=%+v err=%v", catalog, err)
	}
}

func TestBuiltinSelectionDefersBroadContexts(t *testing.T) {
	service := NewService(nil, nil, nil)
	catalog := []engine.BuiltinSkillSummary{
		{ID: "app", ApplicableObjects: "application", Tags: "诊断,巡检"},
		{ID: "db", ApplicableObjects: "PostgreSQL", Tags: "诊断,连接"},
		{ID: "host", ApplicableObjects: "Host", Tags: "诊断, ,巡检"},
	}
	for _, tc := range []struct {
		kinds    []string
		question string
		eager    map[string]bool
	}{
		{[]string{"application", "PostgreSQL", "Host"}, "检查", map[string]bool{"app": true}},
		{[]string{"application", "PostgreSQL", "Host"}, "检查连接", map[string]bool{"app": true, "db": true}},
		{[]string{"Host"}, "检查", map[string]bool{"host": true}},
	} {
		items, err := service.SelectBuiltinSkills(context.Background(), "scope", engine.SkillSelectionContext{Catalog: catalog, ObjectKinds: tc.kinds, Question: tc.question})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if item.Preload != tc.eager[item.ID] {
				t.Fatalf("%s: unexpected preload %v", tc.question, items)
			}
		}
	}
}

func TestBuiltinSelectionPreloadsQuestionRelevantCrossSourceSkills(t *testing.T) {
	service := NewService(nil, nil, nil)
	catalog := []engine.BuiltinSkillSummary{
		{Source: "built-in", ID: "application-diagnosis-builtin", ApplicableObjects: "Application", Tags: "诊断,巡检"},
		{Source: "built-in", ID: "repository-diagnosis-builtin", ApplicableObjects: "Repository", Tags: "诊断,代码,实现"},
		{Source: "built-in", ID: "postgresql-diagnosis-builtin", ApplicableObjects: "PostgreSQL", Tags: "诊断,数据库,连接"},
	}
	items, err := service.SelectBuiltinSkills(context.Background(), "scope", engine.SkillSelectionContext{
		Catalog: catalog, ObjectKinds: []string{"Application", "Repository", "PostgreSQL"}, Purpose: engine.PurposeDiagnosis,
		Question: "请结合源码分析 Engine 的实现和数据库连接问题",
	})
	if err != nil {
		t.Fatal(err)
	}
	preloaded := map[string]bool{}
	for _, item := range items {
		preloaded[item.ID] = item.Preload
	}
	if !preloaded["repository-diagnosis-builtin"] || !preloaded["postgresql-diagnosis-builtin"] {
		t.Fatalf("relevant source skills were not preloaded: %#v", items)
	}
}

func TestBuiltinSelectionCarriesOverOnlyRelevantSkills(t *testing.T) {
	service := NewService(nil, nil, nil)
	catalog := []engine.BuiltinSkillSummary{
		{Source: "built-in", ID: "repository-diagnosis-builtin", VersionID: "v1", ApplicableObjects: "Repository", Tags: "诊断,代码"},
		{Source: "built-in", ID: "postgresql-diagnosis-builtin", VersionID: "v1", ApplicableObjects: "PostgreSQL", Tags: "诊断,数据库"},
	}
	items, err := service.SelectBuiltinSkills(context.Background(), "scope", engine.SkillSelectionContext{
		Catalog: catalog, ObjectKinds: []string{"Repository", "PostgreSQL"}, Purpose: engine.PurposeDiagnosis,
		Question: "继续分析源码实现", PreviousSkills: []engine.SkillActivationReference{{ID: "repository-diagnosis-builtin", VersionID: "v1"}, {ID: "postgresql-diagnosis-builtin", VersionID: "v1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.ID == "repository-diagnosis-builtin" && (!item.Carryover || !item.Preload) {
			t.Fatalf("relevant skill should carry over and preload: %#v", item)
		}
		if item.ID == "postgresql-diagnosis-builtin" && item.Preload {
			t.Fatalf("unrelated previous skill should remain on demand: %#v", item)
		}
	}
}

func TestBuiltinSelectionMatchesObjectsAndRanksUsage(t *testing.T) {
	input := engine.SkillSelectionContext{Purpose: engine.PurposeDiagnosis, Question: "数据库连接为什么耗尽"}
	kinds := map[string]bool{"postgresql": true, "repository": true}
	db, _ := matchBuiltinSkill("PostgreSQL", "诊断,数据库,连接", "查询数据库", input, kinds)
	repo, _ := matchBuiltinSkill("Repository", "诊断,代码", "分析代码", input, kinds)
	if db <= repo || repo == 0 {
		t.Fatalf("ranking db=%d repository=%d", db, repo)
	}
	if missing, _ := matchBuiltinSkill("Host", "诊断", "主机", input, kinds); missing != 0 {
		t.Fatal("unrelated object matched")
	}
	if inspection, _ := matchBuiltinSkill("PostgreSQL", "巡检,数据库", "数据库巡检", input, kinds); inspection == 0 {
		t.Fatal("matching resource unexpectedly excluded")
	}
	if untagged, _ := matchBuiltinSkill("PostgreSQL", "", "数据库", input, kinds); untagged == 0 {
		t.Fatal("untagged skill excluded")
	}
}

func TestBuiltinSelectionExcludesOppositePurpose(t *testing.T) {
	service := NewService(nil, nil, nil)
	catalog := []engine.BuiltinSkillSummary{
		{Source: "built-in", ID: "postgresql-diagnosis-builtin", ApplicableObjects: "PostgreSQL", Tags: "诊断,数据库"},
		{Source: "built-in", ID: "postgresql-inspection-builtin", ApplicableObjects: "PostgreSQL", Tags: "巡检,数据库"},
	}
	items, err := service.SelectBuiltinSkills(context.Background(), "scope", engine.SkillSelectionContext{Catalog: catalog, ObjectKinds: []string{"PostgreSQL"}, Purpose: engine.PurposeDiagnosis})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "postgresql-diagnosis-builtin" {
		t.Fatalf("diagnosis selection=%+v", items)
	}
	items, err = service.SelectBuiltinSkills(context.Background(), "scope", engine.SkillSelectionContext{Catalog: catalog, ObjectKinds: []string{"PostgreSQL"}, Purpose: engine.PurposeInspection})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "postgresql-inspection-builtin" {
		t.Fatalf("inspection selection=%+v", items)
	}
}

func TestAutomaticSelectionLoadsUserSkillBoundToCurrentMCP(t *testing.T) {
	document := ParsedDocument{FrontMatter: FrontMatter{Description: "使用订单 MCP 服务", Metadata: map[string]string{"objects": "MCP·mcp-1", "tags": "诊断"}}}
	mcpID := "mcp-1"
	service := NewService(
		planStore{version: Version{ID: "version", SkillID: "skill", Status: "published", Document: document}},
		selectionCatalog{items: []Skill{{ID: "skill", Name: "orders-mcp", Source: "user", Status: "active", DefaultVersionID: "version"}}},
		selectionResources{
			"mcp-1":    {ID: "mcp-1", ScopeID: "scope", Kind: "MCP"},
			"database": {ID: "database", ScopeID: "scope", Kind: "PostgreSQL", AgentRef: &mcpID},
		},
	)
	input := engine.SkillSelectionContext{ResourceIDs: []string{"mcp-1"}, Purpose: engine.PurposeDiagnosis}
	catalog, err := service.ListBuiltinSkills(context.Background(), "scope", input)
	if err != nil || len(catalog) != 1 || catalog[0].SkillID != "skill" {
		t.Fatalf("catalog=%+v err=%v", catalog, err)
	}
	selected, err := service.SelectBuiltinSkills(context.Background(), "scope", engine.SkillSelectionContext{Catalog: catalog, ResourceIDs: []string{"mcp-1"}, Purpose: engine.PurposeDiagnosis})
	if err != nil || len(selected) != 1 || selected[0].SkillID != "skill" || !selected[0].Preload {
		t.Fatalf("selected=%+v err=%v", selected, err)
	}
	selected, err = service.SelectBuiltinSkills(context.Background(), "scope", engine.SkillSelectionContext{Catalog: catalog, ResourceIDs: []string{"database"}, Purpose: engine.PurposeDiagnosis})
	if err != nil || len(selected) != 1 || selected[0].SkillID != "skill" {
		t.Fatalf("agent resource did not match bound MCP: selected=%+v err=%v", selected, err)
	}
}

func TestAutomaticMCPSelectionRequiresSkillExecute(t *testing.T) {
	document := ParsedDocument{FrontMatter: FrontMatter{Description: "使用订单 MCP 服务", Metadata: map[string]string{"objects": "MCP·mcp-1", "tags": "诊断"}}}
	service := NewService(
		planStore{version: Version{ID: "version", SkillID: "skill", Status: "published", Document: document}},
		selectionCatalog{items: []Skill{{ID: "skill", Name: "orders-mcp", Source: "user", Status: "active", DefaultVersionID: "version"}}},
		selectionResources{"mcp-1": {ID: "mcp-1", ScopeID: "scope", Kind: "MCP"}},
	)
	ctx := authorization.WithCapabilityFilter(context.Background(), authorization.ScopeFilter{SubjectID: "user", Permission: authorization.SkillExecute})
	catalog, err := service.ListBuiltinSkills(ctx, "scope", engine.SkillSelectionContext{ResourceIDs: []string{"mcp-1"}, Purpose: engine.PurposeDiagnosis})
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog) != 0 {
		t.Fatalf("unauthorized MCP skill must be excluded, got %#v", catalog)
	}
}
