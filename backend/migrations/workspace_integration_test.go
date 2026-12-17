//go:build integration

package migrations

import (
	"context"
	"opsseek/backend/authorization"
	"opsseek/backend/organization"
	"opsseek/backend/resource"
	"testing"
)

func TestWorkspaceResourcesAndLatestChecks(t *testing.T) {
	pool := integrationPool(t)
	ctx := context.Background()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	platform, err := organization.NewStore(pool).GetPlatform(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO resources(id,name,scope_id,kind,subtype) SELECT 'host-'||i,'h'||i,$1,'Host','Direct' FROM generate_series(1,125)i`,
		`INSERT INTO resources(id,name,scope_id,kind,subtype) VALUES('server','server',$1,'MCP','StreamHTTP')`,
		`INSERT INTO resources(id,name,scope_id,kind,subtype,agent_ref) VALUES('agent','agent',$1,'Host','Agent','server')`,
		`INSERT INTO mcp_server_snapshots(server_resource_id,scope_id,status,content_hash) VALUES('server',$1,'succeeded',repeat('0',64))`,
	} {
		if _, err := pool.Exec(ctx, q, platform.Scope.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO resource_connection_checks(resource_id,status,checked_at) VALUES('host-125','failed',now()-interval '1 minute'),('host-125','succeeded',now())`); err != nil {
		t.Fatal(err)
	}
	store := resource.NewStore(pool)
	p := resource.Pagination{WorkspaceScopeID: platform.Scope.ID, IncludeChecks: true}
	before := pool.Stat().AcquireCount()
	page, err := store.List(ctx, p, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 127 || pool.Stat().AcquireCount()-before != 2 {
		t.Fatalf("items %d acquisitions %d", len(page.Items), pool.Stat().AcquireCount()-before)
	}
	checks := 0
	for _, r := range page.Items {
		if c := r.ConnectionCheck; c != nil {
			checks++
			if c.Status != "succeeded" || c.ResourceID != r.ID {
				t.Fatalf("wrong status %+v", c)
			}
		}
	}
	if checks != 3 {
		t.Fatalf("checks %d", checks)
	}
	limited := authorization.WithResourceFilter(ctx, authorization.ResourceFilter{ResourceIDs: []string{"agent"}})
	restricted, err := store.List(limited, p, "", nil)
	if err != nil || len(restricted.Items) != 1 || restricted.Items[0].ConnectionCheck != nil {
		t.Fatalf("hidden server check exposed: %+v %v", restricted, err)
	}
	full, err := store.List(ctx, resource.Pagination{}, "Host", nil)
	if err != nil || len(full.Items) != 126 || full.Total != 126 {
		t.Fatalf("full selection: %d %v", len(full.Items), err)
	}
}
