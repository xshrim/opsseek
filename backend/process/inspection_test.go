package process

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/inspection"
	"opsseek/backend/resource"
)

type inspectionTestResources map[string]resource.Resource

func (r inspectionTestResources) Get(_ context.Context, id string) (resource.Resource, error) {
	item, ok := r[id]
	if !ok {
		return resource.Resource{}, resource.ErrNotFound
	}
	return item, nil
}

func (r inspectionTestResources) GetMetadataMany(_ context.Context, ids []string) ([]resource.Resource, error) {
	items := make([]resource.Resource, 0, len(ids))
	for _, id := range ids {
		if item, ok := r[id]; ok {
			items = append(items, item)
		}
	}
	return items, nil
}

type inspectionBatchResources struct {
	items map[string]resource.Resource
	calls int
}

func (r *inspectionBatchResources) Get(_ context.Context, id string) (resource.Resource, error) {
	item, ok := r.items[id]
	if !ok {
		return resource.Resource{}, resource.ErrNotFound
	}
	return item, nil
}

func (r *inspectionBatchResources) GetMetadataMany(_ context.Context, ids []string) ([]resource.Resource, error) {
	r.calls++
	return inspectionTestResources(r.items).GetMetadataMany(context.Background(), ids)
}

const validReport = `{"level":"info","content":"运行正常","evidence":"已确认可用","knowledge":"","reason":"无异常","unchecked":[]}`

func TestInspectionNotificationContent(t *testing.T) {
	instruction := inspectionReportInstruction("只输出两行")
	for _, required := range []string{"只输出两行", "严格遵循其模板", "content", "evidence", "knowledge", "reason", "禁止插入"} {
		if !strings.Contains(instruction, required) {
			t.Fatalf("missing %q in instruction", required)
		}
	}
	raw := `{"level":"notice","content":"  db[evidence:r]\n  10ms[knowledge:k]\n","evidence":"10ms[evidence:r]","knowledge":"手册[knowledge:k]","reason":"响应变慢[evidence:r]","unchecked":["日志[knowledge:k]"]}`
	out, err := decodeInspectionReport(raw)
	if err != nil || out.Content != "  db\n  10ms\n" || out.Evidence != "10ms" || out.Knowledge != "手册" ||
		out.Reason != "响应变慢" || len(out.Unchecked) != 1 || out.Unchecked[0] != "日志" {
		t.Fatalf("report=%+v err=%v", out, err)
	}
	for _, invalid := range []string{
		strings.Replace(validReport, "运行正常", "[evidence:r]", 1),
		strings.Replace(validReport, `"knowledge":"",`, "", 1),
		strings.Replace(validReport, `"content"`, `"report_markdown"`, 1),
	} {
		if _, err := decodeInspectionReport(invalid); err == nil {
			t.Fatalf("invalid report accepted: %s", invalid)
		}
	}
}

type inspectionEngineStub struct {
	calls   int
	request engine.Request
}

func (e *inspectionEngineStub) Execute(_ context.Context, request engine.Request) (engine.Result, error) {
	e.request = request
	e.calls++

	return engine.Result{ExecutionID: request.ExecutionID, Status: engine.StatusSucceeded, Output: validReport, Evidence: []engine.EvidenceReference{{ID: "e1", ResourceID: "resource-1", Status: engine.StatusSucceeded}}, TargetStates: []engine.TargetExecutionState{{Targets: []string{"target_1"}, ResourceID: "resource-1", Status: "succeeded", ToolCalls: 1, EvidenceIDs: []string{"e1"}}}}, nil
}

type inspectionTestAuthorizationStore struct{}

func (inspectionTestAuthorizationStore) ResolveScopes(context.Context, authorization.Subject, authorization.Permission) (authorization.ScopeFilter, error) {
	return authorization.ScopeFilter{ScopeIDs: []string{"scope-1"}}, nil
}
func (inspectionTestAuthorizationStore) ResolveResourceAccess(context.Context, authorization.Subject, authorization.Permission) (authorization.ResourceFilter, error) {
	return authorization.ResourceFilter{ScopeIDs: []string{"scope-1"}, ResourceIDs: []string{"resource-1"}}, nil
}
func (inspectionTestAuthorizationStore) EnsureBootstrapAdmin(context.Context, string) error {
	return nil
}

type inspectionTestApps []application.Application

func (a inspectionTestApps) GetMetadataMany(context.Context, []string) ([]application.Application, error) {
	return a, nil
}

type missingInspectionApps struct{}

func (missingInspectionApps) GetMetadataMany(context.Context, []string) ([]application.Application, error) {
	return nil, application.ErrNotFound
}

func TestInspectionTimeoutRechecksPreviousReport(t *testing.T) {
	expired, cancel := context.WithTimeout(t.Context(), -time.Second)
	defer cancel()
	run := inspection.Run{ReportAttempt: 1, EvidenceIDs: []string{"e"}, ReportEvidence: []engine.EvidenceReference{{ID: "e"}}}
	req := engine.Request{EvidenceAccess: func(check context.Context, _ []engine.EvidenceReference) map[string]bool {
		_, bounded := check.Deadline()
		return map[string]bool{"e": bounded && check.Err() == nil}
	}}
	if !canReuseInspectionReport(expired, req, run, expired.Err()) || canReuseInspectionReport(expired, req, run, authorization.ErrForbidden) {
		t.Fatal("expected fresh access check on timeout only")
	}
}

func TestInspectionReportRequiresCurrentEvidenceAccess(t *testing.T) {
	runner := inspectionRunner{engine: interruptedInspection{}, access: authorization.NewService(inspectionTestAuthorizationStore{}), resources: inspectionTestResources{"resource-1": {ID: "resource-1", ScopeID: "scope-1"}}}
	task := inspection.Task{ScopeID: "scope-1", UpdatedBy: "editor"}
	run := inspection.Run{ID: "run", Attempt: 2, ReportAttempt: 1, EvidenceIDs: []string{"ev"}, ReportEvidence: []engine.EvidenceReference{{ID: "ev", ResourceID: "resource-1"}}}
	for _, id := range []string{"resource-1", "unavailable"} {
		run.ReportEvidence[0].ResourceID = id
		result, err := runner.Run(t.Context(), run, task, []string{"resource-1"})
		if err == nil || result.AllowPreviousReport != (id == "resource-1") {
			t.Fatal(id, result, err)
		}
	}
	runner.applications = missingInspectionApps{}
	run.Applications = []inspection.RunApplication{{ID: "deleted"}}
	if result, err := runner.Run(t.Context(), run, task, []string{"resource-1"}); !errors.Is(err, authorization.ErrForbidden) || result.AllowPreviousReport {
		t.Fatal(result, err)
	}
}

func TestInspectionFrozenAppCoverage(t *testing.T) {
	stub := &inspectionEngineStub{}
	apps := inspectionTestApps{{ID: "a", ProjectScopeID: "scope-1"}, {ID: "b", ProjectScopeID: "scope-1"}}
	runner := inspectionRunner{engine: stub, applications: apps, access: authorization.NewService(inspectionTestAuthorizationStore{}), resources: inspectionTestResources{"resource-1": {ID: "resource-1", ScopeID: "scope-1"}}}
	task := inspection.Task{ScopeID: "scope-1", UpdatedBy: "user", MaxToolCalls: 1}
	run := inspection.Run{ID: "run", Attempt: 1, Applications: []inspection.RunApplication{
		{ID: "a", Name: "Orders", ProjectScopeID: "scope-1", ProjectName: "Sales", RuntimeKind: application.RuntimeDocker, Bindings: []inspection.RunBinding{
			{ResourceID: "resource-1", Locator: map[string]any{"database": "orders"}},
			{ResourceID: "resource-1", Locator: map[string]any{"database": "payments"}},
		}},
		{ID: "b", Name: "Empty", ProjectScopeID: "scope-1", ProjectName: "Sales"},
	}}
	ids := []string{"resource-1"}
	out, err := runner.Run(t.Context(), run, task, ids)
	if err != nil || out.ResultLevel != inspection.ResultInfo || len(out.Unchecked) != 0 || !strings.Contains(stub.request.Instruction, "Empty") {
		t.Fatalf("mixed report: %+v %v", out, err)
	}
	options := stub.request.Context.BindingOptions["resource-1"]
	if len(options) != 2 || options[0].Applications[0] != "Sales / Orders (Docker)" || stub.request.SkillSelection.ObjectKinds[0] != "application" {
		t.Fatalf("missing app context: %+v", options)
	}
	apps[0].Status = "disabled"
	if stub.request.EvidenceAccess(t.Context(), []engine.EvidenceReference{{ID: "e1", ResourceID: "resource-1"}})["e1"] {
		t.Fatal("disabled application still authorized at report time")
	}
	if _, err := runner.Run(t.Context(), run, task, ids); !errors.Is(err, authorization.ErrForbidden) || stub.calls != 1 {
		t.Fatalf("disabled app: %v", err)
	}
	run.Applications = run.Applications[1:]
	runner.applications = apps[1:]
	out, err = runner.Run(t.Context(), run, task, nil)
	if err == nil || !out.Partial || len(out.Unchecked) < 1 || stub.calls != 1 || !strings.Contains(out.Unchecked[0], "Empty") || out.Content != "" {
		t.Fatalf("unbound: %+v %v", out, err)
	}
}

func TestInspectionActorByTrigger(t *testing.T) {
	task := inspection.Task{ScopeID: "scope-1", CreatedBy: "creator", UpdatedBy: "editor", MaxToolCalls: 5, MaxTokens: 1000}
	for _, tc := range []struct{ trigger, user, want string }{
		{"schedule", "", "editor"}, {"manual", "operator", "operator"}, {"debug", "debugger", "debugger"}, {"manual", "", ""},
	} {
		stub := &inspectionEngineStub{}
		runner := inspectionRunner{engine: stub, access: authorization.NewService(inspectionTestAuthorizationStore{}), resources: inspectionTestResources{"resource-1": {ID: "resource-1", ScopeID: "scope-1", Kind: "PostgreSQL", Name: "db"}}}
		run := inspection.Run{ID: "run", Attempt: 2, Trigger: tc.trigger, TriggeredBy: tc.user}
		_, err := runner.Run(t.Context(), run, task, []string{"resource-1"})
		if tc.want == "" {
			if !errors.Is(err, authorization.ErrForbidden) || stub.calls != 0 {
				t.Fatalf("missing actor: %v", err)
			}
			continue
		}
		if err != nil || stub.request.ActorID != tc.want {
			t.Fatalf("%s: got actor=%s err=%v", tc.trigger, stub.request.ActorID, err)
		}
	}
}

func TestInspectionRunnerRejectsTargetWithoutLiveResourceUsePermission(t *testing.T) {
	runner := inspectionRunner{resources: inspectionTestResources{
		"resource-1": {ID: "resource-1", ScopeID: "project-1"},
	}}
	ctx := authorization.WithResourceUseFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"other-project"}})
	_, _, err := runner.authorizeInspectionTargets(ctx, []string{"resource-1"})
	if !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("authorizeInspectionTargets() error = %v, want forbidden", err)
	}
}

func TestInspectionBatchAuthorizationLoadsMetadataOnceAndKeepsPerTargetState(t *testing.T) {
	resources := &inspectionBatchResources{items: map[string]resource.Resource{
		"resource-1": {ID: "resource-1", ScopeID: "scope-1", Status: "active"},
		"resource-2": {ID: "resource-2", ScopeID: "scope-2", Status: "active"},
	}}
	runner := inspectionRunner{resources: resources}
	ctx := authorization.WithResourceUseFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"scope-1"}})
	allowed, denied, err := runner.authorizeInspectionTargets(ctx, []string{"resource-1", "resource-2"})
	if !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("authorization error = %v, want forbidden for one denied target", err)
	}
	if resources.calls != 1 {
		t.Fatalf("metadata queries = %d, want one batch query", resources.calls)
	}
	if len(allowed) != 1 || allowed[0] != "resource-1" {
		t.Fatalf("allowed targets = %v", allowed)
	}
	if len(denied) != 1 || denied[0].ResourceID != "resource-2" || denied[0].Status != "forbidden" {
		t.Fatalf("denied target states = %+v", denied)
	}
}

func TestInspectionCandidateScopeDoesNotForceCoverage(t *testing.T) {
	resources := inspectionTestResources{}
	var ids []string
	for i := 1; i <= 20; i++ {
		id := fmt.Sprintf("resource-%d", i)
		resources[id] = resource.Resource{ID: id, ScopeID: "scope-1"}
		ids = append(ids, id)
	}
	stub := &inspectionEngineStub{}
	runner := inspectionRunner{engine: stub, resources: resources, access: authorization.NewService(inspectionTestAuthorizationStore{})}
	result, err := runner.Run(t.Context(), inspection.Run{ID: "run", Attempt: 1}, inspection.Task{UpdatedBy: "editor", ScopeID: "scope-1", Description: "只查询指定数据库", MaxToolCalls: 1}, ids)
	req := stub.request
	if err != nil || stub.calls != 1 || len(req.Context.ResourceIDs) != 20 || !req.Context.DynamicResources || !req.Context.TrackTargetStates || len(result.TargetStates) != 1 || result.Partial || !strings.Contains(req.Instruction, "只查询指定数据库") {
		t.Fatal(err, result, req.Context)
	}
}
func TestInspectionReportGradesIndependentOfUnchecked(t *testing.T) {
	for _, level := range []string{"info", "notice", "warning", "critical"} {
		raw := strings.Replace(strings.Replace(validReport, "info", level, 1), "[]", `["无","日志","日志"]`, 1)
		out, err := decodeInspectionReport(raw)
		if err != nil || out.ResultLevel != level || len(out.Unchecked) != 1 || out.Content != "运行正常" || out.Partial {
			t.Fatal(out, err)
		}
	}
	for _, raw := range []string{"{}", strings.Replace(validReport, "info", "normal", 1), strings.Replace(validReport, "运行正常", " ", 1), strings.Replace(validReport, "[]", "null", 1), strings.Replace(validReport, "{", `{"level":"warning",`, 1), strings.Replace(validReport, "{", `{"notify":true,`, 1), validReport + "{}"} {
		if _, err := decodeInspectionReport(raw); err == nil {
			t.Fatal(raw)
		}
	}
}

type interruptedInspection struct{}

func (interruptedInspection) Execute(context.Context, engine.Request) (engine.Result, error) {
	return engine.Result{Status: engine.StatusFailed, Output: `{"content":"已有内容`, Evidence: []engine.EvidenceReference{{ID: "obs", ResourceID: "db", Status: engine.StatusSucceeded}}}, context.DeadlineExceeded
}
func TestInterruptedInspectionKeepsVerifiedDraft(t *testing.T) {
	out, err := (inspectionRunner{engine: interruptedInspection{}}).executeInspection(t.Context(), engine.Request{Context: engine.ContextRequest{ResourceIDs: []string{"db"}}})
	if !errors.Is(err, context.DeadlineExceeded) || out.Content != "已有内容" || !out.Partial {
		t.Fatal(out, err)
	}
}
func TestInspectionUnavailableCandidateDoesNotStopOthers(t *testing.T) {
	stub := &inspectionEngineStub{}
	runner := inspectionRunner{engine: stub, access: authorization.NewService(inspectionTestAuthorizationStore{}), resources: inspectionTestResources{"resource-1": {ID: "resource-1", ScopeID: "scope-1"}}}
	out, err := runner.Run(t.Context(), inspection.Run{ID: "run", Attempt: 1}, inspection.Task{ScopeID: "scope-1", UpdatedBy: "u"}, []string{"resource-1", "missing"})
	if err != nil || len(stub.request.Context.ResourceIDs) != 1 || len(out.Unchecked) != 0 || len(out.TargetStates) != 2 || out.TargetStates[1].Status != "forbidden" {
		t.Fatal(out, err)
	}
}

func TestInspectionRejectsEvidenceOutsideCandidates(t *testing.T) {
	runner := inspectionRunner{engine: &inspectionEngineStub{}}
	out, err := runner.executeInspection(t.Context(), engine.Request{Context: engine.ContextRequest{ResourceIDs: []string{"other"}}})
	if err == nil || !out.Partial || out.Content != "" || len(out.Unchecked) != 1 {
		t.Fatal(out, err)
	}
}

func TestInspectionInvestigationPolicy(t *testing.T) {
	stub := &inspectionEngineStub{}
	resources := inspectionTestResources{"resource-1": {ID: "resource-1", ScopeID: "scope-1"}}
	runner := inspectionRunner{engine: stub, access: authorization.NewService(inspectionTestAuthorizationStore{}), resources: resources}
	run := inspection.Run{ID: "run", Attempt: 3, Trigger: "schedule"}
	for _, tc := range []struct {
		group   string
		level   int
		enabled bool
	}{{"", 5, false}, {"grp", 1, false}, {"grp", 2, true}, {"grp", 5, true}} {
		task := inspection.Task{ScopeID: "scope-1", UpdatedBy: "editor", ExpertGroupID: tc.group, ExpertGroupVersionID: "v1", Collaboration: tc.level}
		if _, err := runner.Run(t.Context(), run, task, []string{"resource-1"}); err != nil {
			t.Fatal(err)
		}
		policy := stub.request.Investigation
		if (policy != nil) != tc.enabled {
			t.Fatal(tc)
		}
		if policy == nil {
			continue
		}
		if !policy.MembersOnly || policy.MaxTasks != 4 || policy.Concurrency != 2 || policy.Collaboration != tc.level || policy.ExecutionID("investigation_1") != "inspection:run:3:investigation_1:1" {
			t.Fatal(policy)
		}
		if _, err := policy.Authorize(t.Context(), []string{"resource-1"}); err != nil {
			t.Fatal(err)
		}
		if _, err := policy.Authorize(t.Context(), []string{"other"}); !errors.Is(err, authorization.ErrForbidden) {
			t.Fatal("scope expanded", err)
		}
	}
	resources["resource-1"] = resource.Resource{ID: "resource-1", ScopeID: "scope-1", Status: "disabled"}
	if _, err := stub.request.Investigation.Authorize(t.Context(), []string{"resource-1"}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatal("disabled target accepted", err)
	}
}
