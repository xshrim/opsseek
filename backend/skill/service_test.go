package skill

import (
	"context"
	"strings"
	"testing"

	"opsseek/backend/authorization"
)

func TestPackageFromInputRejectsInvalidFileSets(t *testing.T) {
	doc := FileInput{Path: "SKILL.md", Content: []byte(testSkillDocument)}
	for name, files := range map[string][]FileInput{
		"empty":          nil,
		"missing root":   {{Path: "README.md", Content: []byte("hello")}},
		"duplicate":      {doc, doc},
		"case collision": {doc, {Path: "skill.md", Content: doc.Content}},
		"noncanonical":   {doc, {Path: "references/../secret", Content: nil}},
		"parent":         {doc, {Path: "references", Content: nil}, {Path: "references/tools.md", Content: nil}},
		"too large":      {doc, {Path: "assets/large", Content: make([]byte, MaxPackageFileBytes+1)}},
		"nested skill":   {doc, {Path: "child/SKILL.md", Content: doc.Content}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := packageFromInput(files); err == nil {
				t.Fatal("accepted invalid files")
			}
		})
	}
}

func TestApplyImportSelectionUpdatesSkillMetadata(t *testing.T) {
	pkg, err := packageFromInput([]FileInput{{Path: "SKILL.md", Content: []byte(testSkillDocument)}})
	if err != nil {
		t.Fatal(err)
	}
	displayName := "数据库巡检"
	description := "检查数据库连接和慢查询"
	license := "MIT"
	compatibility := "需要 PostgreSQL 14 或更高版本"
	allowedTools := "repository_search repository_file"
	version := "2.1.0"
	updated, err := applyImportSelection(pkg, ImportSelection{
		Name:              &displayName,
		Description:       &description,
		License:           &license,
		Compatibility:     &compatibility,
		AllowedTools:      &allowedTools,
		Version:           &version,
		ApplicableObjects: []string{"PostgreSQL", "MCP"},
		Tags:              []string{"诊断", "数据库"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Document.FrontMatter.Name != "demo-skill" || updated.Document.FrontMatter.Description != description || updated.Document.FrontMatter.License != license || updated.Document.FrontMatter.Compatibility != compatibility || updated.Document.FrontMatter.AllowedTools == nil || *updated.Document.FrontMatter.AllowedTools != allowedTools || updated.Document.FrontMatter.Metadata["display"] != displayName || updated.Document.FrontMatter.Metadata["version"] != version || updated.Document.FrontMatter.Metadata["objects"] != "PostgreSQL, MCP" || updated.Document.FrontMatter.Metadata["tags"] != "诊断, 数据库" {
		t.Fatalf("unexpected document: %#v", updated.Document.FrontMatter)
	}
	if updated.SHA256 == pkg.SHA256 {
		t.Fatal("metadata update did not change package hash")
	}
	cleared, err := applyImportSelection(updated, ImportSelection{
		ApplicableObjects: []string{},
		Tags:              []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	objects, hasObjects := cleared.Document.FrontMatter.Metadata["objects"]
	tags, hasTags := cleared.Document.FrontMatter.Metadata["tags"]
	if !hasObjects || objects != "" || !hasTags || tags != "" {
		t.Fatalf("empty metadata keys were not retained: %#v", cleared.Document.FrontMatter.Metadata)
	}
}

func TestApplyImportSelectionAddsLicenseAndAllowedToolsDefaults(t *testing.T) {
	document := strings.Replace(testSkillDocument, "allowed-tools: Read Bash(git:*)\n", "", 1)
	pkg, err := packageFromInput([]FileInput{{Path: "SKILL.md", Content: []byte(document)}})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := applyImportSelection(pkg, ImportSelection{})
	if err != nil {
		t.Fatal(err)
	}
	frontMatter := updated.Document.FrontMatter
	if frontMatter.License != "MIT" || frontMatter.AllowedTools == nil || *frontMatter.AllowedTools != "" {
		t.Fatalf("unexpected defaults: %#v", frontMatter)
	}
	if _, exists := frontMatter.Fields["license"]; !exists {
		t.Fatal("license field was omitted")
	}
	if _, exists := frontMatter.Fields["allowed-tools"]; !exists {
		t.Fatal("allowed-tools field was omitted")
	}
}

type planStore struct {
	Store
	version Version
}

type draftStore struct {
	Store
	called  bool
	input   CreateVersionInput
	version Version
}

type patchStore struct {
	Store
	patch SkillPatch
}

type importStore struct {
	Store
	imports []packageImport
}

type publishStore struct {
	Store
	version   Version
	versions  []Version
	published bool
	actorID   string
}

func (s *patchStore) UpdateSkill(_ context.Context, id string, patch SkillPatch) (Skill, error) {
	s.patch = patch
	return Skill{ID: id, Name: "demo-skill", Status: *patch.Status}, nil
}

func (s *importStore) Import(_ context.Context, _ string, _ string, _ string, imports []packageImport) ([]Version, error) {
	s.imports = imports
	return []Version{{ID: "version", SkillID: "skill"}}, nil
}

func (s *publishStore) GetVersion(context.Context, string) (Version, error) {
	return s.version, nil
}

func (s *publishStore) ListVersions(context.Context, string) ([]Version, error) {
	return s.versions, nil
}

func (s *publishStore) PublishVersion(_ context.Context, _, _ string, note, actorID string) (Version, error) {
	s.published = true
	s.actorID = actorID
	s.version.ReleaseNote = note
	s.version.Status = "published"
	return s.version, nil
}

func TestImportWritesNormalizedSkillTagsToPackage(t *testing.T) {
	store := &importStore{}
	service := NewService(store, nil, nil)
	ctx := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{ScopeIDs: []string{"scope"}})
	_, err := service.Import(ctx, "actor", ImportInput{
		ScopeID:  "scope",
		Filename: "SKILL.md",
		Content:  []byte(testSkillDocument),
		Selections: []ImportSelection{{
			Root: ".",
			Tags: []string{" database ", "database", "", "incident"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(store.imports) != 1 || store.imports[0].Package.Document.FrontMatter.Metadata["tags"] != "database, incident" {
		t.Fatalf("import package tags = %#v", store.imports)
	}
}

func (s *draftStore) UpdateVersion(_ context.Context, skillID, versionID, sourceVersionID string, note *string, pkg *Package) (Version, error) {
	s.called = true
	releaseNote := ""
	if note != nil {
		releaseNote = *note
	}
	if pkg == nil {
		return Version{ReleaseNote: releaseNote}, nil
	}
	s.input = CreateVersionInput{SkillID: skillID, VersionID: versionID, SourceVersionID: sourceVersionID, ReleaseNote: releaseNote, Files: []FileInput{{Path: "SKILL.md", Content: pkg.Files[0].Content}}}
	return Version{ID: versionID, SkillID: skillID, Status: "draft", ReleaseNote: releaseNote}, nil
}

func (s planStore) GetVersion(context.Context, string) (Version, error) { return s.version, nil }
func (s planStore) GetVersions(_ context.Context, ids []string) ([]Version, error) {
	if len(ids) == 0 {
		return []Version{}, nil
	}
	return []Version{s.version}, nil
}
func (s planCatalog) FindBuiltin(context.Context, string, string) (Skill, error) {
	if s.item.ID == "" {
		return Skill{}, ErrNotFound
	}
	return s.item, nil
}

type planCatalog struct{ item Skill }

func (c planCatalog) GetSkill(context.Context, string) (Skill, error) { return c.item, nil }
func (c planCatalog) ListSkills(context.Context, string) ([]Skill, error) {
	return []Skill{c.item}, nil
}

func TestResolvePlanDistinguishesAbsentAndEmptyTools(t *testing.T) {
	for _, decl := range []string{"", "allowed-tools: ''\n", "allowed-tools: read_resource list_resources\n"} {
		doc, err := ParseDocument([]byte("---\nname: demo-skill\ndescription: Inspect evidence.\n" + decl + "---\nUse evidence."))
		if err != nil {
			t.Fatal(err)
		}
		v := Version{ID: "version", SkillID: "skill", Status: "published", Document: doc}
		s := NewService(planStore{version: v}, planCatalog{Skill{ID: "skill", ScopeID: "scope", Status: "active", DefaultVersionID: "version"}}, nil)
		plan, err := s.ResolvePlan(context.Background(), "scope", "skill", "")
		if err != nil || plan.RestrictTools {
			t.Fatalf("declaration %q: %+v %v", decl, plan, err)
		}
		if strings.Contains(decl, "read_resource") && len(plan.ToolHints) != 2 {
			t.Fatalf("tools: %+v", plan)
		}
	}
}

func TestResolveBuiltinPlanUsesOnlyVisibleBuiltinSkill(t *testing.T) {
	doc, err := ParseDocument([]byte("---\nname: application-diagnosis-builtin\ndescription: Inspect an application.\n---\nUse application context."))
	if err != nil {
		t.Fatal(err)
	}
	version := Version{ID: "version", SkillID: "builtin", Status: "published", Document: doc}
	for _, source := range []string{"built-in", "user"} {
		t.Run(source, func(t *testing.T) {
			catalog := planCatalog{Skill{ID: "builtin", ScopeID: "scope", Name: "application-diagnosis-builtin", Source: source, Status: "active", DefaultVersionID: "version"}}
			service := NewService(planStore{version: version}, catalog, nil)
			ctx := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{ScopeIDs: []string{"scope"}})
			plan, resolveErr := service.ResolveBuiltinPlan(ctx, "scope", "application-diagnosis-builtin")
			if source == "built-in" {
				if resolveErr != nil || plan.SourceSkillID != "builtin" || plan.Instruction != "Use application context." {
					t.Fatalf("plan=%+v err=%v", plan, resolveErr)
				}
				return
			}
			if resolveErr == nil {
				t.Fatal("user skill must not satisfy an automatic built-in route")
			}
		})
	}
}

func TestUpdateVersionReplacesTheExistingDraft(t *testing.T) {
	store := &draftStore{version: Version{ID: "draft", SkillID: "demo-skill", Status: "draft"}}
	catalog := planCatalog{item: Skill{ID: "demo-skill", ScopeID: "scope", Name: "示例技能", Source: "user", Status: "active"}}
	service := NewService(store, catalog, nil)
	updated, err := service.UpdateVersion(context.Background(), "actor", VersionPatch{SkillID: "demo-skill", VersionID: "draft", ReleaseNote: new("补充边界"), Files: []FileInput{{Path: "SKILL.md", Content: []byte(testSkillDocument)}}})
	if err != nil || !store.called || updated.ID != "draft" || store.input.ReleaseNote != "补充边界" || len(store.input.Files) != 1 {
		t.Fatalf("UpdateVersion() = %#v, %v; store=%#v", updated, err, store)
	}
}

func TestPublishRequiresIncreasingSemanticVersion(t *testing.T) {
	published := Version{
		ID:      "published",
		SkillID: "skill",
		Version: 1,
		Status:  "published",
		Document: ParsedDocument{FrontMatter: FrontMatter{Metadata: map[string]string{
			"version": "1.2.3",
		}}},
	}
	for name, candidate := range map[string]struct {
		version string
		valid   bool
	}{
		"higher patch":   {version: "1.2.4", valid: true},
		"same version":   {version: "1.2.3", valid: true},
		"lower minor":    {version: "1.1.9"},
		"invalid format": {version: "1.2"},
	} {
		t.Run(name, func(t *testing.T) {
			draft := Version{
				ID:      "draft",
				SkillID: "skill",
				Version: 2,
				Status:  "draft",
				Document: ParsedDocument{FrontMatter: FrontMatter{Metadata: map[string]string{
					"version": candidate.version,
				}}},
			}
			store := &publishStore{version: draft, versions: []Version{draft, published}}
			catalog := planCatalog{item: Skill{ID: "skill", ScopeID: "scope", Source: "user", Status: "active"}}
			service := NewService(store, catalog, nil)
			result, err := service.Publish(context.Background(), " actor ", "skill", "draft", "  发布说明  ")
			if candidate.valid != (err == nil) || store.published != candidate.valid {
				t.Fatalf("Publish() error=%v published=%t", err, store.published)
			}
			if candidate.valid && (store.actorID != "actor" || result.ReleaseNote != "发布说明") {
				t.Fatalf("publisher or release note not forwarded: %+v", result)
			}
		})
	}
}

func TestPublishRejectsOversizedReleaseNote(t *testing.T) {
	service := NewService(nil, nil, nil)
	if _, err := service.Publish(context.Background(), "actor", "skill", "draft", strings.Repeat("变", 2001)); err == nil {
		t.Fatal("accepted oversized release note")
	}
}

func (s *draftStore) GetVersion(_ context.Context, id string) (Version, error) {
	if s.version.ID != "" {
		return s.version, nil
	}
	return Version{ID: id, SkillID: "skill", Status: "draft", Document: ParsedDocument{FrontMatter: FrontMatter{Metadata: map[string]string{"version": "1.0.0"}}}}, nil
}

func TestUpdateVersionRejectsPublishedVersion(t *testing.T) {
	for name, current := range map[string]Version{
		"published": {ID: "version", SkillID: "skill", Status: "published", Document: ParsedDocument{FrontMatter: FrontMatter{Metadata: map[string]string{"version": "1.0.0"}}}},
	} {
		t.Run(name, func(t *testing.T) {
			store := &draftStore{version: current}
			service := NewService(store, planCatalog{item: Skill{ID: "skill", ScopeID: "scope", Name: "demo-skill", Source: "user", Status: "active"}}, nil)
			_, err := service.UpdateVersion(context.Background(), "actor", VersionPatch{SkillID: "skill", VersionID: "version", Files: []FileInput{{Path: "SKILL.md", Content: []byte(testSkillDocument)}}})
			if err == nil || store.called {
				t.Fatalf("UpdateVersion() accepted %s version", name)
			}
		})
	}
}

func TestUpdateSkillNormalizesStatus(t *testing.T) {
	store := &patchStore{}
	catalog := planCatalog{item: Skill{ID: "skill", ScopeID: "scope", Name: "demo-skill", Source: "user", Status: "active"}}
	service := NewService(store, catalog, nil)
	status := " active "
	updated, err := service.Update(context.Background(), "skill", SkillPatch{Status: &status})
	if err != nil || updated.Name != "demo-skill" || updated.Status != "active" {
		t.Fatalf("Update() = %#v, %v; patch=%#v", updated, err, store.patch)
	}
}

func TestValidateUserSkillNameRejectsBuiltInSuffix(t *testing.T) {
	if err := validateUserSkillName("kafka-builtin"); err == nil {
		t.Fatal("accepted reserved built-in suffix")
	}
	if err := validateUserSkillName("kafka-check"); err != nil {
		t.Fatalf("valid user name: %v", err)
	}
}
