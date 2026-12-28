package process

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"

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

const validReport = `{"level":"normal","notify":false,"notification_level":"","notification_content":"","reason":"无异常","report_markdown":"运行正常","events":[]}`

type inspectionEngineStub struct {
	calls      int
	request    engine.Request
	markerOnly bool
	summary    string
}

func (e *inspectionEngineStub) Execute(_ context.Context, request engine.Request) (engine.Result, error) {
	e.request = request
	e.calls++
	if e.markerOnly {
		return engine.Result{Status: engine.StatusSucceeded, Output: "{}"}, nil
	}
	if len(request.EvidenceReferences) > 0 {
		report := e.summary
		if report == "" {
			report = validReport
		}
		return engine.Result{ExecutionID: request.ExecutionID, Status: engine.StatusSucceeded, Output: report, Evidence: request.EvidenceReferences, TotalTokens: 10}, nil
	}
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
func (inspectionTestApps) DiagnosticContexts(context.Context, []string) ([]application.DiagnosticContext, error) {
	return nil, errors.New("frozen bindings must not be reloaded")
}

func TestInspectionFrozenAppCoverage(t *testing.T) {
	stub := &inspectionEngineStub{}
	apps := inspectionTestApps{{ID: "a", ProjectScopeID: "scope-1"}, {ID: "b", ProjectScopeID: "scope-1"}}
	runner := inspectionRunner{engine: stub, applications: apps, access: authorization.NewService(inspectionTestAuthorizationStore{}), resources: inspectionTestResources{"resource-1": {ID: "resource-1", ScopeID: "scope-1"}}}
	task := inspection.Task{ScopeID: "scope-1", CreatedBy: "user", MaxToolCalls: 1}
	run := inspection.Run{ID: "run", Attempt: 1, Applications: []inspection.RunApplication{
		{ID: "a", Name: "Orders", ProjectScopeID: "scope-1", ProjectName: "Sales", RuntimeKind: application.RuntimeDocker, Bindings: []inspection.RunBinding{
			{ResourceID: "resource-1", Locator: map[string]any{"database": "orders"}},
			{ResourceID: "resource-1", Locator: map[string]any{"database": "payments"}},
		}},
		{ID: "b", Name: "Empty", ProjectScopeID: "scope-1", ProjectName: "Sales"},
	}}
	ids := []string{"resource-1"}
	if _, err := runner.Run(t.Context(), run, task, ids, nil); !inspection.IsInvalid(err) || stub.calls != 0 {
		t.Fatalf("binding budget: %v", err)
	}
	task.MaxToolCalls = 24
	out, err := runner.Run(t.Context(), run, task, ids, nil)
	if err != nil || out.ResultLevel != inspection.ResultWarning || len(out.Unchecked) != 1 || !strings.Contains(out.ReportMarkdown, "Empty 无可采集资源") {
		t.Fatalf("mixed report: %+v %v", out, err)
	}
	options := stub.request.Context.BindingOptions["resource-1"]
	if len(options) != 2 || options[0].Applications[0] != "Sales / Orders (Docker)" || stub.request.SkillSelection.ObjectKinds[0] != "application" {
		t.Fatalf("missing app context: %+v", options)
	}
	apps[0].Status = "disabled"
	if _, err := runner.Run(t.Context(), run, task, ids, nil); !errors.Is(err, authorization.ErrForbidden) || stub.calls != 1 {
		t.Fatalf("disabled app: %v", err)
	}
	run.Applications = run.Applications[1:]
	runner.applications = apps[1:]
	out, err = runner.Run(t.Context(), run, task, nil, nil)
	if !inspection.IsInvalid(err) || !out.Partial || !strings.Contains(out.ReportMarkdown, "未核实应用") || stub.calls != 1 {
		t.Fatalf("unbound: %+v %v", out, err)
	}
}

func TestInspectionRunnerRemovesBulkIDsAndMapsCoverage(t *testing.T) {
	engineStub := &inspectionEngineStub{}
	runner := inspectionRunner{engine: engineStub, access: authorization.NewService(inspectionTestAuthorizationStore{}), resources: inspectionTestResources{"resource-1": {ID: "resource-1", ScopeID: "scope-1", Kind: "PostgreSQL", Name: "db"}}}
	result, err := runner.Run(context.Background(), inspection.Run{ID: "run-1", Attempt: 1}, inspection.Task{ID: "task-1", ScopeID: "scope-1", CreatedBy: "user-1", Name: "database", ProviderID: "provider", ModelName: "inspect-model", MaxToolCalls: 5, MaxTokens: 1000}, []string{"resource-1"}, func(_ context.Context, batch inspection.ExecutionResult) error {
		states := batch.TargetStates
		if len(states) != 1 || states[0].Status != "succeeded" {
			return errors.New("expected one successful checkpoint")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if engineStub.request.ProviderID != "provider" || engineStub.request.ModelName != "inspect-model" || len(engineStub.request.OutputSchema) == 0 {
		t.Fatalf("unexpected model or schema: %s %s", engineStub.request.ProviderID, engineStub.request.ModelName)
	}
	if _, exists := engineStub.request.Input["target_resource_ids"]; exists {
		t.Fatalf("raw target IDs entered model input: %#v", engineStub.request.Input)
	}
	if !strings.HasPrefix(engineStub.request.Instruction, inspectionCollect) || !engineStub.request.RequireEvidenceStorage {
		t.Fatalf("missing inspection collection or evidence requirement: %s", engineStub.request.Instruction)
	}
	if _, exists := engineStub.request.Input["application_contexts"]; exists {
		t.Fatalf("bulk application context entered model input: %#v", engineStub.request.Input)
	}
	if len(result.VerifiedEvidenceIDs) != 1 || result.VerifiedEvidenceIDs[0] != "e1" || len(result.Sources) != 1 || result.Sources[0] != "resource-1" || len(result.TargetStates) != 1 || result.TargetStates[0].ResourceID != "resource-1" || result.TargetStates[0].Status != "succeeded" {
		t.Fatalf("coverage states = %+v", result.TargetStates)
	}
}

func TestInspectionRunnerRejectsResourceListThatDoesNotMatchFrozenTargets(t *testing.T) {
	runner := inspectionRunner{access: authorization.NewService(inspectionTestAuthorizationStore{}), resources: inspectionTestResources{"resource-1": {ID: "resource-1", ScopeID: "scope-1", Kind: "PostgreSQL", Name: "db"}}}
	_, _, err := runner.authorizeInspectionBatch(authorization.WithResourceUseFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"scope-1"}}), []string{"resource-1", "resource-2"})
	if err == nil {
		t.Fatal("authorizeInspectionBatch() silently dropped an unavailable frozen target")
	}
}

func TestInspectionBudgetPreflight(t *testing.T) {
	stub := &inspectionEngineStub{}
	runner := inspectionRunner{engine: stub, access: authorization.NewService(inspectionTestAuthorizationStore{})}
	_, err := runner.Run(t.Context(), inspection.Run{}, inspection.Task{ScopeID: "scope-1", CreatedBy: "user-1", MaxToolCalls: 1}, []string{"a", "b"}, nil)
	if !inspection.IsInvalid(err) || stub.calls != 0 {
		t.Fatalf("budget validation: %v (%d)", err, stub.calls)
	}
}

func TestInspectionReportInstructions(t *testing.T) {
	const task = "核对数据库复制延迟"
	report := inspectionReportInstruction(task)
	for _, term := range []string{task, "report_markdown", "notify", "events"} {
		if strings.Count(report, term) != 1 {
			t.Fatalf("expected one %q in %s", term, report)
		}
	}
	for _, term := range []string{"单次快照", "unchecked", "不得判为 normal", "不得低于最高事件等级", "平台模板"} {
		if !strings.Contains(report, term) {
			t.Errorf("missing report rule %q", term)
		}
	}
	for _, stage := range []string{inspectionRecover, inspectionSummarize} {
		if strings.Contains(stage+report, "逐一检查目标") || !strings.Contains(stage, "不再调用工具") {
			t.Errorf("conflicting read-only instruction: %s", stage)
		}
	}
}

func TestInspectionTaskDecidesNotification(t *testing.T) {
	raw := strings.Replace(validReport, `"notify":false,"notification_level":"","notification_content":""`, `"notify":true,"notification_level":"notice","notification_content":"在线 3 台"`, 1)
	daily, err := decodeInspectionReport(raw)
	if err != nil || daily.ResultLevel != "normal" || !daily.NotificationRequested || daily.NotificationLevel != "notice" || daily.NotificationContent != "在线 3 台" || len(daily.Events) != 0 {
		t.Fatalf("daily report: %+v %v", daily, err)
	}
	silent, err := decodeInspectionReport(strings.Replace(validReport, "normal", "critical", 1))
	if err != nil || silent.NotificationRequested || silent.ResultLevel != "critical" {
		t.Fatalf("silent report: %+v %v", silent, err)
	}
}
func TestInvalidReportsNeverDefaultToNormal(t *testing.T) {
	for _, raw := range []string{strings.Replace(validReport, `"level":"normal"`, `"level":"critical","level":"normal"`, 1), strings.Replace(validReport, `"events":[]`, `"events":[{"statement":"故障","statement":"正常","level":"info"}]`, 1), "数据库不可用", "{}", strings.Replace(validReport, "normal", "urgent", 1), strings.Replace(validReport, "false", "null", 1), strings.Replace(validReport, `"events":[]`, `"events":[{"statement":"故障","level":"critical"}]`, 1)} {
		if _, err := decodeInspectionReport(raw); err == nil {
			t.Fatal(raw)
		}
	}
}
func TestInspectionRunnerRejectsTargetWithoutLiveResourceUsePermission(t *testing.T) {
	runner := inspectionRunner{resources: inspectionTestResources{
		"resource-1": {ID: "resource-1", ScopeID: "project-1"},
	}}
	ctx := authorization.WithResourceUseFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"other-project"}})
	_, _, err := runner.authorizeInspectionBatch(ctx, []string{"resource-1"})
	if !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("authorizeInspectionBatch() error = %v, want forbidden", err)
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

func TestInspectionReusesCompletedBatch(t *testing.T) {
	stub := &inspectionEngineStub{}
	runner := inspectionRunner{engine: stub, evidence: inspectionSummaryStub{}, access: authorization.NewService(inspectionTestAuthorizationStore{})}
	states := []inspection.TargetState{{ResourceID: "r1", Status: "succeeded", ExecutionID: "ex1", EvidenceIDs: []string{"e1"}}}
	run := inspection.Run{ID: "run", Attempt: 2, TargetStates: states, CompletedBatches: []inspection.ExecutionResult{{TargetStates: states, ExecutionIDs: []string{"ex1"}, ReportMarkdown: "原报告", ResultLevel: "warning", NotificationRequested: true}}}
	result, err := runner.Run(t.Context(), run, inspection.Task{ScopeID: "scope-1", CreatedBy: "user-1"}, nil, nil)
	if err != nil || stub.calls != 0 || result.ReportMarkdown != "原报告" || !result.NotificationRequested || result.ResultLevel != "warning" {
		t.Fatalf("result=%+v calls=%d err=%v", result, stub.calls, err)
	}
	run.CompletedBatches[0].Events = []inspection.EventInput{{Title: "宕机", Level: "critical"}}
	if _, err := runner.Run(t.Context(), run, inspection.Task{ScopeID: "scope-1", CreatedBy: "user-1"}, nil, nil); err == nil || stub.calls != 0 {
		t.Fatal("accepted inconsistent checkpoint")
	}
	run.CompletedBatches[0].Events = nil
	run.CompletedBatches[0].ExecutionIDs[0] = "invalid"
	runner.resources = inspectionTestResources{"resource-1": {ID: "resource-1", ScopeID: "scope-1"}}
	if _, err := runner.Run(t.Context(), run, inspection.Task{ScopeID: "scope-1", CreatedBy: "user-1"}, []string{"resource-1"}, nil); err == nil || stub.calls != 0 {
		t.Fatal("unverified report reused or new targets collected")
	}
}

type inspectionSummaryStub struct{}

func (inspectionSummaryStub) InspectionEvidence(_ context.Context, _ string, refs []engine.EvidenceReference) ([]engine.EvidenceReference, error) {
	if len(refs) != 1 || refs[0].ID != "e1" || refs[0].ExecutionID != "ex1" || refs[0].ResourceID != "r1" {
		return nil, errors.New("wrong evidence")
	}
	refs[0].Summary = "已采集"
	refs[0].Status = engine.StatusSucceeded
	return refs, nil
}
func TestInspectionRetryUsesEvidenceWithoutTools(t *testing.T) {
	stub := &inspectionEngineStub{}
	runner := inspectionRunner{engine: stub, evidence: inspectionSummaryStub{}, access: authorization.NewService(inspectionTestAuthorizationStore{})}
	run := inspection.Run{ID: "run", Attempt: 2, TargetStates: []inspection.TargetState{{ResourceID: "r1", Status: "succeeded", ExecutionID: "ex1", EvidenceIDs: []string{"e1"}}}}
	result, err := runner.Run(context.Background(), run, inspection.Task{ScopeID: "scope-1", CreatedBy: "user-1", SkillID: "chosen", Description: "只汇总版本"}, nil, func(_ context.Context, b inspection.ExecutionResult) error {
		run.CompletedBatches = append(run.CompletedBatches, b)
		return nil
	})
	if stub.request.SkillID != "chosen" || !strings.Contains(stub.request.Instruction, "只汇总版本") || len(stub.request.OutputSchema) == 0 {
		t.Fatal("lost task settings during recovery")
	}
	if err != nil || result.ReportMarkdown == "" || !stub.request.RestrictTools || len(stub.request.Context.ResourceIDs) > 0 || !stub.request.RequireEvidenceStorage {
		t.Fatalf("recovery: %+v %v", result, err)
	}
	run.Attempt++
	reused, err := runner.Run(t.Context(), run, inspection.Task{ScopeID: "scope-1", CreatedBy: "user-1"}, nil, nil)
	if err != nil || stub.calls != 1 || reused.ReportMarkdown != result.ReportMarkdown {
		t.Fatalf("repeated recovery: %+v %v calls=%d", reused, err, stub.calls)
	}
	run.CompletedBatches = nil
	stub.markerOnly = true
	for _, trigger := range []string{"manual", "scheduled"} {
		run.Trigger = trigger
		if _, err := runner.Run(context.Background(), run, inspection.Task{ScopeID: "scope-1", CreatedBy: "user-1"}, nil, nil); err == nil {
			t.Fatal("accepted empty report")
		}
	}
}

type aggregationEvidence struct{}

func (aggregationEvidence) InspectionEvidence(_ context.Context, _ string, refs []engine.EvidenceReference) ([]engine.EvidenceReference, error) {
	if len(refs) != 2 || refs[0].ExecutionID != "a" || refs[1].ExecutionID != "b" {
		return nil, errors.New("wrong batch references")
	}
	return refs, nil
}

func TestBatchEventSourceSurvivesReordering(t *testing.T) {
	a, b := inspection.TargetState{ResourceID: "a"}, inspection.TargetState{ResourceID: "b"}
	run := inspection.Run{TargetStates: []inspection.TargetState{a, b}}
	batch := func(s inspection.TargetState) inspection.ExecutionResult {
		return inspection.ExecutionResult{TargetStates: []inspection.TargetState{s}, Events: []inspection.EventInput{{Title: "容量不足", Level: "warning"}}}
	}
	first := mergeInspectionBatches(run, []inspection.ExecutionResult{batch(a), batch(b)})
	retry := mergeInspectionBatches(run, []inspection.ExecutionResult{batch(b), batch(a)})
	if first.Events[0] != retry.Events[1] || first.Events[0] == retry.Events[0] {
		t.Fatalf("events changed: %v %v", first.Events, retry.Events)
	}
}

func TestInspectionAggregate(t *testing.T) {
	stub := &inspectionEngineStub{}
	r := inspectionRunner{engine: stub, evidence: aggregationEvidence{}}
	run := inspection.Run{ID: "run", Attempt: 1}
	req := engine.Request{Instruction: "异常至少3台才通知", SkillID: "chosen"}
	batches := []inspection.ExecutionResult{}
	for _, id := range []string{"a", "b"} {
		ids := []string{"e" + id}
		batches = append(batches, inspection.ExecutionResult{ResultLevel: "normal", ExecutionIDs: []string{id}, Sources: []string{id}, ReportMarkdown: "本批异常2台", TargetStates: []inspection.TargetState{{ResourceID: id}}, TotalTokens: 5, VerifiedEvidenceIDs: ids, EvidenceIDs: ids, Facts: []string{"版本一致"}, Events: []inspection.EventInput{{Title: "更新", Level: "info"}}})
	}
	stub.summary = `{"level":"warning","notify":true,"notification_level":"notice","notification_content":"4台异常","reason":"达到3台","report_markdown":"共4台异常","events":[]}`
	out, err := r.aggregate(t.Context(), run, req, batches, nil)
	if err != nil || stub.calls != 1 || !stub.request.RestrictTools || stub.request.SkillID != "chosen" || strings.Count(stub.request.Messages[0].Content, "本批异常2台") != 2 || len(out.Facts) != 2 || len(out.Events) != 2 || out.Events[0].Title == out.Events[1].Title || out.TotalTokens != 20 || len(out.ExecutionIDs) != 3 || !out.NotificationRequested || out.NotificationContent != "4台异常" || out.NotificationLevel != "notice" || out.ResultLevel != "warning" {
		t.Fatalf("aggregate %+v %v", out, err)
	}
	batches[0].NotificationRequested = true
	stub.summary = `{"level":"critical","notify":false,"reason":"仅报告","report_markdown":"汇总","events":[]}`
	out, err = r.aggregate(t.Context(), run, req, batches, nil)
	if err != nil || out.Partial || out.ResultLevel != "critical" || out.NotificationRequested {
		t.Fatalf("silent %+v %v", out, err)
	}
	out, err = r.aggregate(t.Context(), run, req, batches, errors.New("missing batch"))
	if err == nil || !out.Partial || out.NotificationRequested || stub.calls != 2 {
		t.Fatalf("partial %+v %v", out, err)
	}
}

func TestInspectionSummaryChecksRetainedFindingsBeforeNotification(t *testing.T) {
	for _, tc := range []struct {
		name, level, summaryLevel string
		events                    []inspection.EventInput
		unchecked                 []string
	}{
		{name: "downgraded event", level: "critical", summaryLevel: "warning", events: []inspection.EventInput{{Title: "服务不可用", Level: "critical"}}},
		{name: "omitted unchecked item", level: "notice", summaryLevel: "normal", unchecked: []string{"缺少上一周期数据"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := &inspectionEngineStub{summary: strings.NewReplacer(`"level":"normal"`, `"level":"`+tc.summaryLevel+`"`, `"notify":false`, `"notify":true`).Replace(validReport)}
			runner := inspectionRunner{engine: stub, evidence: aggregationEvidence{}}
			batches := []inspection.ExecutionResult{
				{ExecutionIDs: []string{"a"}, VerifiedEvidenceIDs: []string{"ea"}, ReportMarkdown: "第一批", ResultLevel: tc.level, Events: tc.events, Unchecked: tc.unchecked},
				{ExecutionIDs: []string{"b"}, VerifiedEvidenceIDs: []string{"eb"}, ReportMarkdown: "第二批", ResultLevel: "normal"},
			}
			out, err := runner.aggregate(t.Context(), inspection.Run{ID: "run", Attempt: 1}, engine.Request{}, batches, nil)
			if err == nil || !out.Partial || out.NotificationRequested || out.ResultLevel != inspection.MaxResultLevel(tc.level, inspection.ResultWarning) || out.ReportMarkdown != "第一批\n\n---\n\n第二批" || len(out.Events) != len(tc.events) || len(out.Unchecked) != len(tc.unchecked) {
				t.Fatalf("inconsistent summary accepted or batch details lost: %+v, err=%v", out, err)
			}
			if stub.calls != 1 || !stub.request.RestrictTools || !strings.HasPrefix(stub.request.Instruction, inspectionSummarize) {
				t.Fatalf("unexpected aggregation calls=%d", stub.calls)
			}
		})
	}
}

func TestInspectionSchemaAllowsUncitedReportsAndEvents(t *testing.T) {
	var doc any
	if err := json.Unmarshal([]byte(inspectionSchema), &doc); err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	const path = "memory://inspection.json"
	if err := compiler.AddResource(path, doc); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile(path)
	if err != nil {
		t.Fatal(err)
	}
	warning := strings.NewReplacer(`"level":"normal"`, `"level":"warning"`, `"events":[]`, `"events":[{"statement":"空间不足","level":"warning"}],"facts":["可用空间不足 10%"]`, "运行正常", "空间不足", "无异常", "按要求静默").Replace(validReport)
	for _, raw := range []string{validReport, warning} {
		var report any
		if err = json.Unmarshal([]byte(raw), &report); err != nil {
			t.Fatal(err)
		}
		if err = schema.Validate(report); err != nil {
			t.Fatal(err)
		}
		out, err := decodeInspectionReport(raw)
		if err != nil || out.NotificationRequested || raw == warning && len(out.Events) != 1 {
			t.Fatalf("%+v %v", out, err)
		}
	}
}

func TestUncitedReportCannotReplaceTargetCoverage(t *testing.T) {
	runner := inspectionRunner{engine: &inspectionEngineStub{}}
	result, err := runner.executeInspectionBatch(t.Context(), engine.Request{ExecutionID: "batch", Context: engine.ContextRequest{ResourceIDs: []string{"resource-1", "resource-2"}}})
	if err == nil || !result.Partial || result.ResultLevel == "normal" {
		t.Fatalf("incomplete coverage accepted: %+v", result)
	}
}
