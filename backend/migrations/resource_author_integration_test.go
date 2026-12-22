//go:build integration

package migrations

import (
	"context"
	"testing"

	"opsseek/backend/authorization"
	"opsseek/backend/organization"
	"opsseek/backend/resource"
)

func TestResourceLastUpdater(t *testing.T) {
	pool := integrationPool(t)
	ctx := context.Background()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var scope, firstUser, secondUser string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM scopes WHERE scope_type='platform'`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]*string{"创建人": &firstUser, "更新人": &secondUser} {
		if err := pool.QueryRow(ctx, `INSERT INTO users(id,name,password_hash) VALUES(gen_random_uuid()::text,$1,'unused') RETURNING id::text`, name).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	actorContext := func(id string) context.Context {
		return authorization.WithResourceFilter(ctx, authorization.ResourceFilter{SubjectID: id, ScopeIDs: []string{scope}})
	}
	store := resource.NewStore(pool)
	input := resource.CreateInput{ScopeID: scope, Kind: "PostgreSQL", Form: "Direct", SchemaVersion: 1, Status: "active", Name: "author-test", Labels: map[string]string{}, Config: map[string]any{}}
	created, err := store.Create(actorContext(firstUser), input)
	if err != nil || created.UpdatedBy == nil || *created.UpdatedBy != firstUser || created.UpdatedByName != "创建人" {
		t.Fatalf("create updater: %+v %v", created, err)
	}
	name := "updated-name"
	updated, err := store.Update(actorContext(secondUser), created.ID, resource.UpdateInput{Name: &name})
	if err != nil || updated.UpdatedBy == nil || *updated.UpdatedBy != secondUser || updated.UpdatedByName != "更新人" || !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("last updater: %+v %v", updated, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET name='改名后' WHERE id=$1::text`, secondUser); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id=$1::text`, secondUser); err != nil {
		t.Fatal(err)
	}
	read, err := store.Get(ctx, created.ID)
	if err != nil || read.UpdatedBy != nil || read.UpdatedByName != "更新人" || !read.UpdatedAt.Equal(updated.UpdatedAt) {
		t.Fatalf("read changed updater: %+v %v", read, err)
	}
	page, err := store.List(ctx, resource.Pagination{Page: 1, PageSize: 20}, "PostgreSQL", nil)
	if err != nil || len(page.Items) != 1 || page.Items[0].UpdatedByName != "更新人" {
		t.Fatalf("list updater: %+v %v", page, err)
	}
	nodes, err := store.Topology(ctx, created.ID, 1, 10)
	if err != nil || len(nodes) != 1 || nodes[0].Resource.UpdatedByName != "更新人" {
		t.Fatalf("topology updater: %+v %v", nodes, err)
	}
	if _, err := store.SetDefault(ctx, scope, "author-test", created.ID); err != nil {
		t.Fatal(err)
	}
	resolved, err := store.ResolveDefault(ctx, scope, "author-test")
	if err != nil || resolved.UpdatedByName != "更新人" {
		t.Fatalf("default updater: %+v %v", resolved, err)
	}
	if _, err := store.Update(actorContext("invalid-id"), created.ID, resource.UpdateInput{Name: &name}); err == nil {
		t.Fatal("accepted invalid actor")
	}
	read, err = store.Get(ctx, created.ID)
	if err != nil || !read.UpdatedAt.Equal(updated.UpdatedAt) || read.UpdatedByName != "更新人" {
		t.Fatalf("failed update changed attribution: %+v %v", read, err)
	}
	system, err := store.Update(ctx, created.ID, resource.UpdateInput{Name: &name})
	if err != nil || system.UpdatedBy != nil || system.UpdatedByName != "系统" {
		t.Fatalf("system updater: %+v %v", system, err)
	}
	input.ExternalUID, input.SourceResourceID = "discovered-resource", created.ID
	imported, err := store.UpsertImported(actorContext(firstUser), input)
	if err != nil || imported.UpdatedBy == nil || *imported.UpdatedBy != firstUser || imported.UpdatedByName != "创建人" {
		t.Fatalf("import creator: %+v %v", imported, err)
	}
	refreshed, err := store.UpsertImported(ctx, input)
	if err != nil || refreshed.ID != imported.ID || refreshed.UpdatedBy != nil || refreshed.UpdatedByName != "系统" {
		t.Fatalf("import updater: %+v %v", refreshed, err)
	}
	organizations := organization.NewStore(pool)
	team, err := organizations.CreateTeam(ctx, organization.CreateTeamInput{Name: "迁移团队", Icon: "team", Labels: map[string]string{}, OwnerIDs: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	project, err := organizations.CreateProject(ctx, organization.CreateProjectInput{TeamID: team.ID, Name: "迁移项目", ID: "move", Icon: "project", Labels: map[string]string{}, ImportanceLevel: "ITP3", TechnicalOwnerIDs: []string{}, OperationsOwnerIDs: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	input.ScopeID, input.ExternalUID, input.SourceResourceID = project.Scope.ID, "", ""
	scoped, err := store.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	moveContext := authorization.WithScopeFilter(ctx, authorization.ScopeFilter{SubjectID: firstUser, ScopeIDs: []string{project.Scope.ID, team.Scope.ID}})
	if _, err := organizations.DeleteProject(moveContext, project.ID, organization.DeleteInput{ConfirmationName: project.Name, Cascade: true}); err != nil {
		t.Fatal(err)
	}
	moved, err := store.Get(ctx, scoped.ID)
	if err != nil || moved.ScopeID != team.Scope.ID || moved.UpdatedByName != "创建人" || moved.UpdatedBy == nil || *moved.UpdatedBy != firstUser {
		t.Fatalf("scope move updater: %+v %v", moved, err)
	}
	if err := store.Delete(actorContext(firstUser), created.ID); err != nil {
		t.Fatal(err)
	}
	var deletedBy string
	if err := pool.QueryRow(ctx, `SELECT updated_by_name FROM resources WHERE id=$1::text AND deleted_at IS NOT NULL`, created.ID).Scan(&deletedBy); err != nil || deletedBy != "创建人" {
		t.Fatalf("delete updater: %s %v", deletedBy, err)
	}
}
