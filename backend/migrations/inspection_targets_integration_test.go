//go:build integration

package migrations

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/inspection"
	"opsseek/backend/organization"
)

func TestInspectionScopeBindings(t *testing.T) {
	ctx := t.Context()
	pool := integrationPool(t)
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	org := organization.NewStore(pool)
	team, err := org.CreateTeam(ctx, organization.CreateTeamInput{Name: "Inspect", Icon: "team", Labels: map[string]string{}, OwnerIDs: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	project, err := org.CreateProject(ctx, organization.CreateProjectInput{TeamID: team.ID, Name: "Sales", ID: "sales", Icon: "project", Labels: map[string]string{}, ImportanceLevel: "ITP4", TechnicalOwnerIDs: []string{}, OperationsOwnerIDs: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO resources(id,scope_id,kind,name)
	VALUES ('team-db',$1,'PostgreSQL','team-db'),('unbound',$2,'Host','unbound'),('host',$2,'Host','host'),('off',$2,'Host','off')`, team.Scope.ID, project.Scope.ID)
	exec(`UPDATE resources SET status='disabled' WHERE id='off'`)
	exec(`INSERT INTO applications(id,project_id,name,status) VALUES
	('orders','sales','Orders','active'),('payments','sales','Payments','active'),
	('reports','sales','Reports','active'),('empty','sales','Empty','active'),('disabled','sales','Disabled','disabled')`)
	exec(`INSERT INTO application_dependencies(application_id,target_resource_id,dependency_kind,binding) VALUES
	('orders','team-db','database','{"database":"orders","secret":"never-store"}'),
	('reports','team-db','database','{"database":"orders"}'),
	('payments','team-db','database','{"database":"payments"}')`)
	exec(`INSERT INTO application_instances(application_id,name,runtime_kind,target_resource_id,selector) VALUES
	('orders','web','virtual_machine','host','{"process_command_line":"web","other":"omit"}'),
	('empty','off','virtual_machine','off','{"process_command_line":"disabled"}')`)
	store := inspection.NewStore(pool)
	svc := inspection.NewService(store, nil)
	task := inspection.Task{ScopeID: team.Scope.ID, Name: "巡检", Status: inspection.TaskActive, ProviderID: "channel", ModelName: "model", Cron: "* * * * *", TimeoutSeconds: 60, MaxToolCalls: 12, MaxTokens: 1000, Labels: map[string]string{}}
	resolve := func(ctx context.Context, task inspection.Task) ([]string, error) {
		id, err := store.CreateManualRun(ctx, task, time.Now())
		if err != nil {
			return nil, err
		}
		_, _, ids, err := store.GetRun(ctx, id)
		return ids, err
	}
	if ids, err := resolve(ctx, task); !inspection.IsInvalid(err) || len(ids) != 0 {
		t.Fatalf("owner expanded: %v %v", ids, err)
	}
	task.TargetResourceIDs = []string{"host"}
	if ids, err := resolve(ctx, task); err != nil || !slices.Equal(ids, []string{"host"}) {
		t.Fatalf("resource alone: %v %v", ids, err)
	}
	task.TargetResourceIDs = nil
	task.TargetApplicationIDs = []string{"orders"}
	if ids, err := resolve(ctx, task); err != nil || !slices.Equal(ids, []string{"host", "team-db"}) {
		t.Fatalf("application runtime and dependencies: %v %v", ids, err)
	}
	task.TargetResourceIDs = []string{"host", "team-db"}
	task.TargetScopeIDs = []string{team.Scope.ID, project.Scope.ID}
	saved, err := store.CreateTask(ctx, task, "")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if n, err := store.ScheduleDue(ctx, now.Add(2*time.Minute)); err != nil || n != 1 {
		t.Fatalf("schedule: %d %v", n, err)
	}
	var scheduled string
	if err := pool.QueryRow(ctx, `SELECT id FROM inspection_runs WHERE task_id=$1`, saved.ID).Scan(&scheduled); err != nil {
		t.Fatal(err)
	}
	run, snapshot, resources, err := store.GetRun(ctx, scheduled)
	if err != nil || snapshot.MaxToolCalls != 12 || !slices.Equal(resources, []string{"host", "team-db", "unbound"}) {
		t.Fatalf("resources: %v %+v %v", resources, snapshot, err)
	}
	check := func(id string) {
		t.Helper()
		got, _, _, err := store.GetRun(ctx, id)
		if err != nil || !reflect.DeepEqual(run.Applications, got.Applications) {
			t.Fatalf("application snapshot: %+v %v", got.Applications, err)
		}
	}
	options := inspection.InspectionBindings(run.Applications, resources)
	if len(run.Applications) != 4 {
		t.Fatalf("overlapping selections: apps=%v", run.Applications)
	}
	if len(options["team-db"]) != 2 || len(options["team-db"][0].Applications) != 2 || len(options["team-db"][0].Locator) != 1 || len(options["host"]) != 1 || len(options["host"][0].Locator) != 1 {
		t.Fatalf("options: %+v", options)
	}
	manual, err := svc.StartManualRun(authorization.WithScopeFilter(ctx, authorization.ScopeFilter{SubjectID: "operator", ScopeIDs: []string{task.ScopeID}}), task.ScopeID, saved.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	task.TargetResourceIDs = nil
	task.TargetApplicationIDs = nil
	task.ScopeID = project.Scope.ID
	task.TargetScopeIDs = []string{project.Scope.ID}
	if ids, err := resolve(ctx, task); err != nil || !slices.Equal(ids, resources) {
		t.Fatalf("shared upstream: %v %v", ids, err)
	}
	limited := authorization.WithResourceUseFilter(ctx, authorization.ResourceFilter{ScopeIDs: []string{project.Scope.ID}})
	if ids, err := resolve(limited, task); err != nil || !slices.Equal(ids, []string{"host", "unbound"}) {
		t.Fatalf("limited targets: %v %v", ids, err)
	}
	task.TargetScopeIDs = nil
	task.TargetApplicationIDs = []string{"orders", "payments", "empty", "reports"}
	debug, err := store.CreateManualRun(ctx, task, now)
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE application_dependencies SET binding='{"database":"orders"}' WHERE application_id='payments'`)
	check(scheduled)
	check(manual)
	check(debug)
	exec(`UPDATE inspection_runs SET status='succeeded',completed_at=now(),
		result_level=CASE WHEN id=$1 THEN 'warning' ELSE 'normal' END WHERE id IN ($1,$2)`, manual, scheduled)
	exec(`UPDATE inspection_run_targets SET status='succeeded' WHERE run_id IN ($1,$2) AND resource_id IN ('host','team-db')`, manual, scheduled)
	workspace, err := application.NewStore(pool).Workspace(ctx, project.ID)
	if err != nil || workspace.Summary.Events != 1 || len(workspace.Events) != 1 || workspace.Events[0].ID != manual ||
		!slices.Equal(workspace.Events[0].TargetResourceIDs, []string{"host", "team-db"}) {
		t.Fatalf("expected one attention event with both resources: %+v %v", workspace.Events, err)
	}
	updated, err := store.CreateManualRun(ctx, task, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	newRun, _, newResources, err := store.GetRun(ctx, updated)
	if err != nil {
		t.Fatal(err)
	}
	if count := len(inspection.InspectionBindings(newRun.Applications, newResources)["team-db"]); count != 1 {
		t.Fatalf("expected shared database binding to be deduplicated, got %d bindings", count)
	}
	task.TargetApplicationIDs = []string{"empty"}
	task.CreatedBy = "user"
	empty, err := store.CreateManualRun(ctx, task, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DebugProgress(limited, task.ScopeID, empty, "user", ""); err != nil {
		t.Fatal(err)
	}
	var budget int
	if err := pool.QueryRow(ctx, `INSERT INTO inspection_tasks(scope_id,name,cron,status) VALUES($1,'默认预算','* * * * *','draft') RETURNING max_tool_calls`, task.ScopeID).Scan(&budget); err != nil || budget != 24 {
		t.Fatalf("default budget: %d %v", budget, err)
	}
}
