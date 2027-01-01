package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"opsseek/backend/authorization"
)

type fakeRunner struct {
	run func(context.Context, Request) (Result, error)
}

func TestRuntimeAllowsExplicitlyUnboundedExecution(t *testing.T) {
	runtime := New(fakeRunner{run: func(ctx context.Context, _ Request) (Result, error) {
		if _, hasDeadline := ctx.Deadline(); hasDeadline {
			t.Fatal("unbounded execution context unexpectedly has a deadline")
		}
		return Result{Status: StatusSucceeded}, nil
	}})
	if _, err := runtime.Execute(context.Background(), Request{
		ScopeID: "scope-1", Task: "retry provider", Budget: Budget{NoExecutionTimeout: true},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeRemovesInvalidCitationWithoutFailingAnswer(t *testing.T) {
	runtime := New(fakeRunner{run: func(context.Context, Request) (Result, error) {
		return Result{Status: StatusSucceeded, Output: "状态异常 [evidence:forged]"}, nil
	}})
	result, err := runtime.Execute(context.Background(), Request{
		ExecutionID: "diagnosis-evidence-validation", ScopeID: "scope-1", Purpose: PurposeDiagnosis, Profile: ProfileDiagnosis,
		Task: "核验状态", RequireEvidenceStorage: true, EvidenceReferences: []EvidenceReference{{ID: "real-evidence", Status: StatusSucceeded}},
	})
	if err != nil || result.Status != StatusSucceeded || strings.TrimSpace(result.Output) != "状态异常" || result.ErrorCode != "" || result.EvidenceIncomplete {
		t.Fatalf("Execute() = %#v, %v; want successful answer without forged citation", result, err)
	}
}

func TestRuntimeSharesExecutionBudgetsWithNestedRuns(t *testing.T) {
	var runtime *Runtime
	var rootBudget *executionBudget
	runtime = New(fakeRunner{run: func(ctx context.Context, request Request) (Result, error) {
		budget := executionBudgetFromContext(ctx)
		if request.ExecutionID == "root-budget" {
			rootBudget = budget
			budget.beginIteration(request.delegated())
			budget.addToolCall()
			_, err := runtime.Execute(ctx, Request{ExecutionID: "child-budget", ScopeID: request.ScopeID, Task: "child"})
			return Result{}, err
		}
		if budget != rootBudget {
			t.Fatal("nested execution did not inherit its parent's budget")
		}
		budget.beginIteration(request.delegated())
		budget.addToolCall()
		budget.addTokens(17)
		return Result{Status: StatusSucceeded}, nil
	}}).WithMaxConcurrency(1)
	if _, err := runtime.Execute(context.Background(), Request{ExecutionID: "root-budget", ScopeID: "scope-1", Task: "root"}); err != nil {
		t.Fatal(err)
	}
	if got := rootBudget.iterations.Load(); got != 2 {
		t.Fatalf("shared iterations = %d, want 2", got)
	}
	if got := rootBudget.toolCalls.Load(); got != 2 {
		t.Fatalf("shared tool calls = %d, want 2", got)
	}
	if got := rootBudget.tokens.Load(); got != 17 {
		t.Fatalf("shared tokens = %d, want 17", got)
	}
}

func TestRuntimeBoundsConcurrentExecutionsAndHonorsQueueCancellation(t *testing.T) {
	started := make(chan struct{}, defaultMaxConcurrentExecutions)
	release := make(chan struct{})
	runtime := New(fakeRunner{run: func(ctx context.Context, _ Request) (Result, error) {
		started <- struct{}{}
		select {
		case <-release:
			return Result{Status: StatusSucceeded}, nil
		case <-ctx.Done():
			return Result{Status: StatusCancelled}, ctx.Err()
		}
	}})
	for i := 0; i < defaultMaxConcurrentExecutions; i++ {
		go func() { _, _ = runtime.Execute(context.Background(), Request{ScopeID: "scope", Task: "wait"}) }()
	}
	for i := 0; i < defaultMaxConcurrentExecutions; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("execution failed to acquire a concurrency slot")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	result, err := runtime.Execute(ctx, Request{ScopeID: "scope", Task: "queued"})
	if err == nil || result.ErrorCode != "execution_queue_timeout" && result.ErrorCode != "timeout" {
		t.Fatalf("queued execution result=%+v err=%v, expected bounded wait cancellation", result, err)
	}
	close(release)
}

type fakePlanResolver struct {
	calls              int
	lastSkillID        string
	lastSkillVersionID string
}

func (f *fakePlanResolver) ResolvePlan(_ context.Context, _ string, skillID, skillVersionID string) (ExecutionPlan, error) {
	f.calls++
	f.lastSkillID, f.lastSkillVersionID = skillID, skillVersionID
	if skillVersionID == "" {
		skillVersionID = "version-1"
	}
	return ExecutionPlan{SourceSkillID: skillID, SourceVersionID: skillVersionID, Instruction: "plan instruction"}, nil
}

func (f *fakePlanResolver) ResolveBuiltinPlan(_ context.Context, _ string, id string) (ExecutionPlan, error) {
	f.calls++
	return ExecutionPlan{SourceSkillID: "builtin-" + id, SourceVersionID: "builtin-version-" + id, Name: id, Instruction: "builtin " + id + " instruction"}, nil
}

func TestRuntimeResolvesPlanBeforeAgentRunner(t *testing.T) {
	plan := &fakePlanResolver{}
	var received Request
	runtime := New(fakeRunner{run: func(context.Context, Request) (Result, error) {
		return Result{Output: "generic"}, nil
	}})
	runtime.runner = fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
		received = request
		return Result{Output: "generic"}, nil
	}}
	runtime.WithPlanResolver(plan)
	result, err := runtime.Execute(context.Background(), Request{ScopeID: "scope-1", SkillID: "skill-1", Task: "inspect"})
	if err != nil || result.Output != "generic" || plan.calls != 1 || received.Instruction != "plan instruction" {
		t.Fatalf("plan resolution result=%+v err=%v calls=%d request=%+v", result, err, plan.calls, received)
	}
	if received.RestrictTools {
		t.Fatal("a skill without allowed-tools must not disable all authorized tools")
	}
}

func TestRuntimePreservesDiagnosisContractWhenResolvingPlan(t *testing.T) {
	plan := &fakePlanResolver{}
	var received Request
	runtime := New(fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
		received = request
		return Result{Output: "ok"}, nil
	}}).WithPlanResolver(plan)
	_, err := runtime.Execute(context.Background(), Request{
		ScopeID: "scope-1", Purpose: PurposeDiagnosis, SkillID: "skill-1", Task: "diagnose",
		Instruction: "diagnosis baseline and scope routing",
	})
	if err != nil || !strings.Contains(received.Instruction, "diagnosis baseline and scope routing") || !strings.Contains(received.Instruction, "plan instruction") {
		t.Fatalf("diagnosis plan must extend the baseline instruction: request=%+v err=%v", received, err)
	}
}

type fakeRuntimeExpertResolver struct{}

func (fakeRuntimeExpertResolver) Resolve(context.Context, string, string) (Expert, error) {
	return Expert{
		ExpertID: "expert-1", ExpertVersionID: "expert-v1", ScopeID: "scope-1", Name: "diagnosis", Version: 1,
		Description: "expert instruction", Enabled: true,
		SkillBindings: []SkillBinding{{SkillID: "skill-1", SkillVersionID: "skill-version-2"}},
	}, nil
}

func TestRuntimeActivatesPinnedExpertSkills(t *testing.T) {
	plan := &fakePlanResolver{}
	var received Request
	var events []Event
	runtime := New(fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
		received = request
		return Result{Output: "ok"}, nil
	}}).WithPlanResolver(plan).WithExpertResolver(fakeRuntimeExpertResolver{})
	_, err := runtime.Execute(context.Background(), Request{
		ScopeID: "scope-1", ExpertID: "expert-1", Task: "inspect",
		EventSink: func(event Event) error { events = append(events, event); return nil },
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if !strings.Contains(received.Instruction, "expert instruction") || !strings.Contains(received.Instruction, "plan instruction") {
		t.Fatalf("pinned skill was not activated: %q", received.Instruction)
	}
	found := false
	for _, event := range events {
		if event.Type == "execution.skill.activated" && event.Payload["skill_version_id"] == "skill-version-2" {
			found = true
		}
	}
	if !found {
		t.Fatalf("skill activation event missing: %+v", events)
	}
	if plan.lastSkillID != "skill-1" || plan.lastSkillVersionID != "skill-version-2" {
		t.Fatalf("expert skill binding drifted: %q/%q", plan.lastSkillID, plan.lastSkillVersionID)
	}
}

func TestRuntimeActivatesPreResolvedExpertSkillsForInspection(t *testing.T) {
	plans := routingPlanResolver{plans: map[string]ExecutionPlan{
		"base:base-v1":   {SourceSkillID: "base", SourceVersionID: "base-v1", Instruction: "inspection baseline"},
		"skill:skill-v2": {SourceSkillID: "skill", SourceVersionID: "skill-v2", Name: "expert skill", Instruction: "expert workflow"},
	}}
	profile := Expert{
		ExpertID: "expert-1", ExpertVersionID: "expert-v3", ScopeID: "scope-1", Name: "inspector", Version: 3,
		Description: "expert instruction", Enabled: true,
		SkillBindings: []SkillBinding{{SkillID: "skill", SkillVersionID: "skill-v2"}},
	}
	var received Request
	var events []Event
	runtime := New(fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
		received = request
		return Result{Output: "ok"}, nil
	}}).WithPlanResolver(plans)
	if _, err := runtime.Execute(context.Background(), Request{
		ScopeID: "scope-1", Purpose: PurposeInspection, Task: "inspect", SkillID: "base", SkillVersionID: "base-v1", ResolvedExpert: &profile,
		EventSink: func(event Event) error { events = append(events, event); return nil },
	}); err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{"inspection baseline", "expert instruction", "expert workflow"} {
		if !strings.Contains(received.Instruction, term) {
			t.Fatalf("inspection instruction missing %q: %q", term, received.Instruction)
		}
	}
	if !hasRuntimeEvent(events, "expert.resolved", "expert_version_id", "expert-v3") || !hasRuntimeEvent(events, "execution.skill.activated", "skill_version_id", "skill-v2") {
		t.Fatalf("resolved expert events are incomplete: %+v", events)
	}
}

func TestRuntimeActivatesPreResolvedExpertGroupSkillsForInspection(t *testing.T) {
	plans := routingPlanResolver{plans: map[string]ExecutionPlan{
		"base:base-v1":   {SourceSkillID: "base", SourceVersionID: "base-v1", Instruction: "inspection baseline"},
		"skill:skill-v2": {SourceSkillID: "skill", SourceVersionID: "skill-v2", Name: "group skill", Instruction: "group workflow"},
	}}
	group := ExpertGroup{
		GroupID: "group-1", ExpertGroupVersionID: "group-v4", ScopeID: "scope-1", Name: "group", Version: 4,
		Description: "group instruction",
		Members:     []ExpertGroupMember{{Expert: Expert{ExpertID: "expert-1", SkillBindings: []SkillBinding{{SkillID: "skill", SkillVersionID: "skill-v2"}}}}},
	}
	var received Request
	var events []Event
	runtime := New(fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
		received = request
		return Result{Output: "ok"}, nil
	}}).WithPlanResolver(plans)
	if _, err := runtime.Execute(context.Background(), Request{
		ScopeID: "scope-1", Purpose: PurposeInspection, Task: "inspect", SkillID: "base", SkillVersionID: "base-v1", ResolvedExpertGroup: &group,
		EventSink: func(event Event) error { events = append(events, event); return nil },
	}); err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{"inspection baseline", "group instruction", "group workflow"} {
		if !strings.Contains(received.Instruction, term) {
			t.Fatalf("inspection instruction missing %q: %q", term, received.Instruction)
		}
	}
	if !hasRuntimeEvent(events, "expert_group.resolved", "expert_group_version_id", "group-v4") || !hasRuntimeEvent(events, "execution.skill.activated", "skill_version_id", "skill-v2") {
		t.Fatalf("resolved expert group events are incomplete: %+v", events)
	}
}

func hasRuntimeEvent(events []Event, eventType, field, value string) bool {
	for _, event := range events {
		if event.Type == eventType && event.Payload[field] == value {
			return true
		}
	}
	return false
}

type routingPlanResolver struct {
	plans        map[string]ExecutionPlan
	builtinPlans map[string]ExecutionPlan
}

func (r routingPlanResolver) ResolvePlan(_ context.Context, _ string, skillID, skillVersionID string) (ExecutionPlan, error) {
	plan, ok := r.plans[skillID+":"+skillVersionID]
	if !ok {
		return ExecutionPlan{}, errors.New("skill plan not found")
	}
	return plan, nil
}

func (r routingPlanResolver) ResolveBuiltinPlan(_ context.Context, _ string, id string) (ExecutionPlan, error) {
	plan, ok := r.builtinPlans[id]
	if !ok {
		return ExecutionPlan{}, errors.New("built-in plan not found")
	}
	return plan, nil
}

func TestRuntimeRoutesDiagnosisSkillsWithoutLettingExpertReplaceContextSkills(t *testing.T) {
	plans := routingPlanResolver{
		builtinPlans: map[string]ExecutionPlan{
			"application-diagnosis-builtin": {SourceSkillID: "application", SourceVersionID: "application-v1", Name: "application-diagnosis-builtin", Instruction: "application workflow"},
			"repository-diagnosis-builtin":  {SourceSkillID: "repository", SourceVersionID: "repository-v1", Name: "repository-diagnosis-builtin", Instruction: "repository workflow"},
		},
		plans: map[string]ExecutionPlan{
			"shared:user-v1":           {SourceSkillID: "shared", SourceVersionID: "user-v1", Name: "user-skill", Instruction: "user workflow"},
			"shared:shared-v1":         {SourceSkillID: "shared", SourceVersionID: "shared-v1", Name: "shared-skill", Instruction: "duplicate workflow"},
			"specialist:specialist-v1": {SourceSkillID: "specialist", SourceVersionID: "specialist-v1", Name: "specialist-skill", Instruction: "specialist workflow"},
		},
	}
	expertProfile := Expert{ExpertID: "expert-1", ExpertVersionID: "expert-v1", ScopeID: "scope-1", Name: "custom", Enabled: true, Description: "expert strategy", SkillBindings: []SkillBinding{{SkillID: "shared", SkillVersionID: "shared-v1"}, {SkillID: "specialist", SkillVersionID: "specialist-v1"}}}
	var received Request
	var events []Event
	runtime := New(fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
		received = request
		return Result{Output: "ok"}, nil
	}}).WithPlanResolver(plans).WithExpertResolver(fakeExpertResolver{profile: expertProfile})
	_, err := runtime.Execute(context.Background(), Request{
		ScopeID: "scope-1", Purpose: PurposeDiagnosis, Task: "diagnose", Instruction: "platform contract",
		SkillID: "shared", SkillVersionID: "user-v1", ExpertID: "expert-1",
		AutomaticSkills: []AutomaticSkill{{ID: "application-diagnosis-builtin", Reason: "application context"}, {ID: "repository-diagnosis-builtin", Reason: "repository target"}},
		EventSink:       func(event Event) error { events = append(events, event); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{"platform contract", "application workflow", "repository workflow", "user workflow", "expert strategy", "specialist workflow"} {
		if !strings.Contains(received.Instruction, term) {
			t.Fatalf("diagnosis instruction missing %q: %q", term, received.Instruction)
		}
	}
	for _, ordered := range [][2]string{{"platform contract", "application workflow"}, {"application workflow", "repository workflow"}, {"repository workflow", "user workflow"}, {"user workflow", "expert strategy"}, {"expert strategy", "specialist workflow"}} {
		if strings.Index(received.Instruction, ordered[0]) >= strings.Index(received.Instruction, ordered[1]) {
			t.Fatalf("instruction order %q before %q: %q", ordered[0], ordered[1], received.Instruction)
		}
	}
	if strings.Count(received.Instruction, "user workflow") != 1 || strings.Contains(received.Instruction, "duplicate workflow") {
		t.Fatalf("duplicate skill was activated: %q", received.Instruction)
	}
	activated, skipped := 0, 0
	for _, event := range events {
		if event.Type == "execution.skill.activated" {
			activated++
		}
		if event.Type == "execution.skill.skipped" {
			skipped++
		}
	}
	if activated != 4 || skipped != 1 {
		t.Fatalf("skill routing events=%+v, want four activations and one de-duplication", events)
	}
}

func TestRuntimeRejectsAutomaticDiagnosisSkillWithoutBuiltinResolver(t *testing.T) {
	runtime := New(fakeRunner{run: func(context.Context, Request) (Result, error) {
		t.Fatal("runner must not execute when an automatic skill cannot resolve")
		return Result{}, nil
	}}).WithPlanResolver(struct{ PlanResolver }{})
	result, err := runtime.Execute(context.Background(), Request{ScopeID: "scope-1", Purpose: PurposeDiagnosis, Task: "diagnose", AutomaticSkills: []AutomaticSkill{{ID: "application-diagnosis-builtin"}}})
	if err == nil || result.ErrorCode != "skill_activation" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func (f fakeRunner) Run(ctx context.Context, request Request) (Result, error) {
	return f.run(ctx, request)
}

func TestRequestNormalizeDefaultsBudgetAndProfile(t *testing.T) {
	request := Request{ScopeID: "scope-1", Task: "inspect"}
	if err := request.Normalize(); err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	if request.Profile != ProfileInteractive || request.Budget.MaxToolCalls != 100 || request.Budget.MaxTokens != 1000000 || request.Budget.MaxOutputTokens != 128000 || request.Budget.Timeout != 30*time.Minute {
		t.Fatalf("unexpected defaults: %+v", request)
	}
}

func TestRuntimeExecuteEmitsLifecycleAndUsesExecutionID(t *testing.T) {
	var events []Event
	runtime := New(fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
		if request.EventSink == nil {
			t.Fatal("runner did not receive an event sink")
		}
		_ = request.EventSink(Event{Type: "assistant.completed", Payload: map[string]any{"text": "ok"}})
		return Result{Output: "ok", TotalTokens: 3}, nil
	}})
	result, err := runtime.Execute(context.Background(), Request{ExecutionID: "exec-1", ScopeID: "scope-1", Task: "inspect", EventSink: func(event Event) error {
		events = append(events, event)
		return nil
	}})
	if err != nil || result.ExecutionID != "exec-1" || result.Status != StatusSucceeded {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if len(events) != 3 || events[0].Type != "execution.started" || events[1].Type != "assistant.completed" || events[2].Type != "execution.completed" {
		t.Fatalf("unexpected lifecycle events: %+v", events)
	}
	if events[0].Sequence != 1 || events[2].Sequence != 3 {
		t.Fatalf("unexpected event sequence: %+v", events)
	}
	for _, event := range events {
		elapsed, ok := event.Payload["elapsed_ms"].(int64)
		if !ok || elapsed < 0 {
			t.Fatalf("event is missing server elapsed time: %+v", event)
		}
	}
}

func TestRuntimeEventSequenceIsMonotonic(t *testing.T) {
	var events []Event
	runtime := New(fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
		_ = request.EventSink(Event{Type: "tool.started", Sequence: 1})
		_ = request.EventSink(Event{Type: "tool.completed", Sequence: 1})
		return Result{}, nil
	}})
	if _, err := runtime.Execute(context.Background(), Request{ScopeID: "scope-1", Task: "inspect", EventSink: func(event Event) error {
		events = append(events, event)
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	for index := 1; index < len(events); index++ {
		if events[index].Sequence <= events[index-1].Sequence {
			t.Fatalf("event sequence is not increasing: %+v", events)
		}
	}
}

func TestRuntimeEmitsFailedLifecycleEventForFailedResult(t *testing.T) {
	var events []Event
	runtime := New(fakeRunner{run: func(context.Context, Request) (Result, error) {
		return Result{Status: StatusFailed, ErrorCode: "upstream", ErrorMessage: "provider rejected request"}, nil
	}})
	result, err := runtime.Execute(context.Background(), Request{ScopeID: "scope-1", Task: "inspect", EventSink: func(event Event) error {
		events = append(events, event)
		return nil
	}})
	if err != nil || result.Status != StatusFailed {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if len(events) != 2 || events[1].Type != "execution.failed" || events[1].Status != StatusFailed {
		t.Fatalf("unexpected failed lifecycle events: %+v", events)
	}
	if events[1].Payload["error_code"] != "upstream" {
		t.Fatalf("failed event did not preserve error code: %+v", events[1])
	}
}

func TestRuntimeSuppressesUnverifiedFailureOutputWhenEvidenceIsRequired(t *testing.T) {
	for _, status := range []Status{StatusFailed, StatusCancelled} {
		t.Run(string(status), func(t *testing.T) {
			var events []Event
			runtime := New(fakeRunner{run: func(context.Context, Request) (Result, error) {
				return Result{Status: status, Output: "未核验的部分结论"}, nil
			}})
			result, err := runtime.Execute(context.Background(), Request{
				ScopeID: "scope-1", Task: "inspect", RequireEvidenceStorage: true,
				EventSink: func(event Event) error {
					events = append(events, event)
					return nil
				},
			})
			if err != nil || result.Status != status || result.Output != "" {
				t.Fatalf("result=%+v err=%v, want output-free %s result", result, err, status)
			}
			if len(events) != 2 || events[1].Type != "execution."+string(status) {
				t.Fatalf("events=%+v, want terminal %s event", events, status)
			}
		})
	}
}

func TestRuntimePreservesRunnerErrorCode(t *testing.T) {
	runtime := New(fakeRunner{run: func(context.Context, Request) (Result, error) {
		return Result{Status: StatusFailed, ErrorCode: "empty_output", ErrorMessage: "模型未返回可展示的最终回答，请重试。"}, errors.New("model returned an empty final response")
	}})
	result, err := runtime.Execute(context.Background(), Request{ScopeID: "scope-1", Task: "inspect"})
	if err == nil || result.Status != StatusFailed || result.ErrorCode != "empty_output" {
		t.Fatalf("result=%+v err=%v, want runner error code preserved", result, err)
	}
}

func TestRuntimePreservesRunnerErrorMessageInTerminalEvent(t *testing.T) {
	var events []Event
	runtime := New(fakeRunner{run: func(context.Context, Request) (Result, error) {
		return Result{Status: StatusFailed, ErrorCode: "empty_output", ErrorMessage: "安全错误消息"}, errors.New("internal provider wording")
	}})
	result, err := runtime.Execute(context.Background(), Request{ScopeID: "scope-1", Task: "inspect", EventSink: func(event Event) error {
		events = append(events, event)
		return nil
	}})
	if err == nil || result.ErrorMessage != "安全错误消息" {
		t.Fatalf("result=%+v err=%v, want runner message preserved", result, err)
	}
	if len(events) != 2 || events[1].Payload["error"] != "安全错误消息" {
		t.Fatalf("events=%+v, want safe terminal error message", events)
	}
}

func TestRuntimeNormalizesSuccessfulStatusWhenRunnerReturnsError(t *testing.T) {
	var events []Event
	runtime := New(fakeRunner{run: func(context.Context, Request) (Result, error) {
		return Result{Status: StatusSucceeded, ErrorCode: "provider", ErrorMessage: "provider failed"}, errors.New("provider failed")
	}})
	result, err := runtime.Execute(context.Background(), Request{ScopeID: "scope-1", Task: "inspect", EventSink: func(event Event) error {
		events = append(events, event)
		return nil
	}})
	if err == nil || result.Status != StatusFailed || result.ErrorCode != "provider" {
		t.Fatalf("result=%+v err=%v, want failed status with preserved code", result, err)
	}
	if len(events) != 2 || events[1].Type != "execution.failed" || events[1].Status != StatusFailed {
		t.Fatalf("events=%+v, want failed terminal event", events)
	}
}

func TestRuntimeStreamRejectsUnavailableRunner(t *testing.T) {
	if _, err := New(nil).Stream(context.Background(), Request{ScopeID: "scope-1", Task: "inspect"}); !errors.Is(err, ErrRunnerUnavailable) {
		t.Fatalf("expected ErrRunnerUnavailable, got %v", err)
	}
}

type fakeRuntimeContextResolver struct {
	resolved ResolvedContext
	err      error
	request  *ContextRequest
	calls    *int
}

type fakeEventStore struct{ events []Event }

func (s *fakeEventStore) AppendEvent(_ context.Context, event Event) error {
	s.events = append(s.events, event)
	return nil
}
func (s *fakeEventStore) ListEvents(_ context.Context, _ string, _ int64, _ int) ([]Event, error) {
	return s.events, nil
}

type cancellationEventStore struct {
	fakeEventStore
	cancelRequested atomic.Bool
}

func (s *cancellationEventStore) EnsureExecution(context.Context, Request) error { return nil }
func (s *cancellationEventStore) CanAccessExecution(context.Context, authorization.ScopeFilter) (bool, error) {
	return true, nil
}
func (s *cancellationEventStore) RequestExecutionCancel(context.Context, string) error {
	s.cancelRequested.Store(true)
	return nil
}
func (s *cancellationEventStore) ExecutionCancelRequested(context.Context, string) (bool, error) {
	return s.cancelRequested.Load(), nil
}

func TestRuntimeCancelPersistsCancellationRequest(t *testing.T) {
	started := make(chan struct{})
	store := &cancellationEventStore{}
	runtime := NewWithContextAndStore(fakeRunner{run: func(ctx context.Context, _ Request) (Result, error) {
		close(started)
		<-ctx.Done()
		return Result{Status: StatusCancelled}, ctx.Err()
	}}, nil, nil, store)
	resultCh := make(chan Result, 1)
	go func() {
		result, _ := runtime.Execute(context.Background(), Request{ExecutionID: "execution-cancel-store", ScopeID: "scope-1", Task: "cancel"})
		resultCh <- result
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("execution did not start")
	}
	if err := runtime.Cancel(context.Background(), "execution-cancel-store"); err != nil {
		t.Fatalf("Cancel() error = %v", err)
	}
	select {
	case result := <-resultCh:
		if result.Status != StatusCancelled || !store.cancelRequested.Load() {
			t.Fatalf("result=%+v cancellation=%v", result, store.cancelRequested.Load())
		}
	case <-time.After(time.Second):
		t.Fatal("execution did not stop after cancellation")
	}
}

type failingEventStore struct{ err error }

func (s failingEventStore) AppendEvent(context.Context, Event) error { return s.err }
func (s failingEventStore) ListEvents(context.Context, string, int64, int) ([]Event, error) {
	return nil, s.err
}

func TestRuntimePersistsLifecycleEvents(t *testing.T) {
	store := &fakeEventStore{}
	runtime := NewWithContextAndStore(fakeRunner{run: func(context.Context, Request) (Result, error) {
		return Result{Output: "ok"}, nil
	}}, nil, nil, store)
	if _, err := runtime.Execute(context.Background(), Request{ExecutionID: "exec-store", ScopeID: "scope-1", Task: "inspect"}); err != nil {
		t.Fatal(err)
	}
	if len(store.events) != 2 || store.events[0].Type != "execution.started" || store.events[1].Type != "execution.completed" {
		t.Fatalf("persisted events=%+v", store.events)
	}
}

func TestRuntimeDoesNotCompleteWhenEventPersistenceFails(t *testing.T) {
	storeErr := errors.New("event database unavailable")
	runtime := NewWithContextAndStore(fakeRunner{run: func(context.Context, Request) (Result, error) {
		return Result{Output: "should not be accepted as durable"}, nil
	}}, nil, nil, failingEventStore{err: storeErr})
	result, err := runtime.Execute(context.Background(), Request{ExecutionID: "exec-store-failure", ScopeID: "scope-1", Task: "inspect"})
	if err == nil || result.Status != StatusFailed || result.ErrorCode != "event_sink" {
		t.Fatalf("result=%+v err=%v, want event persistence failure", result, err)
	}
}

func (f fakeRuntimeContextResolver) Resolve(_ context.Context, request ContextRequest) (ResolvedContext, error) {
	if f.calls != nil {
		(*f.calls)++
	}
	if f.request != nil {
		*f.request = request
	}
	return f.resolved, f.err
}

func TestRuntimeResolvesAttachedKnowledgeBasesInOneBatch(t *testing.T) {
	var request ContextRequest
	calls := 0
	retriever := KnowledgeRetrieverFunc(func(context.Context, KnowledgeQuery) (RetrievalResult, error) {
		return RetrievalResult{}, nil
	})
	runtime := NewWithContext(fakeRunner{}, fakeRuntimeContextResolver{
		request: &request,
		calls:   &calls,
		resolved: ResolvedContext{Resources: []ContextResource{
			{ID: "kb-1", ScopeID: "scope-1", Status: "active"},
			{ID: "kb-2", ScopeID: "scope-1", Status: "disabled"},
			{ID: "kb-3", ScopeID: "scope-2", Status: "active"},
		}},
	}, nil).WithKnowledgeRetriever(retriever)
	available := runtime.availableKnowledgeBases(context.Background(), "scope-1", []string{"kb-1", "kb-2", "kb-3"})
	if calls != 1 {
		t.Fatalf("resolver calls = %d, want one batch call", calls)
	}
	if !request.MetadataOnly || !request.RestrictKinds || len(request.ResourceIDs) != 3 {
		t.Fatalf("resolver request = %+v, want one metadata-only KnowledgeBase batch", request)
	}
	if len(available) != 1 || available[0] != "kb-1" {
		t.Fatalf("available knowledge bases = %v, want active KB in the requested Scope", available)
	}
}

func TestRuntimeLoadsContextBeforeRunner(t *testing.T) {
	resolver := fakeRuntimeContextResolver{resolved: ResolvedContext{Resources: []ContextResource{{ID: "resource-1"}}, Tools: []ToolDefinition{{Name: "read", ResourceID: "resource-1"}}, Facts: []ContextFact{{ResourceID: "resource-1"}}}}
	runtime := NewWithContext(fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
		if request.ResolvedContext == nil || len(request.ResolvedContext.Tools) != 1 || request.ToolGateway == nil {
			t.Fatalf("runner did not receive resolved context: %+v", request)
		}
		return Result{}, nil
	}}, resolver, NewPolicyGateway(nil, 0, 0, 0))
	var events []Event
	if _, err := runtime.Execute(context.Background(), Request{ScopeID: "scope-1", Task: "inspect", Context: ContextRequest{ResourceIDs: []string{"resource-1"}}, EventSink: func(event Event) error {
		events = append(events, event)
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[1].Type != "context.loaded" {
		t.Fatalf("unexpected events: %+v", events)
	}
}

func TestRuntimeStopsBeforeRunnerWhenContextLoadedEventFails(t *testing.T) {
	var runnerCalled atomic.Bool
	contextEventErr := errors.New("context event could not be delivered")
	resolver := fakeRuntimeContextResolver{resolved: ResolvedContext{
		Resources: []ContextResource{{ID: "resource-1"}},
		Tools:     []ToolDefinition{{Name: "read", ResourceID: "resource-1"}},
	}}
	runtime := NewWithContext(fakeRunner{run: func(context.Context, Request) (Result, error) {
		runnerCalled.Store(true)
		return Result{Status: StatusSucceeded, Output: "should not run"}, nil
	}}, resolver, NewPolicyGateway(nil, 0, 0, 0))
	result, err := runtime.Execute(context.Background(), Request{
		ScopeID: "scope-1", Task: "inspect",
		Context: ContextRequest{ResourceIDs: []string{"resource-1"}},
		EventSink: func(event Event) error {
			if event.Type == "context.loaded" {
				return contextEventErr
			}
			return nil
		},
	})
	if !errors.Is(err, contextEventErr) || result.Status != StatusFailed || result.ErrorCode != "event_sink" {
		t.Fatalf("result=%+v err=%v, want context event failure", result, err)
	}
	if runnerCalled.Load() {
		t.Fatal("model runner was called after context loading could not be recorded")
	}
}

func TestRuntimeStopsWhenResolvedContextCannotBeRecorded(t *testing.T) {
	contextEventErr := errors.New("context event delivery failed")
	var runnerCalled atomic.Bool
	resolver := fakeRuntimeContextResolver{resolved: ResolvedContext{
		Resources: []ContextResource{{ID: "resource-1"}},
		Tools:     []ToolDefinition{{Name: "read", ResourceID: "resource-1"}},
	}}
	runtime := NewWithContext(fakeRunner{run: func(context.Context, Request) (Result, error) {
		runnerCalled.Store(true)
		return Result{Status: StatusSucceeded, Output: "should not execute"}, nil
	}}, resolver, NewPolicyGateway(nil, 0, 0, 0))
	result, err := runtime.Execute(context.Background(), Request{
		ScopeID: "scope-1", Task: "inspect",
		Context: ContextRequest{ResourceIDs: []string{"resource-1"}},
		EventSink: func(event Event) error {
			if event.Type == "context.loaded" {
				return contextEventErr
			}
			return nil
		},
	})
	if !errors.Is(err, contextEventErr) || result.Status != StatusFailed || result.ErrorCode != "event_sink" {
		t.Fatalf("result=%+v err=%v, want context event failure", result, err)
	}
	if runnerCalled.Load() {
		t.Fatal("runner executed after context loading could not be recorded")
	}
}

func TestRuntimeDynamicContextSkipsInitialResolution(t *testing.T) {
	var last ContextRequest
	resolver := fakeRuntimeContextResolver{request: &last, resolved: ResolvedContext{Resources: []ContextResource{{ID: "resource-1", Name: "one"}}}}
	runtime := NewWithContext(fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
		if request.ResolvedContext == nil || len(request.ResolvedContext.Tools) != 0 || len(request.InternalTools) == 0 {
			t.Fatalf("dynamic context should start with only its loader: %+v", request)
		}
		return Result{}, nil
	}}, resolver, NewPolicyGateway(nil, 0, 0, 0))
	if _, err := runtime.Execute(context.Background(), Request{ScopeID: "scope-1", Task: "inspect", Context: ContextRequest{ResourceIDs: []string{"resource-1"}, DynamicResources: true}}); err != nil {
		t.Fatal(err)
	}
	if last.DynamicResources || !last.MetadataOnly || len(last.ResourceIDs) != 1 {
		t.Fatalf("resource resolver ran before the model selected a target: %+v", last)
	}
}

func TestRuntimePreservesRequestToolGatewayWhenRuntimeHasNone(t *testing.T) {
	gateway := NewPolicyGateway(nil, 0, 0, 0)
	var received Request
	runtime := New(fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
		received = request
		return Result{Output: "ok"}, nil
	}})
	if _, err := runtime.Execute(context.Background(), Request{
		ScopeID: "scope-1", Task: "inspect", ToolGateway: gateway,
	}); err != nil {
		t.Fatal(err)
	}
	if received.ToolGateway != gateway {
		t.Fatalf("runtime replaced caller-provided gateway: got %p, want %p", received.ToolGateway, gateway)
	}
}

func TestRuntimeResolvesExpertBeforeRunner(t *testing.T) {
	profile := Expert{ExpertID: "profile-1", ExpertVersionID: "profile-v3", ScopeID: "scope-1", Name: "diagnostic expert", Version: 3, Description: "Use evidence.", Capabilities: []string{"tool_calling"}, Enabled: true}
	var events []Event
	runtime := New(fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
		if request.ResolvedExpert == nil || request.ResolvedExpert.ExpertID != profile.ExpertID || request.ResolvedExpert.Version != 3 {
			t.Fatalf("runner did not receive resolved Expert: %+v", request.ResolvedExpert)
		}
		return Result{Output: "ok"}, nil
	}}).WithExpertResolver(fakeExpertResolver{profile: profile})
	if _, err := runtime.Execute(context.Background(), Request{ScopeID: "scope-1", ExpertID: "profile-1", Task: "diagnose", EventSink: func(event Event) error {
		events = append(events, event)
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[1].Type != "expert.resolved" || events[2].Type != "execution.completed" {
		t.Fatalf("unexpected profile lifecycle events: %+v", events)
	}
}

func TestExpertKeepsRequestedResourcesWithoutDomainFiltering(t *testing.T) {
	expert := Expert{ExpertID: "expert", ExpertVersionID: "expert-v1", ScopeID: "scope-1", Name: "Operations Expert", Enabled: true, Description: "Inspect evidence."}
	var lastContextRequest ContextRequest
	contextResolver := fakeRuntimeContextResolver{request: &lastContextRequest, resolved: ResolvedContext{Resources: []ContextResource{
		{ID: "db-1", ScopeID: "scope-1", Kind: "postgres", Name: "orders"},
		{ID: "cache-1", ScopeID: "scope-1", Kind: "redis", Name: "cache"},
	}, Tools: []ToolDefinition{
		{Name: "postgres_inspect", ResourceID: "db-1"},
		{Name: "redis_inspect", ResourceID: "cache-1"},
	}, Facts: []ContextFact{
		{ResourceID: "db-1", Kind: "postgres"},
		{ResourceID: "cache-1", Kind: "redis"},
	}}}
	runtime := NewWithContext(fakeRunner{run: func(ctx context.Context, request Request) (Result, error) {
		if len(request.Context.ResourceIDs) != 2 || len(request.ResolvedContext.Tools) != 2 || len(request.InternalTools) != 0 {
			t.Fatalf("expert must retain requested resources without implicit filtering: %+v", request)
		}
		return Result{Output: "summary", Status: StatusSucceeded}, nil
	}}, contextResolver, nil).WithExpertResolver(expertMapResolver{profiles: map[string]Expert{
		expert.ExpertID: expert,
	}})
	_, err := runtime.Execute(context.Background(), Request{
		ExecutionID: "expert-exec", ScopeID: "scope-1", ExpertID: expert.ExpertID,
		Task: "diagnose selected resources", Context: ContextRequest{ResourceIDs: []string{"db-1", "cache-1"}},
	})
	if err != nil {
		t.Fatalf("expert execution: %v", err)
	}
	if lastContextRequest.MetadataOnly {
		t.Fatal("expert context was unexpectedly metadata-only")
	}
}

type fakeExpertResolver struct{ profile Expert }

func (f fakeExpertResolver) Resolve(context.Context, string, string) (Expert, error) {
	return f.profile, nil
}

type expertMapResolver struct{ profiles map[string]Expert }

func (r expertMapResolver) Resolve(_ context.Context, _ string, id string) (Expert, error) {
	profile, ok := r.profiles[id]
	if !ok {
		return Expert{}, errors.New("expert not found")
	}
	return profile, nil
}

func TestRuntimeFailsWhenContextResolutionFails(t *testing.T) {
	resolver := fakeRuntimeContextResolver{err: errors.New("resource is forbidden")}
	runtime := NewWithContext(fakeRunner{run: func(context.Context, Request) (Result, error) {
		t.Fatal("runner should not run after context resolution failure")
		return Result{}, nil
	}}, resolver, nil)
	result, err := runtime.Execute(context.Background(), Request{ScopeID: "scope-1", Task: "inspect", Context: ContextRequest{ResourceIDs: []string{"resource-1"}}})
	if err == nil || result.Status != StatusFailed || result.ErrorCode != "context_resolution" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestRuntimeCancelPropagatesContext(t *testing.T) {
	started := make(chan struct{})
	runtime := New(fakeRunner{run: func(ctx context.Context, _ Request) (Result, error) {
		close(started)
		<-ctx.Done()
		return Result{}, ctx.Err()
	}})
	done := make(chan error, 1)
	go func() {
		_, err := runtime.Execute(context.Background(), Request{ExecutionID: "exec-cancel", ScopeID: "scope-1", Task: "inspect"})
		done <- err
	}()
	<-started
	if err := runtime.Cancel(context.Background(), "exec-cancel"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation, got %v", err)
	}
}

func TestRuntimeCancelEmitsCancelledLifecycleEvent(t *testing.T) {
	started := make(chan struct{})
	var events []Event
	runtime := New(fakeRunner{run: func(ctx context.Context, _ Request) (Result, error) {
		close(started)
		<-ctx.Done()
		return Result{}, ctx.Err()
	}})
	done := make(chan error, 1)
	go func() {
		_, err := runtime.Execute(context.Background(), Request{
			ExecutionID: "exec-cancel-event", ScopeID: "scope-1", Task: "inspect",
			EventSink: func(event Event) error {
				events = append(events, event)
				return nil
			},
		})
		done <- err
	}()
	<-started
	if err := runtime.Cancel(context.Background(), "exec-cancel-event"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation, got %v", err)
	}
	if len(events) != 2 || events[1].Type != "execution.cancelled" || events[1].Status != StatusCancelled {
		t.Fatalf("unexpected cancellation events: %+v", events)
	}
}

func TestRuntimeRejectsDuplicateExecutionID(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	runtime := New(fakeRunner{run: func(ctx context.Context, _ Request) (Result, error) {
		close(started)
		select {
		case <-release:
			return Result{}, nil
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
	}})
	firstDone := make(chan error, 1)
	go func() {
		_, err := runtime.Execute(context.Background(), Request{ExecutionID: "exec-duplicate", ScopeID: "scope-1", Task: "inspect"})
		firstDone <- err
	}()
	<-started
	if _, err := runtime.Execute(context.Background(), Request{ExecutionID: "exec-duplicate", ScopeID: "scope-1", Task: "inspect"}); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("expected ErrAlreadyRunning, got %v", err)
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first execution failed: %v", err)
	}
}

func TestRuntimeTimeoutReturnsCancelled(t *testing.T) {
	runtime := New(fakeRunner{run: func(ctx context.Context, _ Request) (Result, error) {
		<-ctx.Done()
		return Result{}, ctx.Err()
	}})
	result, err := runtime.Execute(context.Background(), Request{ScopeID: "scope-1", Task: "inspect", Budget: Budget{Timeout: time.Millisecond}})
	if !errors.Is(err, context.DeadlineExceeded) || result.Status != StatusFailed || result.ErrorCode != "timeout" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
}

func TestRuntimeDoesNotTreatProviderTimeoutAsExecutionCancellation(t *testing.T) {
	runtime := New(fakeRunner{run: func(context.Context, Request) (Result, error) {
		return Result{Status: StatusFailed, ErrorCode: "provider_timeout", ErrorMessage: "provider response timed out"}, context.DeadlineExceeded
	}})
	result, err := runtime.Execute(context.Background(), Request{ScopeID: "scope-1", Task: "inspect"})
	if !errors.Is(err, context.DeadlineExceeded) || result.Status != StatusFailed || result.ErrorCode != "provider_timeout" {
		t.Fatalf("provider timeout result = %+v, err = %v", result, err)
	}
}

func TestDiagnosisFlushesBufferedTextWhileProviderIsIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var got []string
		recorded := func() string {
			mu.Lock()
			defer mu.Unlock()
			return strings.Join(got, ",")
		}
		req := Request{Purpose: PurposeDiagnosis, EventSink: func(e Event) error {
			mu.Lock()
			defer mu.Unlock()
			if e.Type == "assistant.delta" {
				got = append(got, e.Payload["text"].(string))
			} else {
				got = append(got, e.Type)
			}
			return nil
		}}
		l := newExecutionLifecycle(context.Background(), &Runtime{}, &req)
		send := func(text string) {
			t.Helper()
			if err := l.emit(Event{Type: "assistant.delta", Payload: map[string]any{"text": text}}); err != nil {
				t.Fatal(err)
			}
		}
		send("a")
		send("b")
		send("c")
		if recorded() != "a" {
			t.Fatal(recorded())
		}
		time.Sleep(51 * time.Millisecond)
		synctest.Wait()
		if recorded() != "a,bc" {
			t.Fatal(recorded())
		}
		send("d")
		if err := l.emit(Event{Type: "tool.started"}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if recorded() != "a,bc,d,tool.started" {
			t.Fatal(recorded())
		}
	})
}

func TestRuntimeStreamReturnsEvents(t *testing.T) {
	runtime := New(fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
		_ = request.EventSink(Event{Type: "assistant.delta", Payload: map[string]any{"text": "ok"}})
		return Result{Output: "ok"}, nil
	}})
	stream, err := runtime.Stream(context.Background(), Request{ScopeID: "scope-1", Task: "inspect"})
	if err != nil {
		t.Fatal(err)
	}
	var got []Event
	for event := range stream {
		got = append(got, event)
	}
	if len(got) != 3 || got[1].Type != "assistant.delta" || got[2].Type != "execution.completed" {
		t.Fatalf("unexpected stream: %+v", got)
	}
}

func TestInterruptedInspectionDraftAccess(t *testing.T) {
	for _, tc := range []struct {
		name       string
		allowed    bool
		storageErr error
		want       string
	}{
		{"allowed", true, nil, "draft"},
		{"revoked", false, nil, ""},
		{"not persisted", true, errors.New("write failed"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			runtime := New(fakeRunner{run: func(context.Context, Request) (Result, error) {
				cancel()
				return Result{Status: StatusCancelled, Output: "draft"}, context.Canceled
			}})
			req := Request{Purpose: PurposeInspection, RequireEvidenceStorage: true, EvidenceAccess: func(check context.Context, _ []EvidenceReference) map[string]bool {
				if check.Err() != nil {
					t.Fatal("used cancelled context")
				}
				return map[string]bool{"e1": tc.allowed}
			}}
			lifecycle := &executionLifecycle{evidence: []EvidenceReference{{ID: "e1", Status: StatusSucceeded}}, evidenceErr: tc.storageErr}
			result, err := runtime.executeAgentAndFinalize(ctx, req, lifecycle, func(Event) error { return nil })
			if err == nil || result.Output != tc.want || !tc.allowed && !errors.Is(err, authorization.ErrForbidden) {
				t.Fatal(result, err)
			}
		})
	}
}

func TestAutomaticExecutionIDsDoNotCollideAtSameInstant(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan string, 2)
		returned := make(chan error, 2)
		release := make(chan struct{})
		runtime := New(fakeRunner{run: func(_ context.Context, request Request) (Result, error) {
			started <- request.ExecutionID
			<-release
			return Result{Status: StatusSucceeded}, nil
		}})
		for range 2 {
			go func() {
				_, err := runtime.Execute(t.Context(), Request{ScopeID: "scope", Task: "wait"})
				returned <- err
			}()
		}
		synctest.Wait()
		close(release)
		for range 2 {
			if err := <-returned; err != nil {
				t.Fatalf("concurrent executions with generated IDs: %v", err)
			}
		}
		if first, second := <-started, <-started; first == "" || second == "" || first == second {
			t.Fatalf("execution IDs %q %q", first, second)
		}
	})
}
