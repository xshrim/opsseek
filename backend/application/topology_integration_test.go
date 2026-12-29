//go:build integration

package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/internal/testdb"
	"opsseek/backend/organization"
	"opsseek/backend/resource"
)

func TestTopologyResourcePlacement(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	org := organization.NewStore(pool)
	team, err := org.CreateTeam(ctx, organization.CreateTeamInput{Name: "Topology", Icon: "team", Labels: map[string]string{}, OwnerIDs: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	project := func(id string) organization.Project {
		t.Helper()
		p, err := org.CreateProject(ctx, organization.CreateProjectInput{TeamID: team.ID, Name: id, ID: id, Icon: "project", Labels: map[string]string{}, ImportanceLevel: "ITP4", TechnicalOwnerIDs: []string{}, OperationsOwnerIDs: []string{}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	db := func(scope, name string) string {
		t.Helper()
		r, err := resource.NewStore(pool).Create(ctx, resource.CreateInput{ScopeID: scope, Kind: "PostgreSQL", Form: "Direct", SchemaVersion: 1, Status: "active", Name: name, Labels: map[string]string{}, Config: map[string]any{}})
		if err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	p := project("orders")
	shared := db(team.Scope.ID, "team-db")
	local := db(p.Scope.ID, "local-db")
	other := db(project("billing").Scope.ID, "billing-db")
	store := application.NewStore(pool)
	manage := authorization.WithScopeFilter(ctx, authorization.ScopeFilter{Permission: authorization.ProjectManage, ScopeIDs: []string{p.Scope.ID}})
	read := authorization.WithResourceReadFilter(manage, authorization.ResourceFilter{ResourceIDs: []string{shared}})
	read = authorization.WithResourceUseFilter(read, authorization.ResourceFilter{})
	add := func(c context.Context, id string, x int) error {
		return store.AddTopologyResource(c, p.ID, application.TopologyResourceInput{ResourceID: id, Position: &application.TopologyPositionInput{X: x, Y: 200}})
	}
	if err := add(authorization.WithScopeFilter(read, authorization.ScopeFilter{}), shared, 10); !errors.Is(err, application.ErrTopologyProject) {
		t.Fatalf("project access: %v", err)
	}
	if err := add(read, local, 10); !errors.Is(err, application.ErrResourceRead) {
		t.Fatalf("resource access: %v", err)
	}
	if err := add(ctx, other, 10); !errors.Is(err, application.ErrResourceScope) {
		t.Fatalf("sibling project: %v", err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE project_topology_positions ADD CHECK(position_x <> 123)"); err != nil {
		t.Fatal(err)
	}
	if err := add(read, shared, 123); err == nil {
		t.Fatal("expected position constraint failure")
	}
	checkMembers := func(want int) {
		t.Helper()
		var count int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM project_topology_resources WHERE project_id=$1", p.ID).Scan(&count); err != nil || count != want {
			t.Fatalf("member count = %d, want %d, err=%v", count, want, err)
		}
	}
	checkMembers(0)
	if err := add(ctx, local, 50); err != nil {
		t.Fatal(err)
	}
	checkMembers(0)
	for _, x := range []int{150, 250} {
		if err := add(read, shared, x); err != nil {
			t.Fatal(err)
		}
	}
	checkMembers(1)
	topology, err := store.Topology(read, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range topology.Nodes {
		if n.Kind != "resource" {
			continue
		}
		if n.ID != shared || n.Position == nil || n.Position.X != 250 || n.Position.Y != 200 {
			t.Fatalf("unexpected resource: %+v", n)
		}
		found = true
	}
	if !found {
		t.Fatal("missing team database")
	}
	if _, err := pool.Exec(ctx, "INSERT INTO project_topology_resources(project_id,resource_id) VALUES($1,$2)", p.ID, other); err != nil {
		t.Fatal(err)
	}
	workspace, err := store.Workspace(ctx, p.ID)
	if err != nil || len(workspace.Resources) != 2 {
		t.Fatalf("workspace resources: %+v, %v", workspace.Resources, err)
	}
	app := application.CreateInput{ProjectID: p.ID, Name: "Orders", ID: "orders-api", RuntimeKind: application.RuntimeHost, TechnicalOwnerIDs: []string{}, OperationsOwnerIDs: []string{}, Dependencies: []application.CreateDependencyInput{{TargetResourceID: shared, DependencyKind: "database"}}}
	if _, err := store.Create(read, app); !errors.Is(err, application.ErrResourceUse) {
		t.Fatalf("read-only binding: %v", err)
	}
	use := authorization.WithResourceUseFilter(read, authorization.ResourceFilter{ResourceIDs: []string{shared}})
	if _, err := store.Create(use, app); err != nil {
		t.Fatal(err)
	}
	empty := []application.CreateDependencyInput{}
	if _, err := store.Update(read, p.ID, app.ID, application.UpdateInput{Dependencies: &empty}); !errors.Is(err, application.ErrResourceUse) {
		t.Fatalf("replacing protected bindings: %v", err)
	}
	t.Run("dependency direction", func(t *testing.T) {
		otherApp := app
		otherApp.ID, otherApp.Name, otherApp.Dependencies = "billing-api", "Billing", nil
		if _, err := store.Create(use, otherApp); err != nil {
			t.Fatal(err)
		}
		for _, direction := range []string{"forward", "reverse", "both"} {
			deps := []application.CreateDependencyInput{{TargetResourceID: shared, DependencyKind: "database", Direction: direction}}
			rels := []application.CreateRelationInput{{TargetApplicationID: otherApp.ID, RelationKind: "depends_on", Direction: direction}}
			saved, err := store.Update(use, p.ID, app.ID, application.UpdateInput{Dependencies: &deps, Relations: &rels})
			if err != nil || len(saved.Dependencies) != 1 || saved.Dependencies[0].Direction != direction || len(saved.Relations) != 1 || saved.Relations[0].Direction != direction {
				t.Fatalf("save %s: %+v, %v", direction, saved, err)
			}
			graph, err := store.Topology(use, p.ID)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]bool{"binding:" + saved.Dependencies[0].ID: true, "relation:" + saved.Relations[0].ID: true}
			for _, edge := range graph.Edges {
				if edge.Metadata["direction"] == direction {
					delete(want, edge.ID)
				}
			}
			if len(want) > 0 {
				t.Fatalf("missing %s edges %v in %+v", direction, want, graph.Edges)
			}
			contexts, err := store.DiagnosticContexts(use, []string{app.ID, otherApp.ID})
			if err != nil || len(contexts) != 2 {
				t.Fatalf("contexts: %+v, %v", contexts, err)
			}
			for _, item := range contexts {
				source := item.Application.ID == app.ID
				outgoing := direction == "both" || (direction == "forward") == source
				incoming := direction == "both" || (direction == "reverse") == source
				if (len(item.Dependencies) == 1) != outgoing || (len(item.Dependents) == 1) != incoming {
					t.Fatalf("diagnostic references %s: %+v", direction, item)
				}
			}
		}
	})
	t.Run("manual edges keep metadata", func(t *testing.T) {
		service := application.NewService(store)
		node, err := store.CreateTopologyAnnotation(ctx, p.ID, application.TopologyAnnotationInput{ApplicationName: "Partner"})
		if err != nil {
			t.Fatal(err)
		}
		edge, err := service.CreateTopologyEdge(ctx, p.ID, application.TopologyEdgeInput{SourceID: app.ID, TargetID: node.ID, Relation: "external_dependency", Metadata: map[string]any{"key": "value"}})
		if err != nil {
			t.Fatal(err)
		}
		if err = service.UpdateTopologyEdge(ctx, p.ID, strings.TrimPrefix(edge.ID, "topology:"), "both"); err != nil {
			t.Fatal(err)
		}
		resources := resource.NewStore(pool)
		link, err := resources.CreateRelation(ctx, resource.CreateRelationInput{SourceResourceID: local, TargetResourceID: shared, RelationType: "depends_on", Attributes: map[string]any{"key": "value"}, DiscoverySource: "manual", Confidence: 1, Confirmed: true}, "")
		if err != nil {
			t.Fatal(err)
		}
		if err = resources.UpdateRelation(ctx, local, link.ID, "depends_on", "reverse"); err != nil {
			t.Fatal(err)
		}
		graph, err := store.Topology(ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]string{edge.ID: "both", "resource_relation:" + link.ID: "reverse"}
		for _, item := range graph.Edges {
			if direction, ok := want[item.ID]; ok && item.Metadata["direction"] == direction && item.Metadata["key"] == "value" {
				delete(want, item.ID)
			}
		}
		if len(want) > 0 {
			t.Fatalf("missing updated edges %v in %+v", want, graph.Edges)
		}
	})
}
