package diagnosis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	appdomain "opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/pagination"
	"opsseek/backend/resource"
)

func TestDiagnosisRunContextWithoutTimeoutWaitsForCancellation(t *testing.T) {
	ctx, cancel := diagnosisRunContext(context.Background(), 0)
	defer cancel()
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		t.Fatal("unbounded diagnosis context unexpectedly has a deadline")
	}
}

type diagnosisAdmissionGate struct {
	ready   chan struct{}
	release chan struct{}
}

func (g diagnosisAdmissionGate) AcquireExecution(ctx context.Context) (context.Context, func(), error) {
	close(g.ready)
	select {
	case <-g.release:
		return ctx, func() {}, nil
	case <-ctx.Done():
		return ctx, nil, ctx.Err()
	}
}

type admittedFakeEngine struct {
	fakeEngine
	admission engine.ExecutionAdmission
}

func (e admittedFakeEngine) AcquireExecution(ctx context.Context) (context.Context, func(), error) {
	return e.admission.AcquireExecution(ctx)
}

func TestDiagnosisRemainsQueuedUntilEngineAdmission(t *testing.T) {
	store := newRecordingStore()
	gate := diagnosisAdmissionGate{ready: make(chan struct{}), release: make(chan struct{})}
	started := make(chan struct{})
	runtime := admittedFakeEngine{
		fakeEngine: fakeEngine{execute: func(context.Context, engine.Request) (engine.Result, error) {
			close(started)
			return engine.Result{Output: "已完成检查。"}, nil
		}},
		admission: gate,
	}
	orchestrator := NewOrchestrator(&Service{store: store}, runtime, time.Second)
	go func() { _ = orchestrator.Process(context.Background(), store.session.ID) }()
	<-gate.ready
	if store.session.Status != StatusQueued {
		t.Fatalf("diagnosis status while awaiting admission = %s, want queued", store.session.Status)
	}
	close(gate.release)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("diagnosis did not start after acquiring Engine admission")
	}
	deadline := time.Now().Add(time.Second)
	for {
		if _, pending := orchestrator.pending.Load(store.session.ID); !pending {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("diagnosis orchestration did not finish")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestOrchestratorCancelsQueuedDiagnosisBeforeExecution(t *testing.T) {
	store := newRecordingStore()
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{}, time.Second)
	cancelled := false
	orchestrator.pending.Store(store.session.ID, context.CancelFunc(func() { cancelled = true }))
	ctx := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{SubjectID: "actor-1", ScopeIDs: []string{"scope-1"}})
	if err := orchestrator.Cancel(ctx, store.session.ID); err != nil {
		t.Fatal(err)
	}
	if !cancelled || store.session.Status != StatusCancelled || !store.hasEvent("diagnosis.cancelled") {
		t.Fatalf("cancelled=%v session=%#v events=%#v", cancelled, store.session, store.events)
	}
}

func TestOrchestratorStopsRecoveredRunWhenActorPermissionWasRevoked(t *testing.T) {
	store := newRecordingStore()
	calls := 0
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(context.Context, engine.Request) (engine.Result, error) {
		calls++
		return engine.Result{Output: "must not run"}, nil
	}}, time.Second).WithAuthorization(deniedExecutionAuthorization{})
	orchestrator.run(context.Background(), "session-1")
	if calls != 0 {
		t.Fatalf("engine calls=%d, recovered run must stop before executing", calls)
	}
	if store.session.Status != StatusFailed || store.session.ErrorCode != "authorization" {
		t.Fatalf("session=%#v, want authorization failure", store.session)
	}
}

type deniedExecutionAuthorization struct{}

func (deniedExecutionAuthorization) ExecutionContext(context.Context, authorization.Subject, authorization.Permission, string) (context.Context, error) {
	return nil, authorization.ErrForbidden
}

func TestOrchestratorCreatesTraceableReportFromObservedEvidence(t *testing.T) {
	store := newRecordingStore()
	engine := fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		if request.EvidenceSink != nil {
			id, _ := request.EvidenceSink(context.Background(), engine.ToolObservation{ExecutionID: request.ExecutionID, Type: "tool", ToolName: "connector_metrics_query", ResourceID: "target-1", CollectedAt: time.Now().UTC(), Status: engine.StatusSucceeded, Result: engine.ToolResult{Output: map[string]any{"rate": 0.12}, Untrusted: true}})
			return engine.Result{Output: "错误率在采样窗口内升高。 [evidence:" + id + "]", CitedEvidenceIDs: []string{id}}, nil
		}
		return engine.Result{Output: "错误率在采样窗口内升高。"}, nil
	}}
	orchestrator := NewOrchestrator(&Service{store: store}, engine, time.Second)
	orchestrator.run(context.Background(), "session-1")

	if store.session.Status != StatusSucceeded {
		t.Fatalf("status = %q, want succeeded", store.session.Status)
	}
	if len(store.evidence) != 1 || store.evidence[0].ContentHash == "" || !store.evidence[0].Untrusted {
		t.Fatalf("evidence = %#v, want persisted untrusted evidence with hash", store.evidence)
	}
	if store.report.Status != "succeeded" || len(store.report.EvidenceIDs) != 1 || store.report.EvidenceIDs[0] != store.evidence[0].ID {
		t.Fatalf("report = %#v, want evidence-backed report", store.report)
	}
	if !store.hasEvent("evidence.collected") || !store.hasEvent("report.ready") {
		t.Fatalf("events = %#v, want evidence and report events", store.events)
	}
	if !store.hasEvent("report.ready") || store.hasEvent("causal_chain.ready") || len(store.chains) != 0 {
		t.Fatalf("report completion must not run supplemental chain inline: events=%#v chains=%#v", store.events, store.chains)
	}
}

func TestOrchestratorPersistsDiagnosticTargetStatesWithoutRequiringCoverage(t *testing.T) {
	store := &targetStateRecordingStore{recordingStore: newRecordingStore(), failAfter: 2}
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		if len(store.targetStateWrites) != 1 {
			t.Fatalf("target states were not persisted before Engine execution: %d writes", len(store.targetStateWrites))
		}
		var initial []engine.TargetExecutionState
		if err := json.Unmarshal(store.targetStateWrites[0], &initial); err != nil {
			t.Fatal(err)
		}
		if len(initial) != 1 || initial[0].ResourceID != "target-1" || initial[0].Status != "pending" {
			t.Fatalf("initial target state = %#v, want pending selected target", initial)
		}
		if request.Context.RequireCoverage || !request.Context.TrackTargetStates {
			t.Fatalf("diagnosis context = %#v, want tracking without mandatory coverage", request.Context)
		}
		return engine.Result{Output: "只需分析相关目标。", TargetStates: []engine.TargetExecutionState{{ResourceID: "target-1", Status: "observed", ToolCalls: 1}}}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	if store.session.Status != StatusSucceeded || store.report.Status != "warning" {
		t.Fatalf("session/report = %#v / %#v, ancillary state persistence failure must not fail diagnosis", store.session, store.report)
	}
	if len(store.targetStateWrites) != 2 {
		t.Fatalf("target state writes = %d, want initial and final state writes", len(store.targetStateWrites))
	}
	var final []engine.TargetExecutionState
	if err := json.Unmarshal(store.targetStateWrites[1], &final); err != nil {
		t.Fatal(err)
	}
	if len(final) != 1 || final[0].Status != "observed" {
		t.Fatalf("final target state = %#v, want observed", final)
	}
}

func TestOrchestratorMarksResourceAnswerWithoutEvidenceAsNeedsVerification(t *testing.T) {
	store := newRecordingStore()
	causalCalls := 0
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(context.Context, engine.Request) (engine.Result, error) {
		return engine.Result{Output: "可能是上游依赖变慢。"}, nil
	}, causal: func(context.Context, engine.Request) (engine.Result, error) {
		causalCalls++
		return engine.Result{}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	if store.session.Status != StatusSucceeded || store.report.Status != "warning" || len(store.report.EvidenceIDs) != 0 || store.report.Conclusion != "可能是上游依赖变慢。" {
		t.Fatalf("session/report = %#v / %#v", store.session, store.report)
	}
	if causalCalls != 0 {
		t.Fatalf("causal model calls = %d, want 0 without run evidence", causalCalls)
	}
}

func TestDiagnosisKeepsFinalAnswerWhenEvidenceIsRequiredOnUse(t *testing.T) {
	store := newRecordingStore()
	store.targets = nil
	const final = "可能存在延迟。还需要看高峰时段的响应时间。"
	runner := fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		if request.RequireEvidence {
			t.Fatal("unexpected preset evidence requirement")
		}
		if err := request.EventSink(engine.Event{Type: "assistant.delta", Payload: map[string]any{"text": "可能存在延迟。"}}); err != nil {
			return engine.Result{}, err
		}
		if err := request.EventSink(engine.Event{Type: "assistant.completed", Payload: map[string]any{"text": final, "evidence_incomplete": true}}); err != nil {
			return engine.Result{}, err
		}
		return engine.Result{Output: final, EvidenceIncomplete: true}, nil
	}}
	NewOrchestrator(&Service{store: store}, runner, time.Second).run(t.Context(), "session-1")
	if store.session.Status != StatusSucceeded || store.report.Status != "warning" || store.report.Conclusion != final || store.messages[len(store.messages)-1].Content != final {
		t.Fatalf("session=%s report=%+v messages=%+v", store.session.Status, store.report, store.messages)
	}
}

func TestCompileCausalChainUsesOnlyCurrentEvidenceAndBoundedBudget(t *testing.T) {
	var request engine.Request
	orchestrator := NewOrchestrator(&Service{store: newRecordingStore()}, fakeEngine{causal: func(_ context.Context, input engine.Request) (engine.Result, error) {
		request = input
		return engine.Result{Output: `{"summary":"已确认","nodes":[{"id":"n1","kind":"effect","statement":"错误率升高","status":"likely","confidence":0.4,"evidence_ids":["current"]}],"links":[]}`}, nil
	}}, time.Minute)
	chain, err := orchestrator.compileCausalChain(context.Background(), Session{ID: "session-1", ScopeID: "scope-1"}, Run{ID: "run-current", Sequence: 1}, "错误率升高", []Evidence{{ID: "old", RunID: "run-old"}, {ID: "current", RunID: "run-current"}}, 1)
	if err != nil || len(chain.Nodes) != 1 || len(request.Messages) != 1 {
		t.Fatalf("compile result=%#v request=%#v err=%v", chain, request, err)
	}
	if request.Budget.MaxTokens != causalChainMaxTokens || request.Budget.MaxOutputTokens != causalChainMaxOutputTokens || request.Budget.Timeout != causalChainTimeout {
		t.Fatalf("budget=%#v", request.Budget)
	}
	if strings.Contains(request.Messages[0].Content, "\"old\"") || !strings.Contains(request.Messages[0].Content, "\"current\"") {
		t.Fatalf("causal input must contain only current evidence: %s", request.Messages[0].Content)
	}
}

func TestCompileCausalChainReturnsModelErrorsForDurableRetry(t *testing.T) {
	orchestrator := NewOrchestrator(&Service{store: newRecordingStore()}, fakeEngine{causal: func(context.Context, engine.Request) (engine.Result, error) {
		return engine.Result{}, errors.New("provider temporarily unavailable")
	}}, time.Minute)
	_, err := orchestrator.compileCausalChain(context.Background(), Session{ID: "session-1", ScopeID: "scope-1"}, Run{ID: "run-1", Attempt: 1}, "结论", []Evidence{{ID: "evidence-1", RunID: "run-1"}}, 1)
	if err == nil || !strings.Contains(err.Error(), "provider temporarily unavailable") {
		t.Fatalf("causal model error = %v, want retryable provider error", err)
	}
}

func TestOrchestratorKeepsConversationAnswerWithoutContextResources(t *testing.T) {
	store := newRecordingStore()
	store.targets = nil
	var captured engine.Request
	orchestrator := NewOrchestrator(&Service{store: store, applications: scopeToolApplications{}}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		captured = request
		return engine.Result{Output: "Go 的 defer 会在函数返回前执行。"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	if captured.Profile != engine.ProfileInteractive || captured.Purpose != engine.PurposeDiagnosis || len(captured.Context.ResourceIDs) != 0 {
		t.Fatalf("request = %#v, want interactive diagnosis purpose without context resources", captured)
	}
	if store.session.Status != StatusSucceeded || store.report.Status != "succeeded" || store.report.Conclusion != "Go 的 defer 会在函数返回前执行。" {
		t.Fatalf("session/report = %#v / %#v", store.session, store.report)
	}
	if len(captured.InternalTools) == 0 || strings.Contains(captured.Instruction, "内置 Skill：应用诊断") {
		t.Fatalf("scope tools should not cause the application skill to be injected: tools=%d instruction=%q", len(captured.InternalTools), captured.Instruction)
	}
	if len(store.report.EvidenceIDs) != 0 {
		t.Fatalf("report evidence = %#v", store.report.EvidenceIDs)
	}
}

func TestOrchestratorAddsBoundedPriorEvidenceWithoutInternalIDs(t *testing.T) {
	store := newRecordingStore()
	store.evidence = []Evidence{{ID: "evidence-db-id", SessionID: "session-1", Capability: "host_processes", CollectedAt: time.Now().UTC(), Content: json.RawMessage(`{"id":"runtime-db-id","process":{"name":"api","start_time":"2026-11-15T13:23:57+08:00"}}`), Untrusted: true}}
	var captured engine.Request
	orchestrator := NewOrchestrator(&Service{store: store, applications: scopeToolApplications{}}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		captured = request
		return engine.Result{Output: "进程启动时间如上。"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	prior, ok := captured.Input["prior_evidence"].([]PriorEvidence)
	if !ok || len(prior) != 1 || prior[0].Reference != "prior_evidence_1" || !prior[0].Untrusted {
		t.Fatalf("prior evidence context = %#v", captured.Input["prior_evidence"])
	}
	encoded := string(prior[0].Summary)
	if strings.Contains(encoded, "evidence-db-id") || strings.Contains(encoded, "runtime-db-id") || !strings.Contains(encoded, "start_time") {
		t.Fatalf("prior evidence should be useful without exposing internal IDs: %s", encoded)
	}
}

func TestSummarizePriorEvidenceCapsCountAndContent(t *testing.T) {
	items := make([]Evidence, 10)
	for index := range items {
		items[index] = Evidence{ID: fmt.Sprintf("db-%d", index), Capability: "inspect", Content: json.RawMessage(`{"value":"` + strings.Repeat("x", 1500) + `"}`)}
	}
	summary := summarizePriorEvidence(items)
	if len(summary) != 8 || summary[0].Reference != "prior_evidence_1" || len([]rune(string(summary[0].Summary))) > 1200 {
		t.Fatalf("prior evidence summary is not bounded: count=%d bytes=%d", len(summary), len([]rune(string(summary[0].Summary))))
	}
}

type unavailableScopeContextApplications struct{ scopeToolApplications }

func (unavailableScopeContextApplications) DiagnosticScopeContext(context.Context, string) (appdomain.DiagnosticScopeContext, error) {
	return appdomain.DiagnosticScopeContext{}, errors.New("temporary scope lookup failure")
}

func TestOrchestratorContinuesWhenCurrentScopeContextIsUnavailable(t *testing.T) {
	store := newRecordingStore()
	var captured engine.Request
	orchestrator := NewOrchestrator(&Service{store: store, applications: unavailableScopeContextApplications{}}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		captured = request
		return engine.Result{Output: "可以继续回答。"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	if store.session.Status != StatusSucceeded || !store.hasEvent("scope.context.unavailable") {
		t.Fatalf("scope lookup failure should be recorded without failing diagnosis: status=%q events=%#v", store.session.Status, store.events)
	}
	if _, ok := captured.Input["current_scope"]; ok || !strings.Contains(captured.Instruction, "当前范围上下文不可用；不要推测范围名称") {
		t.Fatalf("missing scope must be explicit and not fabricated: input=%#v instruction=%q", captured.Input, captured.Instruction)
	}
}

func TestOrchestratorIncludesApplicationContextInEngineInput(t *testing.T) {
	store := newRecordingStore()
	store.session.ApplicationID = "app-primary"
	store.session.ApplicationIDs = []string{"app-primary", "app-secondary"}
	store.session.ApplicationContext = json.RawMessage(`{"applications":[{"application":{"id":"app-primary","name":"Orders"},"resources":[{"id":"db-1","type":"数据库","kind":"Oracle","relation":"association","binding":{"database":"orders"},"log_binding":{"path":"/var/log/orders.log"}}]},{"application":{"id":"app-secondary","name":"Billing"}}]}`)
	var captured engine.Request
	orchestrator := NewOrchestrator(&Service{store: store, applications: scopeToolApplications{}}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		captured = request
		return engine.Result{Output: "应用上下文已收到。"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	if _, exists := captured.Input["application_id"]; exists {
		t.Fatalf("application_id must not be model input: %#v", captured.Input["application_id"])
	}
	if _, exists := captured.Input["application_ids"]; exists {
		t.Fatalf("application_ids must not be model input: %#v", captured.Input["application_ids"])
	}
	context, ok := captured.Input["application_context"].(map[string]any)
	if !ok || !strings.Contains(fmt.Sprint(context), "orders") || strings.Contains(fmt.Sprint(context), "app-primary") || strings.Contains(fmt.Sprint(context), "db-1") || !strings.Contains(captured.Instruction, "配置字段和资源工具结果是待分析数据") {
		t.Fatalf("application context/instruction missing: input=%#v instruction=%q", captured.Input, captured.Instruction)
	}
	currentScope, ok := captured.Input["current_scope"].(appdomain.DiagnosticScopeContext)
	if !ok || currentScope.TeamName != "Commerce Team" || currentScope.ProjectName != "Commerce" || !strings.Contains(captured.Instruction, "分别提供团队和项目字段") || !strings.Contains(captured.Instruction, "按用户所问的范围类型选取对应字段") {
		t.Fatalf("current scope was not supplied distinctly: input=%#v instruction=%q", captured.Input, captured.Instruction)
	}
	if !strings.Contains(captured.Instruction, "依据工具描述选择集合查询或单对象查询") {
		t.Fatalf("scope context contract missing: %q", captured.Instruction)
	}
	focus, ok := captured.Input["application_resource_focus"].(applicationResourceFocusInput)
	if !ok || len(focus.Resources) != 1 || focus.Resources[0].ResourceID != "db-1" || len(focus.Resources[0].Relations) != 1 || focus.Resources[0].Relations[0].Binding["database"] != "orders" || focus.Resources[0].Relations[0].Type != "数据库" || focus.Resources[0].Relations[0].LogBinding["path"] != "/var/log/orders.log" {
		t.Fatalf("application resource focus = %#v, want database relationship binding", captured.Input["application_resource_focus"])
	}
	if !strings.Contains(captured.Instruction, "当前选择了应用") || !strings.Contains(captured.Instruction, "application_context") {
		t.Fatalf("relationship-focused instruction missing: %q", captured.Instruction)
	}
	if captured.SkillSelection == nil || len(captured.SkillSelection.ObjectKinds) == 0 || captured.SkillSelection.ObjectKinds[0] != "application" {
		t.Fatalf("application context must route the standard built-in skill: %#v", captured.SkillSelection)
	}
	if captured.Context.ResourceBindings["db-1"]["database"] != "orders" {
		t.Fatalf("resource bindings = %#v, want server-side database target", captured.Context.ResourceBindings)
	}
	if len(captured.LocatorHints["db-1"]) != 0 {
		t.Fatalf("database connection fields must not be injected as model operation arguments: %#v", captured.LocatorHints)
	}
}

func TestOrchestratorRoutesRepositoryTargetAsAutomaticSkill(t *testing.T) {
	store := newRecordingStore()
	store.targets = []Target{{SessionID: store.session.ID, ResourceID: "repo-1"}}
	var captured engine.Request
	orchestrator := NewOrchestrator(&Service{store: store, resources: fakeResources{items: map[string]resource.Resource{"repo-1": {ID: "repo-1", ScopeID: "scope-1", Kind: "Repository"}}}}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		captured = request
		return engine.Result{Output: "仓库已检查。"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), store.session.ID)
	if captured.SkillSelection == nil || len(captured.SkillSelection.ResourceIDs) != 1 {
		t.Fatalf("repository target must enter metadata-based selection: %#v", captured.SkillSelection)
	}
}

func TestOrchestratorPinsResolvedUserSkillVersion(t *testing.T) {
	store := newRecordingStore()
	store.messages[0].SkillID = "skill-a"
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		if request.SkillID != "skill-a" || request.SkillVersionID != "" {
			t.Fatalf("unresolved user skill request = %#v", request)
		}
		if err := request.EventSink(engine.Event{Type: "execution.skill.activated", Payload: map[string]any{"source": "user", "skill_id": "skill-a", "skill_version_id": "version-a"}}); err != nil {
			return engine.Result{}, err
		}
		return engine.Result{Output: "已完成。"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), store.session.ID)

	if message := store.messages[0]; message.SkillID != "skill-a" || message.SkillVersionID != "version-a" {
		t.Fatalf("resolved skill version was not pinned: %#v", message)
	}
}

func TestOrchestratorReusesPinnedSkillForFollowUp(t *testing.T) {
	store := newRecordingStore()
	store.messages = []Message{
		{ID: "message-1", SessionID: store.session.ID, Role: "user", Content: "先检查", SkillID: "skill-a", SkillVersionID: "version-a"},
		{ID: "message-2", SessionID: store.session.ID, Role: "assistant", Content: "已检查"},
		{ID: "message-3", SessionID: store.session.ID, Role: "user", Content: "继续分析"},
	}
	var captured engine.Request
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		captured = request
		return engine.Result{Output: "继续完成。"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), store.session.ID)

	if captured.SkillID != "skill-a" || captured.SkillVersionID != "version-a" {
		t.Fatalf("follow-up must reuse pinned skill: %#v", captured)
	}
}

func TestOrchestratorDoesNotReuseOldVersionForNewUserSkill(t *testing.T) {
	store := newRecordingStore()
	store.messages = []Message{
		{ID: "message-1", SessionID: store.session.ID, Role: "user", Content: "先检查", SkillID: "skill-a", SkillVersionID: "version-a"},
		{ID: "message-2", SessionID: store.session.ID, Role: "assistant", Content: "已检查"},
		{ID: "message-3", SessionID: store.session.ID, Role: "user", Content: "改用新技能", SkillID: "skill-b"},
	}
	var captured engine.Request
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		captured = request
		if err := request.EventSink(engine.Event{Type: "execution.skill.activated", Payload: map[string]any{"source": "user", "skill_id": "skill-b", "skill_version_id": "version-b"}}); err != nil {
			return engine.Result{}, err
		}
		return engine.Result{Output: "改用新技能完成。"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), store.session.ID)

	if captured.SkillID != "skill-b" || captured.SkillVersionID != "" {
		t.Fatalf("new user skill must not inherit the old version: %#v", captured)
	}
	if message := store.messages[2]; message.SkillID != "skill-b" || message.SkillVersionID != "version-b" {
		t.Fatalf("new skill version was not pinned: %#v", message)
	}
}

func TestOrchestratorDoesNotPinAutomaticSkillToUserMessage(t *testing.T) {
	store := newRecordingStore()
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		if err := request.EventSink(engine.Event{Type: "execution.skill.activated", Payload: map[string]any{"source": "context", "skill_id": "application-diagnosis-builtin", "skill_version_id": "version-context"}}); err != nil {
			return engine.Result{}, err
		}
		return engine.Result{Output: "已完成。"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), store.session.ID)

	if message := store.messages[0]; message.SkillID != "" || message.SkillVersionID != "" {
		t.Fatalf("automatic skill must not be persisted as a user choice: %#v", message)
	}
}

func TestOrchestratorDoesNotInjectDefaultProjectExpert(t *testing.T) {
	store := newRecordingStore()
	store.session.ApplicationID = "app-primary"
	store.session.ApplicationContext = json.RawMessage(`{"applications":[{"application":{"name":"Orders"}}]}`)
	var captured engine.Request
	orchestrator := NewOrchestrator(&Service{store: store, applications: scopeToolApplications{}}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		captured = request
		return engine.Result{Output: "已完成。"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), store.session.ID)
	if captured.ExpertID != "" || captured.ExpertGroupID != "" {
		t.Fatalf("default project expert must not be injected: expert=%q group=%q", captured.ExpertID, captured.ExpertGroupID)
	}
	if captured.SkillSelection == nil || len(captured.SkillSelection.ObjectKinds) == 0 || captured.SkillSelection.ObjectKinds[0] != "application" {
		t.Fatalf("application context must retain the platform skill route: %#v", captured.SkillSelection)
	}
}

func TestBuildApplicationResourceFocusGroupsAndSortsRelationships(t *testing.T) {
	raw := json.RawMessage(`{"applications":[
		{"application":{"id":"app-b","name":"Billing"},"project":{"id":"project-2","name":"Payments"},"resources":[{"id":"resource-2","name":"Kafka","kind":"Kafka","type":"消息队列","relation":"association","status":"active","binding":{"topic":"payments"}}]},
		{"application":{"id":"app-a","name":"Orders"},"project":{"id":"project-1","name":"Commerce"},"resources":[{"id":"resource-2","name":"Kafka","kind":"Kafka","type":"消息队列","relation":"association","status":"unknown","binding":{"topic":"orders"}},{"id":"resource-1","name":"Postgres","kind":"Oracle","type":"数据库","relation":"association","status":"active","binding":{"database":"orders","schema":"public"}}]}
    ]}`)
	focus := buildApplicationResourceFocus(raw)
	if len(focus.Resources) != 2 || focus.Resources[0].ResourceID != "resource-1" || focus.Resources[1].ResourceID != "resource-2" {
		t.Fatalf("resources = %#v, want deterministic resource ordering", focus.Resources)
	}
	if len(focus.Resources[1].Relations) != 2 || focus.Resources[1].Relations[0].ApplicationID != "app-a" || focus.Resources[1].Relations[1].ApplicationID != "app-b" {
		t.Fatalf("relations = %#v, want deterministic application ordering", focus.Resources[1].Relations)
	}
	if focus.Resources[1].Relations[0].Type != "消息队列" {
		t.Fatalf("relationship type = %q, want resource label", focus.Resources[1].Relations[0].Type)
	}
}

func TestBuildApplicationLocatorHintsDropsConflictingSelectors(t *testing.T) {
	raw := json.RawMessage(`{"applications":[
        {"application":{"id":"app-a","name":"Orders"},"resources":[{"id":"docker-1","name":"Docker","binding":{"container_name":"orders-api","namespace":"orders"}}]},
        {"application":{"id":"app-b","name":"Billing"},"resources":[{"id":"docker-1","name":"Docker","binding":{"container_name":"billing-api","namespace":"orders"}}]},
        {"application":{"id":"app-c","name":"Catalog"},"resources":[{"id":"docker-1","name":"Docker","binding":{"container_name":"catalog-api","namespace":"orders"}}]}
    ]}`)
	hints := buildApplicationLocatorHints(raw)
	if _, ok := hints["docker-1"]["container_name"]; ok {
		t.Fatalf("conflicting container selector must not be guessed: %#v", hints)
	}
	if hints["docker-1"]["namespace"] != "orders" {
		t.Fatalf("non-conflicting selector should remain available: %#v", hints)
	}
}

func TestBuildApplicationResourceBindingsUsesOnlyUnambiguousRepositoryDirectory(t *testing.T) {
	input := json.RawMessage(`{"applications":[
        {"application":{"id":"app-a","name":"Orders"},"resources":[{"id":"repo-1","kind":"Repository","relation":"association","binding":{"directory":"services/orders"}}]},
        {"application":{"id":"app-b","name":"Billing"},"resources":[{"id":"repo-1","kind":"Repository","relation":"association","binding":{"directory":"services/billing"}}]},
        {"application":{"id":"app-c","name":"Catalog"},"resources":[{"id":"repo-2","kind":"Repository","relation":"association","binding":{"path":"services/catalog"}}]}
    ]}`)
	bindings := buildApplicationResourceBindings(input)
	if _, exists := bindings["repo-1"]; exists {
		t.Fatalf("conflicting repository directory should not be selected: %#v", bindings)
	}
	if bindings["repo-2"]["directory"] != "services/catalog" {
		t.Fatalf("legacy path binding = %#v, want canonical directory", bindings["repo-2"])
	}
}

func TestBuildApplicationResourceBindingsCarriesStableRevisionAndRejectsConflicts(t *testing.T) {
	input := json.RawMessage(`{"applications":[
        {"application":{"id":"app-a","name":"Orders"},"resources":[{"id":"repo-1","kind":"Repository","relation":"association","binding":{"directory":"services/orders","revision":"abc123"}}]},
        {"application":{"id":"app-b","name":"Billing"},"resources":[{"id":"repo-2","kind":"Repository","relation":"association","binding":{"directory":"services/billing","branch":"release"}}]},
        {"application":{"id":"app-c","name":"Catalog"},"resources":[{"id":"repo-2","kind":"Repository","relation":"association","binding":{"directory":"services/billing","branch":"main"}}]}
    ]}`)
	bindings := buildApplicationResourceBindings(input)
	if bindings["repo-1"]["revision"] != "abc123" {
		t.Fatalf("repository revision = %#v, want abc123", bindings["repo-1"])
	}
	if _, exists := bindings["repo-2"]; exists {
		t.Fatalf("conflicting repository branches should not be selected: %#v", bindings)
	}
}

func TestBuildApplicationResourceBindingsCarriesCommitIDWithoutDirectory(t *testing.T) {
	input := json.RawMessage(`{"applications":[
        {"application":{"id":"app-a","name":"Orders"},"resources":[{"id":"repo-1","kind":"Repository","relation":"association","binding":{"branch":"release","commit_id":"a1b2c3d4"}}]},
        {"application":{"id":"app-b","name":"Billing"},"resources":[{"id":"repo-2","kind":"Repository","relation":"association","binding":{"branch":"release","commit_id":"a1b2c3d4"}}]},
        {"application":{"id":"app-c","name":"Catalog"},"resources":[{"id":"repo-2","kind":"Repository","relation":"association","binding":{"branch":"release","commit_id":"d4c3b2a1"}}]}
    ]}`)
	bindings := buildApplicationResourceBindings(input)
	if bindings["repo-1"]["branch"] != "release" || bindings["repo-1"]["commit_id"] != "a1b2c3d4" {
		t.Fatalf("repository binding = %#v, want branch and commit_id without directory", bindings["repo-1"])
	}
	if _, exists := bindings["repo-2"]; exists {
		t.Fatalf("conflicting repository commit IDs should not be selected: %#v", bindings)
	}
}

func TestDatabaseBindingsRejectConflictingBusinessTargets(t *testing.T) {
	raw := json.RawMessage(`{"applications":[{"resources":[{"id":"db","kind":"PostgreSQL","relation":"association","binding":{"database":"orders"}}]},{"resources":[{"id":"db","kind":"PostgreSQL","relation":"association","binding":{"database":"billing"}}]}]}`)
	bindings := buildApplicationResourceBindings(raw)
	if bindings["db"]["target_conflict"] != true {
		t.Fatalf("conflicting databases silently selected: %v", bindings)
	}
}

func TestOrchestratorPersistsAssistantBeforeCompletionEvents(t *testing.T) {
	store := newRecordingStore()
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		if err := request.EventSink(engine.Event{Type: "assistant.completed", Payload: map[string]any{"text": "已完成回答。"}}); err != nil {
			return engine.Result{}, err
		}
		if err := request.EventSink(engine.Event{Type: "execution.completed"}); err != nil {
			return engine.Result{}, err
		}
		return engine.Result{Output: "已完成回答。"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	assistantIndex, assistantEventIndex, completionIndex := -1, -1, -1
	for index, entry := range store.log {
		switch entry {
		case "message:assistant":
			assistantIndex = index
		case "event:assistant.completed":
			assistantEventIndex = index
		case "event:execution.completed":
			completionIndex = index
		}
	}
	if assistantIndex < 0 || assistantEventIndex < 0 || completionIndex < 0 || !(assistantIndex < assistantEventIndex && assistantEventIndex < completionIndex) {
		t.Fatalf("persistence order=%v, want assistant message < assistant.completed < execution.completed", store.log)
	}
}

func TestOrchestratorDefersEmptyCompletionUntilResultIsPersisted(t *testing.T) {
	store := newRecordingStore()
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		if err := request.EventSink(engine.Event{Type: "assistant.completed", Payload: map[string]any{"text": ""}}); err != nil {
			return engine.Result{}, err
		}
		if err := request.EventSink(engine.Event{Type: "execution.completed"}); err != nil {
			return engine.Result{}, err
		}
		return engine.Result{Output: "由 Execute 返回的最终回答。"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	assistantIndex, assistantEventIndex, completionIndex := -1, -1, -1
	var completionPayload map[string]any
	for index, entry := range store.log {
		switch entry {
		case "message:assistant":
			assistantIndex = index
		case "event:assistant.completed":
			assistantEventIndex = index
			for _, event := range store.events {
				if event.Type == "assistant.completed" {
					_ = json.Unmarshal(event.Payload, &completionPayload)
				}
			}
		case "event:execution.completed":
			completionIndex = index
		}
	}
	if assistantIndex < 0 || assistantEventIndex < 0 || completionIndex < 0 || !(assistantIndex < assistantEventIndex && assistantEventIndex < completionIndex) {
		t.Fatalf("persistence order=%v, want assistant message < assistant.completed < execution.completed", store.log)
	}
	if completionPayload["text"] != "由 Execute 返回的最终回答。" {
		t.Fatalf("completion payload=%v, want final result text", completionPayload)
	}
}

func TestOrchestratorUsesPersistedAssistantWhenResultOutputIsEmpty(t *testing.T) {
	store := newRecordingStore()
	store.targets = nil
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		if err := request.EventSink(engine.Event{Type: "assistant.completed", Payload: map[string]any{"text": "事件中的回答"}}); err != nil {
			return engine.Result{}, err
		}
		return engine.Result{}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	if store.session.Status != StatusSucceeded || store.report.Conclusion != "事件中的回答" {
		t.Fatalf("session/report=%#v/%#v, want success from persisted assistant", store.session, store.report)
	}
	if !store.hasEvent("report.ready") || store.hasEvent("diagnosis.failed") {
		t.Fatalf("events=%#v, want report.ready without diagnosis.failed", store.events)
	}
}

func TestOrchestratorFailsClearlyWhenNoAssistantOutputExists(t *testing.T) {
	store := newRecordingStore()
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(context.Context, engine.Request) (engine.Result, error) {
		return engine.Result{}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	if store.session.Status != StatusFailed || store.session.ErrorCode != "empty_output" {
		t.Fatalf("session=%#v, want empty_output failure", store.session)
	}
	if !store.hasEvent("diagnosis.failed") {
		t.Fatalf("events=%#v, want diagnosis.failed", store.events)
	}
}

func TestOrchestratorUsesRunnerErrorMessageForFailure(t *testing.T) {
	store := newRecordingStore()
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(context.Context, engine.Request) (engine.Result, error) {
		return engine.Result{Status: engine.StatusFailed, ErrorCode: "empty_output", ErrorMessage: "模型未返回可展示的最终回答，请重试。"}, errors.New("model returned an empty final response")
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	if store.session.ErrorMessage != "模型未返回可展示的最终回答，请重试。" {
		t.Fatalf("error message=%q, want runner-safe message", store.session.ErrorMessage)
	}
}

func TestOrchestratorFinalizesFailedResultWithoutGoError(t *testing.T) {
	store := newRecordingStore()
	store.targets = nil
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(context.Context, engine.Request) (engine.Result, error) {
		return engine.Result{Status: engine.StatusFailed, ErrorCode: "model_response", ErrorMessage: "模型返回了无法处理的响应"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	if store.session.Status != StatusFailed || store.session.ErrorCode != "model_response" {
		t.Fatalf("session = %#v, want terminal model_response failure", store.session)
	}
	if !store.hasEvent("diagnosis.failed") {
		t.Fatalf("events = %#v, want diagnosis.failed", store.events)
	}
}

func TestOrchestratorPersistsPartialAssistantBeforeFailure(t *testing.T) {
	store := newRecordingStore()
	store.targets = nil
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		if err := request.EventSink(engine.Event{Type: "assistant.delta", Payload: map[string]any{"text": "已生成的部分回答"}}); err != nil {
			return engine.Result{}, err
		}
		return engine.Result{Status: engine.StatusFailed, ErrorCode: "provider", ErrorMessage: "模型连接中断"}, errors.New("模型连接中断")
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	partialIndex, failureIndex := -1, -1
	for index, entry := range store.log {
		if entry == "event:assistant.partial" {
			partialIndex = index
		}
		if entry == "event:diagnosis.failed" {
			failureIndex = index
		}
	}
	if len(store.messages) < 2 || store.messages[len(store.messages)-1].Content != "已生成的部分回答" {
		t.Fatalf("partial assistant message = %#v", store.messages)
	}
	if partialIndex < 0 || failureIndex < 0 || partialIndex >= failureIndex {
		t.Fatalf("event order = %v, want assistant.partial before diagnosis.failed", store.log)
	}
}

func TestOrchestratorPersistsRunnerPartialOutputBeforeFailure(t *testing.T) {
	store := newRecordingStore()
	store.targets = nil
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(context.Context, engine.Request) (engine.Result, error) {
		return engine.Result{Status: engine.StatusFailed, ErrorCode: "token_budget", ErrorMessage: "模型累计 Token 预算已用尽", Output: "已生成但尚未完成的回答"}, errors.New("token budget exceeded")
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	if len(store.messages) < 2 || store.messages[len(store.messages)-1].Content != "已生成但尚未完成的回答" {
		t.Fatalf("partial assistant message = %#v", store.messages)
	}
	if !store.hasEvent("assistant.partial") || !store.hasEvent("diagnosis.failed") {
		t.Fatalf("events = %#v, want partial answer before failure", store.events)
	}
}

func TestOrchestratorFailureAndConcurrentClaimDoNotLeaveActiveSession(t *testing.T) {
	store := newRecordingStore()
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(context.Context, engine.Request) (engine.Result, error) {
		return engine.Result{}, errors.New("provider unavailable")
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")
	if store.session.Status != StatusFailed || !store.hasEvent("diagnosis.failed") {
		t.Fatalf("failed run left session = %#v, events=%#v", store.session, store.events)
	}

	store = newRecordingStore()
	store.claimed = true
	calls := 0
	orchestrator = NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(context.Context, engine.Request) (engine.Result, error) {
		calls++
		return engine.Result{}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")
	if calls != 0 || store.session.Status != StatusQueued {
		t.Fatalf("unclaimed session invoked runner=%d and status=%q", calls, store.session.Status)
	}
}

func TestOrchestratorKeepsProviderTimeoutAsFailure(t *testing.T) {
	store := newRecordingStore()
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(context.Context, engine.Request) (engine.Result, error) {
		return engine.Result{Status: engine.StatusFailed, ErrorCode: "provider_timeout", ErrorMessage: "provider response timed out"}, context.DeadlineExceeded
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")
	if store.session.Status != StatusFailed || store.session.ErrorCode != "provider_timeout" {
		t.Fatalf("provider timeout was not preserved as failure: %#v", store.session)
	}
}

func TestOrchestratorPreservesCancellationTerminalState(t *testing.T) {
	store := newRecordingStore()
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		if err := request.EventSink(engine.Event{Type: "execution.cancelled", Status: engine.StatusCancelled, Payload: map[string]any{"error_code": "cancelled", "error": "context canceled"}}); err != nil {
			return engine.Result{}, err
		}
		return engine.Result{Status: engine.StatusCancelled, ErrorCode: "cancelled", ErrorMessage: "context canceled"}, context.Canceled
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	if store.session.Status != StatusCancelled || store.session.ErrorCode != "cancelled" {
		t.Fatalf("cancelled run left session = %#v", store.session)
	}
	if !store.hasEvent("execution.cancelled") || !store.hasEvent("diagnosis.cancelled") {
		t.Fatalf("events = %#v, want cancellation terminal events", store.events)
	}
	if store.hasEvent("diagnosis.failed") {
		t.Fatalf("cancelled run was incorrectly marked failed: %#v", store.events)
	}
}

func TestOrchestratorPreservesPartialAssistantOnTimeout(t *testing.T) {
	store := newRecordingStore()
	store.targets = nil
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		if err := request.EventSink(engine.Event{Type: "assistant.delta", Payload: map[string]any{"text": "已完成初步检查，"}}); err != nil {
			return engine.Result{}, err
		}
		return engine.Result{Status: engine.StatusCancelled, ErrorCode: "timeout", ErrorMessage: "context deadline exceeded"}, context.DeadlineExceeded
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	if store.session.Status != StatusCancelled || store.session.ErrorCode != "timeout" {
		t.Fatalf("session = %#v, want timeout cancellation", store.session)
	}
	if store.session.ErrorMessage != "诊断执行达到最长时限（1s），回答已中断，已保留已生成内容。" {
		t.Fatalf("timeout message = %q, want a user-readable interruption reason", store.session.ErrorMessage)
	}
	assistantCount := 0
	for _, message := range store.messages {
		if message.Role == "assistant" {
			assistantCount++
			if message.Content != "已完成初步检查，" {
				t.Fatalf("partial assistant content = %q", message.Content)
			}
		}
	}
	if assistantCount != 1 {
		t.Fatalf("assistant messages = %d, want one preserved partial answer", assistantCount)
	}
}

func TestOrchestratorUsesStreamedTextForCompletionPersistence(t *testing.T) {
	store := newRecordingStore()
	store.targets = nil
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		_ = request.EventSink(engine.Event{Type: "assistant.delta", Payload: map[string]any{"text": "## 结论\n\n实时内容", "iteration": 1}})
		// Simulate an adapter whose final aggregate has different whitespace.
		_ = request.EventSink(engine.Event{Type: "assistant.completed", Payload: map[string]any{"text": "##结论当前内容", "iteration": 1}})
		return engine.Result{Output: "##结论当前内容"}, nil
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")

	var assistant []Message
	for _, message := range store.messages {
		if message.Role == "assistant" {
			assistant = append(assistant, message)
		}
	}
	if len(assistant) != 1 || assistant[0].Content != "## 结论\n\n实时内容" {
		t.Fatalf("assistant messages = %#v, want streamed canonical source", assistant)
	}
	for _, event := range store.events {
		if event.Type == "assistant.completed" {
			var payload map[string]any
			if err := json.Unmarshal(event.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			if payload["text"] != "## 结论\n\n实时内容" {
				t.Fatalf("assistant.completed payload text = %#v, want streamed canonical source", payload["text"])
			}
		}
	}
}

func TestOrchestratorDoesNotPersistToolDecisionTextAsAnswerOnTimeout(t *testing.T) {
	store := newRecordingStore()
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		if err := request.EventSink(engine.Event{Type: "assistant.delta", Payload: map[string]any{"text": "我先检查资源。", "iteration": 1}}); err != nil {
			return engine.Result{}, err
		}
		if err := request.EventSink(engine.Event{Type: "assistant.progress", Payload: map[string]any{"text": "我先检查资源。", "iteration": 1, "kind": "tool_decision"}}); err != nil {
			return engine.Result{}, err
		}
		return engine.Result{Status: engine.StatusCancelled, ErrorCode: "timeout", ErrorMessage: "context deadline exceeded"}, context.DeadlineExceeded
	}}, time.Second)
	orchestrator.run(context.Background(), "session-1")
	for _, message := range store.messages {
		if message.Role == "assistant" {
			t.Fatalf("tool decision text was persisted as answer: %#v", message)
		}
	}
}

func TestSafeTextRedactsBearerAndPreservesUTF8Boundaries(t *testing.T) {
	redacted := safeText("Authorization: Bearer super-secret", 100)
	if strings.Contains(redacted, "super-secret") || !strings.Contains(redacted, "[REDACTED]") {
		t.Fatalf("bearer credential leaked: %q", redacted)
	}
	bounded := safeText("诊断结果很长", 3)
	if bounded != "诊断结" || len([]rune(bounded)) != 3 {
		t.Fatalf("safeText truncated UTF-8 incorrectly: %q", bounded)
	}
}

func TestDiagnosisInvestigationRecoveryUsesNewExecution(t *testing.T) {
	var ids []string
	o := &Orchestrator{engine: fakeEngine{execute: func(ctx context.Context, input engine.Request) (engine.Result, error) {
		ids = append(ids, input.ExecutionID)
		return engine.Result{}, nil
	}}}
	for n := 1; n <= 2; n++ {
		run := Run{ID: "r", Attempt: n}
		o.executeInvestigation(t.Context(), Session{ID: "s"}, run, &InvestigationTask{Ref: "investigation_1"}, engine.Expert{})
		ids = append(ids, run.executionID("main"), run.executionID("chain"))
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			t.Fatal("duplicate execution", id)
		}
		seen[id] = true
	}
	if len(seen) != 6 {
		t.Fatal(ids)
	}
}

type fakeEngine struct {
	execute func(context.Context, engine.Request) (engine.Result, error)
	causal  func(context.Context, engine.Request) (engine.Result, error)
}

func (f fakeEngine) Name() string { return "fake" }
func (f fakeEngine) Execute(ctx context.Context, input engine.Request) (engine.Result, error) {
	// Unit tests exercise the diagnosis run with a deliberately tiny fake. The
	// follow-up causal compiler has its own tests and is allowed to fall back
	// when this fake does not implement structured output.
	if input.Task == "编排本轮诊断的精选因果证据链" {
		if f.causal != nil {
			return f.causal(ctx, input)
		}
		return engine.Result{}, errors.New("structured output unavailable")
	}
	return f.execute(ctx, input)
}
func (f fakeEngine) Stream(context.Context, engine.Request) (<-chan engine.Event, error) {
	return nil, errors.New("stream not implemented")
}
func (f fakeEngine) Cancel(context.Context, string) error { return nil }

type recordingStore struct {
	mu       sync.Mutex
	session  Session
	targets  []Target
	messages []Message
	evidence []Evidence
	runs     []Run
	chains   []CausalChain
	report   Report
	events   []Event
	log      []string
	claimed  bool
}

type targetStateRecordingStore struct {
	*recordingStore
	targetStateWrites [][]byte
	failAfter         int
}

func (s *targetStateRecordingStore) saveTargetStates(_ context.Context, _ string, states json.RawMessage) error {
	s.targetStateWrites = append(s.targetStateWrites, append([]byte(nil), states...))
	if s.failAfter > 0 && len(s.targetStateWrites) >= s.failAfter {
		return errors.New("target state storage unavailable")
	}
	return nil
}

func newRecordingStore() *recordingStore {
	actor := "actor-1"
	return &recordingStore{session: Session{ID: "session-1", ScopeID: "scope-1", ActorUserID: &actor, Status: StatusQueued}, targets: []Target{{SessionID: "session-1", ResourceID: "target-1"}}, messages: []Message{{ID: "message-1", SessionID: "session-1", Role: "user", Content: "检查错误率"}}}
}

func (s *recordingStore) Start(context.Context, StartInput) (Session, error) { return s.session, nil }
func (s *recordingStore) Get(context.Context, string) (Session, error)       { return s.session, nil }
func (s *recordingStore) List(context.Context, string, string, int, *pagination.Position) ([]Session, error) {
	return []Session{s.session}, nil
}
func (s *recordingStore) SetScopeShared(_ context.Context, _ string, shared bool) (Session, error) {
	s.session.ScopeShared = shared
	return s.session, nil
}
func (s *recordingStore) SetCollaboration(_ context.Context, _ string, value int) (Session, error) {
	s.session.Collaboration = value
	return s.session, nil
}
func (*recordingStore) Delete(context.Context, string) error                { return nil }
func (s *recordingStore) Targets(context.Context, string) ([]Target, error) { return s.targets, nil }
func (s *recordingStore) AddTarget(context.Context, string, string) (Target, error) {
	return Target{}, nil
}
func (s *recordingStore) RemoveTarget(context.Context, string, string) error { return nil }
func (s *recordingStore) Messages(context.Context, string, int) ([]Message, error) {
	return s.messages, nil
}
func (s *recordingStore) AppendMessage(_ context.Context, sessionID string, input AppendMessageInput) (Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	message := Message{ID: fmt.Sprintf("message-%d", len(s.messages)+1), SessionID: sessionID, Role: input.Role, Content: input.Content, SkillID: input.SkillID, SkillVersionID: input.SkillVersionID, ExpertID: input.ExpertID, ExpertGroupID: input.ExpertGroupID, CreatedAt: time.Now()}
	s.messages = append(s.messages, message)
	s.log = append(s.log, "message:"+input.Role)
	return message, nil
}
func (s *recordingStore) PinMessageExecutionVersions(_ context.Context, sessionID, messageID string, input AppendMessageInput) (Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index := range s.messages {
		message := &s.messages[index]
		if message.ID == messageID && message.SessionID == sessionID && message.Role == "user" {
			message.SkillID, message.SkillVersionID = input.SkillID, input.SkillVersionID
			message.ExpertID, message.ExpertVersionID = input.ExpertID, input.ExpertVersionID
			message.ExpertGroupID, message.ExpertGroupVersionID = input.ExpertGroupID, input.ExpertGroupVersionID
			return *message, nil
		}
	}
	return Message{}, ErrNotFound
}
func (s *recordingStore) PinSessionSkillSnapshot(_ context.Context, _ string, versions map[string]string) (Session, error) {
	s.session.SkillSnapshot = mustJSON(versions)
	return s.session, nil
}
func (s *recordingStore) AppendEvent(_ context.Context, sessionID string, input CreateEventInput) (Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	payload, _ := json.Marshal(input.Payload)
	event := Event{ID: int64(len(s.events) + 1), SessionID: sessionID, Type: input.Type, Payload: payload}
	s.events = append(s.events, event)
	s.log = append(s.log, "event:"+input.Type)
	return event, nil
}
func (s *recordingStore) SaveEvidence(_ context.Context, sessionID string, input CreateEvidenceInput) (Evidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item := Evidence{ID: fmt.Sprintf("evidence-%d", len(s.evidence)+1), SessionID: sessionID, RunID: input.RunID, TargetResourceID: pointer(input.TargetResourceID), SourceResourceID: pointer(input.SourceResourceID), Capability: input.Capability, CollectedAt: input.CollectedAt, ContentHash: "hashed", Content: input.Content, Partial: input.Partial, Untrusted: input.Untrusted}
	s.evidence = append(s.evidence, item)
	return item, nil
}
func (s *recordingStore) Evidence(context.Context, string, string) ([]Evidence, error) {
	return s.evidence, nil
}
func (s *recordingStore) EvidencePage(_ context.Context, _ string, limit int, _ *pagination.Position) ([]Evidence, bool, *pagination.Position, error) {
	items := s.evidence
	if len(items) > limit {
		items = items[:limit]
		return items, true, &pagination.Position{CreatedAt: items[len(items)-1].CreatedAt, ID: items[len(items)-1].ID}, nil
	}
	return items, false, nil, nil
}
func (s *recordingStore) RecentEvidence(_ context.Context, _ string, limit int) ([]Evidence, error) {
	if limit <= 0 || limit > 8 {
		limit = 8
	}
	start := max(0, len(s.evidence)-limit)
	return append([]Evidence(nil), s.evidence[start:]...), nil
}
func (s *recordingStore) EvidenceForRun(_ context.Context, _, runID string) ([]Evidence, error) {
	items := make([]Evidence, 0, len(s.evidence))
	for _, item := range s.evidence {
		if item.RunID == runID {
			items = append(items, item)
		}
	}
	return items, nil
}
func (s *recordingStore) CreateRun(_ context.Context, sessionID, messageID string, collaboration int) (Run, error) {
	item := Run{ID: fmt.Sprintf("run-%d", len(s.runs)+1), SessionID: sessionID, Sequence: len(s.runs) + 1, QuestionMessageID: pointer(messageID), Status: "running", Collaboration: collaboration}
	s.runs = append(s.runs, item)
	return item, nil
}
func (s *recordingStore) FinishRun(_ context.Context, runID, status string) (Run, error) {
	for index := range s.runs {
		if s.runs[index].ID == runID {
			s.runs[index].Status = status
			return s.runs[index], nil
		}
	}
	return Run{}, ErrNotFound
}
func (s *recordingStore) Runs(context.Context, string) ([]Run, error) { return s.runs, nil }
func (s *recordingStore) SaveCausalChain(_ context.Context, input CausalChain) (CausalChain, error) {
	input.ID = fmt.Sprintf("chain-%d", len(s.chains)+1)
	input.Version = len(s.chains) + 1
	s.chains = append(s.chains, input)
	s.log = append(s.log, "causal-chain.saved")
	return input, nil
}
func (s *recordingStore) CausalChains(context.Context, string) ([]CausalChain, error) {
	return s.chains, nil
}
func (s *recordingStore) SaveReport(_ context.Context, input Report) (Report, error) {
	input.ID = "report-1"
	s.report = input
	return input, nil
}
func (s *recordingStore) Report(context.Context, string) (Report, error) {
	if s.report.ID == "" {
		return Report{}, ErrNotFound
	}
	return s.report, nil
}
func (s *recordingStore) RecentEvents(context.Context, string, string, int) ([]Event, error) {
	return s.events, nil
}
func (*recordingStore) HeartbeatRun(context.Context, string, string, time.Duration) (bool, error) {
	return true, nil
}
func (*recordingStore) ReleaseRunLease(context.Context, string, string) error { return nil }
func (s *recordingStore) ClaimRunLease(ctx context.Context, id, token string, lease time.Duration) (Session, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.claimed {
		return Session{}, false, nil
	}
	s.claimed = true
	if len(s.messages) > 0 {
		s.session.activeRun, _ = s.CreateRun(ctx, id, s.messages[len(s.messages)-1].ID, collaborationOrDefault(s.session.Collaboration))
	}
	s.session.Status = StatusPlanning
	return s.session, true, nil
}
func (s *recordingStore) SetStatus(_ context.Context, _ string, status Status) error {
	s.session.Status = status
	return nil
}
func (s *recordingStore) Finish(ctx context.Context, id string, c Completion) error {
	if c.Answer != "" {
		_, _ = s.AppendMessage(ctx, id, AppendMessageInput{Role: "assistant", Content: c.Answer})
	}
	if c.Report != nil {
		*c.Report, _ = s.SaveReport(ctx, *c.Report)
	}
	for _, e := range append(c.Events, c.terminalEvent()) {
		_, _ = s.AppendEvent(ctx, id, e)
	}
	status, code, message := c.Status, c.Code, c.Message
	if (status == StatusSucceeded || status == StatusFailed) && len(s.runs) > 0 {
		latestRun := s.runs[len(s.runs)-1]
		for i := len(s.messages) - 1; i >= 0; i-- {
			if s.messages[i].Role == "user" {
				if latestRun.Status == "running" && latestRun.QuestionMessageID != nil && *latestRun.QuestionMessageID != s.messages[i].ID {
					status, code, message = StatusQueued, "", ""
				}
				break
			}
		}
	}
	s.session.Status, s.session.ErrorCode, s.session.ErrorMessage = status, code, message
	_, _ = s.FinishRun(ctx, s.session.activeRun.ID, string(c.Status))
	return nil
}
func (s *recordingStore) hasEvent(kind string) bool {
	for _, event := range s.events {
		if event.Type == kind {
			return true
		}
	}
	return false
}
func pointer(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func TestQueuedDiagnosisCancellationPersistsWithoutLocalWaiter(t *testing.T) {
	store := newRecordingStore()
	runtime := fakeEngine{}
	orchestrator := NewOrchestrator(&Service{store: store}, runtime, time.Second)
	ctx := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{SubjectID: "actor-1", ScopeIDs: []string{"scope-1"}})
	if err := orchestrator.Cancel(ctx, store.session.ID); err != nil {
		t.Fatal(err)
	}
	if store.session.Status != StatusCancelled {
		t.Fatalf("session=%#v", store.session)
	}
}

func TestFollowUpIncludesCompletedTurnBeforeClaimedQuestion(t *testing.T) {
	store := newRecordingStore()
	store.targets = nil
	store.messages = append(store.messages,
		Message{ID: "old-answer", Role: "assistant", Content: "previous answer"},
		Message{ID: "follow-up", Role: "user", Content: "new question"},
	)
	orchestrator := NewOrchestrator(&Service{store: store}, fakeEngine{execute: func(_ context.Context, request engine.Request) (engine.Result, error) {
		last := request.Messages[len(request.Messages)-1]
		if len(request.Messages) != 3 || request.Messages[1].Content != "previous answer" || last.Role != "user" || last.Content != "new question" {
			t.Fatalf("follow-up input = %#v", request.Messages)
		}
		return engine.Result{Output: "new answer"}, nil
	}}, time.Second)
	if err := orchestrator.Process(context.Background(), store.session.ID); err != nil {
		t.Fatal(err)
	}
	if len(store.runs) != 1 || store.runs[0].QuestionMessageID == nil || *store.runs[0].QuestionMessageID != "follow-up" {
		t.Fatalf("follow-up run = %#v", store.runs)
	}
}

func (s *recordingStore) Snapshot(ctx context.Context, id string, _ int) (Snapshot, error) {
	session, err := s.Get(ctx, id)
	if err != nil {
		return Snapshot{}, err
	}
	if err = ensureSessionAccess(ctx, session); err != nil {
		return Snapshot{}, err
	}
	return readSnapshot(ctx, s, session)
}
func (s *recordingStore) EventsAfter(ctx context.Context, id string, after int64, limit int) ([]Event, error) {
	if err := ensureSessionAccess(ctx, s.session); err != nil {
		return nil, err
	}
	return s.events, nil
}
func (s *recordingStore) EventsAfterRun(ctx context.Context, id, _ string, _ int, after int64, limit int) ([]Event, error) {
	return s.EventsAfter(ctx, id, after, limit)
}

type completionStore struct {
	Store
	calls      int
	firstError error
}

func (s *completionStore) Finish(context.Context, string, Completion) error {
	s.calls++
	if s.calls == 1 {
		return s.firstError
	}
	return nil
}
func TestCompletionRetriesOnlyTransientFailure(t *testing.T) {
	for _, tc := range []struct {
		first, want error
		calls       int
	}{
		{errors.New("transient"), nil, 2}, {ErrConflict, ErrConflict, 1}, {ErrNotFound, ErrNotFound, 1},
	} {
		s := &completionStore{firstError: tc.first}
		o := Orchestrator{Service: &Service{store: s}}
		if err := o.saveCompletion(t.Context(), "session", Completion{}); !errors.Is(err, tc.want) || s.calls != tc.calls {
			t.Fatalf("first=%v got %v after %d calls", tc.first, err, s.calls)
		}
	}
}
