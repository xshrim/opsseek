package process

import (
	"context"
	"errors"
	"testing"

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

type inspectionEngineStub struct {
	request    engine.Request
	markerOnly bool
}

func (e *inspectionEngineStub) Execute(_ context.Context, request engine.Request) (engine.Result, error) {
	e.request = request
	if e.markerOnly {
		return engine.Result{Status: engine.StatusSucceeded, Output: "<!-- inspection-result: normal; skip; no event -->"}, nil
	}
	if len(request.EvidenceReferences) > 0 {
		return engine.Result{Status: engine.StatusSucceeded, Output: "恢复报告 [evidence:e1]", CitedEvidenceIDs: []string{"e1"}}, nil
	}
	return engine.Result{Status: engine.StatusSucceeded, Output: "数据库状态正常\n<!-- inspection-result: normal; skip; no event -->", TargetStates: []engine.TargetExecutionState{{Ref: "target_1", ResourceID: "resource-1", Status: "succeeded", ToolCalls: 1}}}, nil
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

func TestInspectionRunnerRemovesBulkIDsAndMapsCoverage(t *testing.T) {
	engineStub := &inspectionEngineStub{}
	runner := inspectionRunner{engine: engineStub, access: authorization.NewService(inspectionTestAuthorizationStore{}), resources: inspectionTestResources{"resource-1": {ID: "resource-1", ScopeID: "scope-1", Kind: "PostgreSQL", Name: "db"}}}
	result, err := runner.Run(context.Background(), inspection.Run{ID: "run-1", Attempt: 1}, inspection.Task{ID: "task-1", ScopeID: "scope-1", CreatedBy: "user-1", Name: "database", MaxToolCalls: 5, MaxTokens: 1000}, []string{"resource-1"}, func(_ context.Context, states []inspection.TargetState) error {
		if len(states) != 1 || states[0].Status != "succeeded" {
			return errors.New("expected one successful checkpoint")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if _, exists := engineStub.request.Input["target_resource_ids"]; exists {
		t.Fatalf("raw target IDs entered model input: %#v", engineStub.request.Input)
	}
	if _, exists := engineStub.request.Input["application_contexts"]; exists {
		t.Fatalf("bulk application context entered model input: %#v", engineStub.request.Input)
	}
	if len(result.TargetStates) != 1 || result.TargetStates[0].ResourceID != "resource-1" || result.TargetStates[0].Status != "succeeded" {
		t.Fatalf("coverage states = %+v", result.TargetStates)
	}
}

func TestInspectionRunnerRejectsResourceListThatDoesNotMatchFrozenTargets(t *testing.T) {
	runner := inspectionRunner{access: authorization.NewService(inspectionTestAuthorizationStore{}), resources: inspectionTestResources{"resource-1": {ID: "resource-1", ScopeID: "scope-1", Kind: "PostgreSQL", Name: "db"}}}
	_, err := runner.authorizedTargets(authorization.WithResourceUseFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"scope-1"}}), []string{"resource-1", "resource-2"})
	if err == nil {
		t.Fatal("authorizedTargets() silently dropped an unavailable frozen target")
	}
}

func TestInspectionResultConsumesInternalMarker(t *testing.T) {
	level, notify, reason, report := parseInspectionResult(
		"# 数据库状态\n\n连接数正常。\n\n<!-- inspection-result: warning; notify; 任务描述要求通知 -->",
	)
	if level != inspection.ResultWarning || !notify || reason != "任务描述要求通知" {
		t.Fatalf("level=%q notify=%t reason=%q", level, notify, reason)
	}
	if report != "# 数据库状态\n\n连接数正常。" {
		t.Fatalf("report still contains marker: %q", report)
	}
}

func TestInspectionResultAcceptsNoticeLevel(t *testing.T) {
	level, notify, reason, report := parseInspectionResult(
		"# 巡检结果\n\n建议关注复制延迟。\n\n<!-- inspection-result: notice; notify; 延迟高于关注阈值 -->",
	)
	if level != inspection.ResultNotice || !notify || reason != "延迟高于关注阈值" {
		t.Fatalf("level=%q notify=%t reason=%q", level, notify, reason)
	}
	if report != "# 巡检结果\n\n建议关注复制延迟。" {
		t.Fatalf("report still contains marker: %q", report)
	}
}

func TestInspectionRunnerRejectsTargetWithoutLiveResourceUsePermission(t *testing.T) {
	runner := inspectionRunner{resources: inspectionTestResources{
		"resource-1": {ID: "resource-1", ScopeID: "project-1"},
	}}
	ctx := authorization.WithResourceUseFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"other-project"}})
	_, err := runner.authorizedTargets(ctx, []string{"resource-1"})
	if !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("authorizedTargets() error = %v, want forbidden", err)
	}
}

func TestInspectionBatchAuthorizationLoadsMetadataOnceAndKeepsPerTargetState(t *testing.T) {
	resources := &inspectionBatchResources{items: map[string]resource.Resource{
		"resource-1": {ID: "resource-1", ScopeID: "scope-1", Status: "active"},
		"resource-2": {ID: "resource-2", ScopeID: "scope-2", Status: "active"},
	}}
	runner := inspectionRunner{resources: resources}
	ctx := authorization.WithResourceUseFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"scope-1"}})
	allowed, denied, err := runner.authorizeInspectionBatch(ctx, []string{"resource-1", "resource-2"})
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

func TestInspectionEventsExtractsStructuredMarkers(t *testing.T) {
	events, report := inspectionEvents("# 巡检\n\n连接耗尽。\n<!-- inspection-event: critical; 数据库连接池耗尽 -->\n<!-- inspection-event: notice; 复制延迟升高 -->")
	if len(events) != 2 || events[0].Level != "critical" || events[1].Level != "notice" || events[1].Title != "复制延迟升高" {
		t.Fatalf("events = %#v", events)
	}
	if report != "# 巡检\n\n连接耗尽。" {
		t.Fatalf("report still contains event markers: %q", report)
	}
}

type inspectionSummaryStub struct{}

func (inspectionSummaryStub) InspectionEvidence(_ context.Context, _ string, refs []engine.EvidenceReference) ([]engine.EvidenceReference, error) {
	if len(refs) != 1 || refs[0].ID != "e1" || refs[0].ExecutionID != "ex1" || refs[0].ResourceID != "r1" {
		return nil, errors.New("wrong evidence")
	}
	refs[0].Summary = "已采集"
	return refs, nil
}
func TestInspectionRetryUsesEvidenceWithoutTools(t *testing.T) {
	stub := &inspectionEngineStub{}
	runner := inspectionRunner{engine: stub, evidence: inspectionSummaryStub{}, access: authorization.NewService(inspectionTestAuthorizationStore{})}
	run := inspection.Run{ID: "run", Attempt: 2, TargetStates: []inspection.TargetState{{ResourceID: "r1", Status: "succeeded", ExecutionID: "ex1", EvidenceIDs: []string{"e1"}}}}
	result, err := runner.Run(context.Background(), run, inspection.Task{ScopeID: "scope-1", CreatedBy: "user-1"}, nil, nil)
	if err != nil || result.ReportMarkdown == "" || !stub.request.RestrictTools || len(stub.request.Context.ResourceIDs) > 0 || !stub.request.RequireEvidence {
		t.Fatalf("recovery: %+v %v", result, err)
	}
	stub.markerOnly = true
	for _, trigger := range []string{"manual", "scheduled"} {
		run.Trigger = trigger
		if _, err := runner.Run(context.Background(), run, inspection.Task{ScopeID: "scope-1", CreatedBy: "user-1"}, nil, nil); err == nil {
			t.Fatal("accepted empty report")
		}
	}
}
