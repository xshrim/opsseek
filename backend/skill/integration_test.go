//go:build integration

package skill

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/authorization"
	"opsseek/backend/migrations"
)

func catalogSkill(items []Skill, id string) (Skill, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return Skill{}, false
}

func TestInstallBuiltinsRefreshesUnusedVersion(t *testing.T) {
	pool, ctx := skillTestPool(t)
	store := NewStore(pool)
	const id = "unused-builtin"
	build := func(body, file string) Package {
		packages, err := ParsePackages("skill.zip", zipSkills(t,
			archiveEntry{id + "/SKILL.md", "---\nname: " + id + "\ndescription: " + body + "\nmetadata:\n  version: 1.0.0\n---\n" + body, 0},
			archiveEntry{id + "/references/" + file, body, 0}))
		if err != nil || len(packages) != 1 || packages[0].HasErrors() {
			t.Fatalf("parse: %v %v", packages, err)
		}
		return packages[0]
	}
	original, update := build("original", "old.md"), build("changed", "new.md")
	var versionID string
	for i, pkg := range []Package{original, update, update} {
		n, err := store.InstallBuiltins(ctx, []Package{pkg})
		if err != nil || (n == 1) != (i < 2) {
			t.Fatalf("install %d: %d %v", i, n, err)
		}
		versions, err := store.ListVersions(ctx, id)
		if err != nil || len(versions) != 1 {
			t.Fatalf("versions: %+v %v", versions, err)
		}
		if i == 0 {
			versionID = versions[0].ID
		}
		if versions[0].ID != versionID || versions[0].ContentSHA256 != pkg.SHA256 || versions[0].Document.FrontMatter.Metadata["version"] != "1.0.0" {
			t.Fatalf("unexpected version: %+v", versions[0])
		}
		for _, file := range pkg.Files {
			f, err := store.ReadFile(ctx, versionID, file.Path)
			if err != nil || !bytes.Equal(f.Content, file.Content) {
				t.Fatalf("changed file %s: %v", file.Path, err)
			}
		}
	}
	if _, err := store.ReadFile(ctx, versionID, "references/old.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale file: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE skill_versions SET document='{}' WHERE id=$1`, versionID); err == nil {
		t.Fatal("allowed direct built-in update")
	}
	item, err := NewCatalog(pool, update).GetSkill(ctx, id)
	if err != nil || item.Description != "changed" || item.DefaultVersionID != versionID {
		t.Fatalf("catalog: %+v %v", item, err)
	}
}

func skillTestPool(t *testing.T) (*pgxpool.Pool, context.Context) {
	t.Helper()
	url := os.Getenv("OPSK_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("OPSK_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("skill_test_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migrations.Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool, ctx
}

func TestSkillPublicationHistory(t *testing.T) {
	pool, ctx := skillTestPool(t)
	var scope, publisher string
	if err := pool.QueryRow(ctx, "SELECT id::text FROM scopes WHERE scope_type='platform'").Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO users (id,name,password_hash) VALUES (gen_random_uuid()::text,'发布者甲','unused') RETURNING id::text`).Scan(&publisher); err != nil {
		t.Fatal(err)
	}
	ctx = authorization.WithScopeFilter(ctx, authorization.ScopeFilter{ScopeIDs: []string{scope}})
	service := NewService(NewStore(pool), NewCatalog(pool), nil)
	versions, err := service.Import(ctx, "", ImportInput{ScopeID: scope, Filename: "SKILL.md", Content: []byte(testSkillDocument), Selections: []ImportSelection{{Root: "."}}})
	if err != nil {
		t.Fatal(err)
	}
	v := versions[0]
	if _, err = service.Publish(ctx, "not-a-user", v.SkillID, v.ID, "不应写入"); err == nil {
		t.Fatal("accepted an invalid publisher")
	}
	unchanged, err := service.GetVersion(ctx, v.ID)
	if err != nil || unchanged.Status != "draft" || unchanged.ReleaseNote != "" || unchanged.PublishedBy != nil {
		t.Fatalf("failed publication changed version: %+v %v", unchanged, err)
	}
	published, err := service.Publish(ctx, publisher, v.SkillID, v.ID, "首次发布")
	if err != nil || published.PublishedBy == nil || *published.PublishedBy != publisher || published.PublishedAt == nil {
		t.Fatalf("publisher: %+v %v", published, err)
	}
	if _, err = pool.Exec(ctx, `UPDATE users SET name='新名称' WHERE id=$1::text`, publisher); err != nil {
		t.Fatal(err)
	}
	history, err := service.ListVersions(ctx, v.SkillID)
	if err != nil || len(history) != 1 || history[0].PublishedBy == nil || *history[0].PublishedBy != publisher || history[0].ReleaseNote != "首次发布" {
		t.Fatalf("publication history: %+v %v", history, err)
	}
	if _, err = service.Resolve(ctx, scope, "", ""); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `DELETE FROM users WHERE id=$1::text`, publisher); err != nil {
		t.Fatal(err)
	}
	retained, err := service.GetVersion(ctx, v.ID)
	if err != nil || retained.PublishedBy != nil || retained.ReleaseNote != "首次发布" {
		t.Fatalf("publication history after user deletion: %+v %v", retained, err)
	}
	name, exported, err := service.Export(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	packages, err := ParsePackages(name, exported)
	if err != nil || len(packages) != 1 || packages[0].SHA256 != v.ContentSHA256 {
		t.Fatalf("publishing changed exported content: %+v %v", packages, err)
	}
}

func TestSkillPackageLifecycle(t *testing.T) {
	pool, ctx := skillTestPool(t)
	var scope string
	if err := pool.QueryRow(ctx, "SELECT id::text FROM scopes WHERE scope_type='platform'").Scan(&scope); err != nil {
		t.Fatal(err)
	}
	ctx = authorization.WithScopeFilter(ctx, authorization.ScopeFilter{ScopeIDs: []string{scope}})
	store := NewStore(pool)
	service := NewService(store, NewCatalog(pool), nil)
	input := ImportInput{ScopeID: scope, Filename: "skills.zip", Content: zipSkills(t,
		archiveEntry{"demo-skill/SKILL.md", testSkillDocument, 0},
		archiveEntry{"demo-skill/assets/binary", "\x00\xff\r\n", 0},
		archiveEntry{"demo-skill/scripts/check.sh", "exit 99", 0755}),
		Selections: []ImportSelection{{Root: "demo-skill", Tags: []string{"published"}}}}
	if _, err := service.Preview(ctx, input); err != nil {
		t.Fatal(err)
	}
	items, err := service.ListSkills(ctx, scope)
	if err != nil || len(items) != 0 {
		t.Fatalf("preview changed catalog: %+v %v", items, err)
	}
	versions, err := service.Import(ctx, "", input)
	if err != nil {
		t.Fatal(err)
	}
	v := versions[0]
	if v.Version != 1 || v.Status != "draft" || len(v.Files) != 3 {
		t.Fatalf("import: %+v", v)
	}
	for _, file := range v.Files {
		stored, err := service.ReadFile(ctx, v.ID, file.Path)
		if err != nil || len(stored.Content) != int(file.Size) {
			t.Fatalf("read %s: %+v %v", file.Path, stored, err)
		}
	}
	file, err := service.ReadFile(ctx, v.ID, "assets/binary")
	if err != nil || !bytes.Equal(file.Content, []byte{0, 255, 13, 10}) {
		t.Fatalf("binary changed: %x %v", file.Content, err)
	}
	name, exported, err := service.Export(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	packages, err := ParsePackages(name, exported)
	if err != nil || len(packages) != 1 || packages[0].SHA256 != v.ContentSHA256 {
		t.Fatalf("export changed package: %+v %v", packages, err)
	}
	if _, err = service.Import(ctx, "", input); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate: %v", err)
	}
	for _, selection := range []ImportSelection{{Root: "forged-root"}, {Root: "demo-skill", SkillID: "not-a-skill"}} {
		forged := input
		forged.Selections = []ImportSelection{selection}
		if _, err = service.Import(ctx, "", forged); err == nil {
			t.Fatalf("accepted forged selection: %+v", selection)
		}
	}
	invalidPackage := input
	invalidPackage.Content = []byte("not the previously previewed package")
	invalidPackage.Filename = "SKILL.md"
	invalidPackage.Selections = []ImportSelection{{Root: "."}}
	if _, err = service.Import(ctx, "", invalidPackage); err == nil {
		t.Fatal("import trusted an earlier preview instead of reparsing uploaded bytes")
	}
	if _, err = service.Publish(ctx, "", v.SkillID, v.ID, "首次发布"); err != nil {
		t.Fatal(err)
	}
	items, err = service.ListSkills(ctx, scope)
	if err != nil || len(items) != 1 || len(items[0].Tags) != 1 || items[0].Tags[0] != "published" {
		t.Fatalf("published catalog tags: %+v %v", items, err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO capability_uses(kind,object_id,version_id,execution_id) VALUES('skill',$1,$2,'test')`, v.SkillID, v.ID); err != nil {
		t.Fatal(err)
	}
	resolved, err := service.Resolve(ctx, scope, v.SkillID, "")
	if err != nil || resolved.ID != v.ID {
		t.Fatalf("resolve explicit skill: %+v %v", resolved, err)
	}
	for _, statement := range []string{
		"UPDATE skill_versions SET document='{}' WHERE id=$1::text",
		"UPDATE skill_files SET content='' WHERE version_id=$1::text",
		"DELETE FROM skill_files WHERE version_id=$1::text",
		"INSERT INTO skill_files SELECT version_id,'extra',size,sha256,content FROM skill_files WHERE version_id=$1::text LIMIT 1",
	} {
		if _, err = pool.Exec(ctx, statement, v.ID); err == nil {
			t.Fatalf("immutable version accepted: %s", statement)
		}
	}
	copy, err := service.Copy(ctx, "", v.ID, scope, "demo-copy")
	if err != nil || copy.SkillID == v.SkillID || copy.ContentSHA256 == v.ContentSHA256 {
		t.Fatalf("copy: %+v %v", copy, err)
	}
	items, err = service.ListSkills(ctx, scope)
	if err != nil || len(items) != 2 {
		t.Fatalf("copy catalog: %+v %v", items, err)
	}
	copied, found := catalogSkill(items, copy.SkillID)
	if !found || len(copied.Tags) != 1 || copied.Tags[0] != "published" {
		t.Fatalf("copied draft tags: %+v", copied)
	}
	input.Selections[0].SkillID = v.SkillID
	input.Selections[0].Tags = []string{"draft"}
	if _, err = service.Import(ctx, "", input); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("same version import: %v", err)
	}
	input.Selections[0].Version = new("1.1.0")
	updated, err := service.Import(ctx, "", input)
	if err != nil || updated[0].Version != 2 {
		t.Fatalf("update: %+v %v", updated, err)
	}
	resolved, err = service.Resolve(ctx, scope, v.SkillID, "")
	if err != nil || resolved.ID != v.ID {
		t.Fatalf("draft replaced published default: %+v %v", resolved, err)
	}
	items, err = service.ListSkills(ctx, scope)
	original, found := catalogSkill(items, v.SkillID)
	if err != nil || len(items) != 2 || !found || len(original.Tags) != 1 || original.Tags[0] != "published" {
		t.Fatalf("draft changed published catalog tags: %+v %v", items, err)
	}
	if _, err = service.UpdateVersion(ctx, "", VersionPatch{SkillID: v.SkillID, VersionID: updated[0].ID, Files: []FileInput{{Path: "SKILL.md", Content: []byte(testSkillDocument)}}}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("same version edit: %v", err)
	}
	editedDocument := []byte(strings.NewReplacer("Inspect application evidence.", "Inspect updated evidence.", "1.0.0", "1.1.0", "metadata:\n", "license: MIT\nmetadata:\n  tags: draft\n").Replace(testSkillDocument))
	edited, err := service.UpdateVersion(ctx, "", VersionPatch{SkillID: v.SkillID, VersionID: updated[0].ID, SourceVersionID: v.ID, ReleaseNote: new("补充调查边界"), Files: []FileInput{{Path: "SKILL.md", Content: editedDocument}}})
	if err != nil || edited.ID != updated[0].ID || edited.ReleaseNote != "补充调查边界" {
		t.Fatalf("edit draft: %+v %v", edited, err)
	}
	editedFile, err := service.ReadFile(ctx, edited.ID, "SKILL.md")
	if err != nil || !bytes.Equal(editedFile.Content, editedDocument) {
		t.Fatalf("edited file: %+v %v", editedFile, err)
	}
	if _, err = service.Publish(ctx, "", edited.SkillID, edited.ID, "发布修改后的调查边界"); err != nil {
		t.Fatalf("publish edited draft: %v", err)
	}
	items, err = service.ListSkills(ctx, scope)
	original, found = catalogSkill(items, v.SkillID)
	if err != nil || len(items) != 2 || !found || len(original.Tags) != 1 || original.Tags[0] != "draft" {
		t.Fatalf("published draft did not update catalog tags: %+v %v", items, err)
	}
	derived, err := service.CreateVersion(ctx, "", CreateVersionInput{
		SkillID:         v.SkillID,
		SourceVersionID: edited.ID,
		ReleaseNote:     "补充调查边界",
		Files:           []FileInput{{Path: "SKILL.md", Content: []byte(strings.Replace(testSkillDocument, "1.0.0", "1.2.0", 1))}},
	})
	if err != nil || derived.SourceVersionID != edited.ID || derived.ReleaseNote != "补充调查边界" {
		t.Fatalf("derived version: %+v %v", derived, err)
	}
	if _, err = service.CreateVersion(ctx, "", CreateVersionInput{SkillID: v.SkillID, SourceVersionID: v.ID, Files: []FileInput{{Path: "SKILL.md", Content: []byte(testSkillDocument)}}}); err == nil {
		t.Fatal("accepted a new version based on an old published version")
	}
	if _, err = service.CreateVersion(ctx, "", CreateVersionInput{SkillID: copy.SkillID, SourceVersionID: v.ID, Files: []FileInput{{Path: "SKILL.md", Content: []byte(testSkillDocument)}}}); err == nil {
		t.Fatal("accepted a source version from another skill")
	}

	// The first candidate must roll back when a later name conflicts.
	multi := ImportInput{ScopeID: scope, Filename: "multi.zip", Content: zipSkills(t,
		archiveEntry{"one/rolled-back/SKILL.md", strings.ReplaceAll(testSkillDocument, "demo-skill", "rolled-back"), 0},
		archiveEntry{"two/demo-skill/SKILL.md", testSkillDocument, 0}),
		Selections: []ImportSelection{{Root: "one/rolled-back"}, {Root: "two/demo-skill"}}}
	if _, err = service.Import(ctx, "", multi); !errors.Is(err, ErrConflict) {
		t.Fatalf("atomic conflict: %v", err)
	}
	var count int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM skills WHERE name='rolled-back'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial import survived: %d %v", count, err)
	}
	denied := authorization.WithScopeFilter(ctx, authorization.ScopeFilter{})
	if _, err = service.ReadFile(denied, v.ID, "SKILL.md"); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("unauthorized read: %v", err)
	}
	if _, err = service.ReadFile(ctx, v.ID, "../SKILL.md"); err == nil {
		t.Fatal("accepted traversal")
	}
	if _, err = service.ReadFile(ctx, v.ID, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing file: %v", err)
	}

	if _, err = pool.Exec(ctx, "UPDATE skills SET source='built-in' WHERE id=$1::text", v.SkillID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO builtin_skill_catalog(build_id,skill_id,version_id,name,description,tags) SELECT $1,id,$2,name,description,tags FROM skills WHERE id=$3`, builtinBuildID(nil), v.ID, v.SkillID); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func() error{
		"import":  func() error { _, e := service.Import(ctx, "", input); return e },
		"edit":    func() error { _, e := service.CreateVersion(ctx, "", CreateVersionInput{SkillID: v.SkillID}); return e },
		"publish": func() error { _, e := service.Publish(ctx, "", v.SkillID, v.ID, ""); return e },
		"disable": func() error { _, e := service.Disable(ctx, v.SkillID, v.ID); return e },
		"delete":  func() error { return service.Delete(ctx, v.SkillID) },
	} {
		if err = change(); !errors.Is(err, authorization.ErrForbidden) {
			t.Fatalf("built-in %s: %v", name, err)
		}
	}
	if err = service.Delete(ctx, copy.SkillID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.GetVersion(ctx, copy.ID); err != nil {
		t.Fatalf("deletion lost historical package: %v", err)
	}
}

func TestInstallBuiltinsIsIdempotentAndProtectsUserSkills(t *testing.T) {
	url := os.Getenv("OPSK_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("OPSK_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("skill_builtin_test_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE") }()
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = migrations.Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	store := NewStore(pool)
	pkg := builtinTestPackage(t, "builtin-example-builtin", "first")
	if installed, err := store.InstallBuiltins(ctx, []Package{pkg}); err != nil || installed != 1 {
		t.Fatalf("first install: %d %v", installed, err)
	}
	displayNamePackage := builtinTestPackage(t, "display-name-check-builtin", "display name without suffix")
	displayNamePackage.Document.FrontMatter.Metadata["display"] = "Kafka诊断"
	if installed, err := store.InstallBuiltins(ctx, []Package{displayNamePackage}); err != nil || installed != 1 {
		t.Fatalf("built-in display name without suffix: %d %v", installed, err)
	}
	diagnosis := builtinTestPackage(t, "builtin-layered-diagnosis-builtin", "diagnosis")
	inspection := builtinTestPackage(t, "builtin-layered-inspection-builtin", "inspection")
	if installed, err := store.InstallBuiltins(ctx, []Package{diagnosis, inspection}); err != nil || installed != 2 {
		t.Fatalf("layered install: %d %v", installed, err)
	}
	if installed, err := store.InstallBuiltins(ctx, []Package{pkg}); err != nil || installed != 0 {
		t.Fatalf("same install: %d %v", installed, err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO capability_uses(kind,object_id,version_id,execution_id) SELECT 'skill',skill_id,id,'test' FROM skill_versions WHERE skill_id=$1`, pkg.Document.FrontMatter.Name); err != nil {
		t.Fatal(err)
	}
	updated, err := applyImportSelection(builtinTestPackage(t, "builtin-example-builtin", "changed"), ImportSelection{Name: new("changed title"), Tags: []string{"newtag"}, Description: new("new description")})
	if err != nil {
		t.Fatal(err)
	}
	adjusted, err := rewritePackage(updated, ImportSelection{Version: new("1.0.1")}, false)
	if err != nil {
		t.Fatal(err)
	}
	if installed, err := store.InstallBuiltins(ctx, []Package{updated}); err != nil || installed != 1 {
		t.Fatalf("changed install: %d %v", installed, err)
	}
	if installed, err := store.InstallBuiltins(ctx, []Package{pkg}); err != nil || installed != 0 {
		t.Fatalf("existing built-in source should reuse its version: %d %v", installed, err)
	}
	if installed, err := store.InstallBuiltins(ctx, []Package{updated}); err != nil || installed != 0 {
		t.Fatalf("reinstall adjusted version: %d %v", installed, err)
	}
	var source, currentHash string
	var versions, published int
	if err = pool.QueryRow(ctx, `SELECT source,(SELECT content_sha256 FROM skill_versions v WHERE v.skill_id=s.id AND v.status='published' ORDER BY v.version DESC LIMIT 1),(SELECT count(*) FROM skill_versions v WHERE v.skill_id=s.id),(SELECT count(*) FROM skill_versions v WHERE v.skill_id=s.id AND v.status='published') FROM skills s WHERE id='builtin-example-builtin'`).Scan(&source, &currentHash, &versions, &published); err != nil {
		t.Fatal(err)
	}
	if source != "built-in" || currentHash != adjusted.SHA256 || versions != 2 || published != 2 {
		t.Fatalf("unexpected built-in persistence: source=%q hash=%q versions=%d published=%d", source, currentHash, versions, published)
	}
	var scopeID string
	if err = pool.QueryRow(ctx, `SELECT id::text FROM scopes WHERE scope_type='platform'`).Scan(&scopeID); err != nil {
		t.Fatal(err)
	}
	ctx = authorization.WithScopeFilter(ctx, authorization.ScopeFilter{ScopeIDs: []string{scopeID}})
	for _, build := range []Package{updated, pkg} {
		catalog := NewCatalog(pool, build)
		item, err := catalog.GetSkill(ctx, build.Document.FrontMatter.Name)
		if err != nil {
			t.Fatal(err)
		}
		resolved, err := store.GetVersion(ctx, item.DefaultVersionID)
		expected := build
		if build.SHA256 == updated.SHA256 {
			expected = adjusted
		}
		if err != nil || resolved.ContentSHA256 != expected.SHA256 || resolved.Document.FrontMatter.Metadata["version"] != expected.Document.FrontMatter.Metadata["version"] {
			t.Fatalf("build default %s = %s: %v", build.SHA256, resolved.ContentSHA256, err)
		}
		svc := NewService(store, catalog, nil)
		isNew := build.SHA256 == updated.SHA256
		if (item.Name == "changed title") != isNew || (item.Description == "new description") != isNew || (len(item.Tags) == 1 && item.Tags[0] == "newtag") != isNew {
			t.Fatalf("wrong build metadata: %+v", item)
		}
		for _, search := range []string{"changed", "newtag"} {
			result, err := svc.ListSkillsPage(ctx, scopeID, search, nil, 1, 10)
			if err != nil || (len(result.Items) == 1) != isNew {
				t.Fatalf("build search %q: %+v %v", search, result, err)
			}
		}
		page, err := svc.ListSkillsPage(ctx, scopeID, item.ID, nil, 1, 10)
		if err != nil || len(page.Items) != 1 || page.Items[0].DefaultVersionID != item.DefaultVersionID {
			t.Fatalf("paged catalog for %s: %+v %v", build.SHA256, page, err)
		}
		plan, err := svc.ResolveBuiltinPlan(ctx, scopeID, item.ID)
		if err != nil || plan.SourceVersionID != item.DefaultVersionID {
			t.Fatalf("execution plan for %s: %+v %v", build.SHA256, plan, err)
		}
	}
	service := NewService(store, NewCatalog(pool, pkg), nil)
	var builtInID, builtInVersionID string
	if err = pool.QueryRow(ctx, `SELECT s.id::text,v.id::text FROM skills s JOIN skill_versions v ON v.skill_id=s.id WHERE s.id='builtin-example-builtin' ORDER BY v.version DESC LIMIT 1`).Scan(&builtInID, &builtInVersionID); err != nil {
		t.Fatal(err)
	}
	if err = service.Delete(ctx, builtInID); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("built-in delete: %v", err)
	}
	copy, err := service.Copy(ctx, "", builtInVersionID, scopeID, "builtin-copy")
	if err != nil {
		t.Fatal(err)
	}
	var copySource string
	if err = pool.QueryRow(ctx, `SELECT source FROM skills WHERE id=$1::text`, copy.SkillID).Scan(&copySource); err != nil || copySource != "user" {
		t.Fatalf("built-in copy: source=%q err=%v", copySource, err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO skills(id,scope_id,name,description,source,maintainer) VALUES('builtin-collision-builtin',$1::text,'user skill','test','user','')`, scopeID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.InstallBuiltins(ctx, []Package{builtinTestPackage(t, "builtin-collision-builtin", "body")}); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("user skill name was overwritten: %v", err)
	}
}

func builtinTestPackage(t *testing.T, name, body string) Package {
	t.Helper()
	packages, err := ParsePackages("skill.zip", zipSkills(t, archiveEntry{name + "/SKILL.md", "---\nname: " + name + "\ndescription: built-in test\nmetadata:\n  version: 1.0.0\n---\n" + body, 0}))
	if err != nil || len(packages) != 1 || packages[0].HasErrors() {
		t.Fatalf("build package: %#v %v", packages, err)
	}
	return packages[0]
}

func TestDiagnosticSkillScopeAndExecutionPermission(t *testing.T) {
	pool, ctx := skillTestPool(t)
	var platform string
	if err := pool.QueryRow(ctx, `SELECT id FROM scopes WHERE scope_type='platform'`).Scan(&platform); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO scopes(id,scope_type,parent_scope_id) VALUES('team-a','team',$1),('team-b','team',$1),('project-a','project','team-a')`, platform); err != nil {
		t.Fatal(err)
	}
	svc := NewService(NewStore(pool), NewCatalog(pool), nil)
	author := authorization.WithScopeFilter(ctx, authorization.ScopeFilter{ScopeIDs: []string{"team-a"}})
	versions, err := svc.Import(author, "", ImportInput{ScopeID: "team-a", Filename: "SKILL.md", Content: []byte(testSkillDocument), Selections: []ImportSelection{{Root: "."}}})
	if err != nil {
		t.Fatal(err)
	}
	v := versions[0]
	if _, err = svc.Publish(author, "", v.SkillID, v.ID, "scope test"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		scope              string
		permitted, visible bool
	}{
		{"team-a", true, true}, {"project-a", true, true}, {"team-b", true, false}, {platform, true, false}, {"project-a", false, false},
	} {
		filter := authorization.ScopeFilter{ScopeIDs: []string{tc.scope}}
		exec := authorization.WithScopeFilter(ctx, filter)
		filter.Permission = authorization.SkillExecute
		if !tc.permitted {
			filter.ScopeIDs = nil
		}
		exec = authorization.WithCapabilityFilter(exec, filter)
		for _, version := range []string{"", v.ID} {
			plan, err := svc.ResolvePlan(exec, tc.scope, v.SkillID, version)
			if tc.visible && (err != nil || plan.SourceVersionID != v.ID) || !tc.visible && !errors.Is(err, authorization.ErrForbidden) {
				t.Errorf("%+v version %q: %+v %v", tc, version, plan, err)
			}
		}
	}
}
