//go:build integration

package expert

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/migrations"
)

func TestExpertCatalogAndVersionsUseCleanSchema(t *testing.T) {
	url := os.Getenv("OPSK_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("OPSK_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("expert_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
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
	if err := migrations.Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var scopeID string
	if err := pool.QueryRow(ctx, "SELECT id::text FROM scopes WHERE scope_type='platform' LIMIT 1").Scan(&scopeID); err != nil {
		t.Fatal(err)
	}
	versions := NewVersionStore(pool)
	catalog := NewExpertCatalog(pool)
	service := NewService(versions, catalog)
	input := ExpertInput{ScopeID: scopeID, ID: "i008-expert", Name: "诊断专家", Tags: []string{}, Config: map[string]any{"version": 1, "description": "核实证据后解释结果。", "enabled": true}}
	item, err := service.CreateExpert(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := service.ListVersions(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	version := listed[0]
	if _, err := service.PublishVersion(ctx, item.ID, version.ID); err != nil {
		t.Fatal(err)
	}
	group, err := service.CreateExpertGroup(ctx, ExpertGroupInput{ScopeID: scopeID, ID: "i008-group", Name: "诊断专家组", Tags: []string{}, Config: map[string]any{"version": 1, "description": "汇总成员专家的结论。", "enabled": true}})
	if err != nil {
		t.Fatal(err)
	}
	groupVersion, err := service.CreateExpertGroupVersion(ctx, "", group.ID, map[string]any{"version": 1, "description": "汇总成员专家的结论。", "enabled": true}, []ExpertGroupMember{{ExpertID: item.ID, ExpertVersionID: version.ID, Responsibility: "核验数据库证据"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.PublishExpertGroupVersion(ctx, group.ID, groupVersion.ID); err != nil {
		t.Fatal(err)
	}
	groups, err := service.ListExpertGroups(ctx, scopeID)
	if err != nil || len(groups) != 1 || groups[0].Source != "user" {
		t.Fatalf("list expert groups: %#v, %v", groups, err)
	}
	versionsForGroup, err := service.ListExpertGroupVersions(ctx, group.ID)
	if err != nil || len(versionsForGroup) != 1 || len(versionsForGroup[0].Members) != 1 || versionsForGroup[0].Members[0].ExpertVersionID != version.ID {
		t.Fatalf("list expert group versions: %#v, %v", versionsForGroup, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO capability_uses(kind,object_id,version_id,execution_id) VALUES('expert_group',$1::text,$2::text,'integration-execution')`, group.ID, groupVersion.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE expert_group_members SET responsibility='changed' WHERE group_version_id=$1::text`, groupVersion.ID); err == nil {
		t.Fatal("published expert group members were mutable")
	}
	resolved, err := NewResolver(catalog, versions).Resolve(ctx, scopeID, item.ID)
	if err != nil || resolved.ExpertID != item.ID || resolved.Description != input.Config["description"] {
		t.Fatalf("resolve published expert: %#v, %v", resolved, err)
	}
	items, err := service.ListExperts(ctx, scopeID)
	if err != nil || len(items) == 0 {
		t.Fatalf("list experts: %#v, %v", items, err)
	}
	var permissionCount int
	if err := pool.QueryRow(ctx, "SELECT count(DISTINCT permission) FROM role_permissions WHERE permission LIKE 'expert:%'").Scan(&permissionCount); err != nil || permissionCount != 3 {
		t.Fatalf("expert permissions: %d, %v", permissionCount, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(DISTINCT permission) FROM role_permissions WHERE permission LIKE 'expert_group:%'").Scan(&permissionCount); err != nil || permissionCount != 3 {
		t.Fatalf("expert group permissions: %d, %v", permissionCount, err)
	}
}
