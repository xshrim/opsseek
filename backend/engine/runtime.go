package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"opsseek/backend/observability"
)

type Runtime struct {
	runner         Runner
	resolver       ContextResolver
	expertResolver ExpertResolver
	plans          PlanResolver
	gateway        *PolicyGateway
	store          EventStore
	retriever      KnowledgeRetriever
	active         sync.Map
	admissionOnce  sync.Once
	admission      *executionAdmission
	maxConcurrency int
}

const defaultMaxConcurrentExecutions = 16

const (
	maxSkillInstructionBytes = 32 << 10
)

type activeExecution struct{ cancel context.CancelFunc }

func New(runner Runner) *Runtime { return &Runtime{runner: runner} }

func NewWithContext(runner Runner, resolver ContextResolver, gateway *PolicyGateway) *Runtime {
	return &Runtime{runner: runner, resolver: resolver, gateway: gateway}
}

func NewWithContextAndStore(runner Runner, resolver ContextResolver, gateway *PolicyGateway, store EventStore) *Runtime {
	return &Runtime{runner: runner, resolver: resolver, gateway: gateway, store: store}
}

// WithExpertResolver attaches the independent expert resolver
// resolver without changing the existing constructor signatures.
func (r *Runtime) WithExpertResolver(resolver ExpertResolver) *Runtime {
	r.expertResolver = resolver
	return r
}

// ResolveExpert lets business orchestrators select an authorized expert without executing it.
func (r *Runtime) ResolveExpert(ctx context.Context, scopeID, expertID string) (Expert, error) {
	if r.expertResolver == nil {
		return Expert{}, errors.New("expert resolver is unavailable")
	}
	return r.expertResolver.Resolve(ctx, scopeID, expertID)
}

func (r *Runtime) ResolveExpertVersion(ctx context.Context, scopeID, expertID, versionID string) (Expert, error) {
	resolver, ok := r.expertResolver.(ExpertVersionResolver)
	if !ok {
		return Expert{}, errors.New("expert version resolver is unavailable")
	}
	return resolver.ResolveVersion(ctx, scopeID, expertID, versionID)
}

func (r *Runtime) ResolveExpertGroup(ctx context.Context, scopeID, groupID string) (ExpertGroup, error) {
	resolver, ok := r.expertResolver.(ExpertGroupResolver)
	if !ok {
		return ExpertGroup{}, errors.New("expert group resolver is unavailable")
	}
	return resolver.ResolveGroup(ctx, scopeID, groupID)
}

func (r *Runtime) ResolveExpertGroupVersion(ctx context.Context, scopeID, groupID, versionID string) (ExpertGroup, error) {
	resolver, ok := r.expertResolver.(ExpertGroupVersionResolver)
	if !ok {
		return ExpertGroup{}, errors.New("expert group version resolver is unavailable")
	}
	return resolver.ResolveGroupVersion(ctx, scopeID, groupID, versionID)
}

// WithPlanResolver attaches a side-effect-free source of execution plans.
// The resolver supplies prompt/tool/schema inputs; Engine still performs
// the only model and tool execution.
func (r *Runtime) WithPlanResolver(resolver PlanResolver) *Runtime {
	r.plans = resolver
	return r
}

func (r *Runtime) WithKnowledgeRetriever(retriever KnowledgeRetriever) *Runtime {
	r.retriever = retriever
	return r
}

// WithMaxConcurrency sets the per-replica execution-tree limit.
func (r *Runtime) WithMaxConcurrency(limit int) *Runtime {
	if limit > 0 {
		r.maxConcurrency = limit
	}
	return r
}

func (r *Runtime) ensureAdmission() *executionAdmission {
	r.admissionOnce.Do(func() {
		limit := r.maxConcurrency
		if limit <= 0 {
			limit = defaultMaxConcurrentExecutions
		}
		r.admission = newExecutionAdmission(limit)
	})
	return r.admission
}

func (r *Runtime) Name() string { return "Engine" }

func diagnosisSkillSectionTitle(source, name string) string {
	label := map[string]string{"context": "平台上下文技能", "user": "用户选择的技能", "expert": "专家绑定技能"}[source]
	if strings.TrimSpace(name) == "" {
		return label
	}
	return label + "：" + strings.TrimSpace(name)
}

func joinInstructions(parts ...string) string {
	sections := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			sections = append(sections, part)
		}
	}
	return strings.Join(sections, "\n\n")
}

func (r *Runtime) Execute(parent context.Context, request Request) (result Result, err error) {
	if err := request.Normalize(); err != nil {
		return Result{}, err
	}
	if r.runner == nil {
		return Result{}, ErrRunnerUnavailable
	}
	if parent == nil {
		parent = context.Background()
	}
	if request.ExecutionID == "" {
		request.ExecutionID = fmt.Sprintf("exec-%d", time.Now().UnixNano())
	}
	traceCtx, executionTrace := observability.StartExecution(parent, string(request.Purpose),
		attribute.String("opsseek.execution.id", request.ExecutionID),
		attribute.String("opsseek.execution.purpose", string(request.Purpose)),
		attribute.String("opsseek.scope.id", request.ScopeID),
		attribute.String("opsseek.actor.id", request.ActorID),
		attribute.String("opsseek.provider.id", request.ProviderID),
		attribute.String("opsseek.model", request.ModelName),
	)
	defer func() { executionTrace.End(err) }()
	parent = traceCtx
	permit, nestedExecution := parent.Value(admissionContextKey{}).(admissionPermit)
	nestedExecution = nestedExecution && permit.runtime == r
	var release func()
	if !nestedExecution {
		waitStarted := time.Now()
		var err error
		parent, release, err = r.AcquireExecution(parent)
		waitDuration := time.Since(waitStarted)
		observability.RecordEngineSlotWait(parent, waitDuration, map[bool]string{true: "acquired", false: "rejected"}[err == nil])
		capacity, active, queued := r.AdmissionStats()
		executionTrace.SetAttributes(
			attribute.Int64("opsseek.engine.slot.wait_ms", waitDuration.Milliseconds()),
			attribute.Int("opsseek.engine.slot.capacity", capacity),
			attribute.Int("opsseek.engine.slot.active", active),
			attribute.Int("opsseek.engine.slot.queued", queued),
		)
		if err != nil {
			code, status := "execution_admission", StatusFailed
			switch {
			case errors.Is(err, context.DeadlineExceeded):
				code, status = "execution_queue_timeout", StatusCancelled
			case errors.Is(err, context.Canceled):
				code, status = "cancelled", StatusCancelled
			case errors.Is(err, ErrExecutionQueueFull):
				code = "execution_queue_full"
			case errors.Is(err, ErrAlreadyRunning):
				code = "execution_conflict"
			}
			return Result{ExecutionID: request.ExecutionID, Status: status, ErrorCode: code, ErrorMessage: publicError(err)}, err
		}
		defer release()
	}
	parent = WithExecutionBudget(parent, request.Budget)
	ctx, cancel := executionContext(parent, request.Budget)
	if _, loaded := r.active.LoadOrStore(request.ExecutionID, activeExecution{cancel: cancel}); loaded {
		cancel()
		return Result{}, ErrAlreadyRunning
	}
	defer func() {
		cancel()
		r.active.Delete(request.ExecutionID)
	}()
	if access, ok := r.store.(ExecutionAccessStore); ok {
		if err := access.EnsureExecution(ctx, request); err != nil {
			return Result{ExecutionID: request.ExecutionID, Status: StatusFailed, ErrorCode: "execution_access", ErrorMessage: publicError(err)}, err
		}
	}
	stopCancellationWatch := r.watchExecutionCancellation(request.ExecutionID, cancel)
	defer stopCancellationWatch()

	lifecycle := newExecutionLifecycle(ctx, r, &request)
	lifecycle.trace = executionTrace
	ctx = lifecycle.ctx
	sink := lifecycle.emit
	evidenceOnUse := request.Purpose == PurposeDiagnosis && request.EvidenceSink != nil && !request.RequireEvidence
	if request.RequireEvidence || evidenceOnUse {
		contract := evidenceOutputContract
		if request.Purpose == PurposeDiagnosis && request.Profile == ProfileInteractive {
			contract = diagnosisSourceGuidance
		}
		if evidenceOnUse {
			contract = "普通对话照常回答。使用工具或知识检索时遵循以下规则。\n" + contract
		}
		request.Instruction = joinInstructions(request.Instruction, contract)
		request.deferCompletion = true
	}
	// Keep the gateway available to the runner even when no context resources
	// were resolved. Besides normal tool dispatch, it owns the optional audit
	// sink used to record unknown or argument-invalid tool attempts.
	if r.gateway != nil {
		request.ToolGateway = r.gateway
	}
	if err := sink(Event{Type: "execution.started", Status: StatusRunning, Payload: map[string]any{"profile": request.Profile}}); err != nil {
		// Do not execute model or tool side effects when the durable event path
		// is already unavailable. A run without an auditable start cannot be
		// reported as successful or safely resumed.
		result := Result{ExecutionID: request.ExecutionID, Status: StatusFailed, ErrorCode: "event_sink", ErrorMessage: publicError(err)}
		_ = sink(Event{Type: "execution.failed", Status: StatusFailed, Payload: map[string]any{"error_code": result.ErrorCode, "error": result.ErrorMessage}})
		return result, err
	}
	stageCtx, endStage := executionTrace.Stage(ctx, "capability_resolution")
	result, stageErr := r.resolveExecutionCapabilities(stageCtx, &request, sink)
	endStage(stageErr)
	if stageErr != nil {
		return result, stageErr
	}
	stageCtx, endStage = executionTrace.Stage(ctx, "knowledge_preparation")
	result, stageErr = r.prepareKnowledgeContext(stageCtx, &request, sink)
	endStage(stageErr)
	if stageErr != nil {
		return result, stageErr
	}
	if request.Purpose == PurposeDiagnosis || request.Purpose == PurposeInspection {
		stageCtx, endStage = executionTrace.Stage(ctx, "skill_activation")
		stageErr = r.activateSkills(stageCtx, &request, sink)
		endStage(stageErr)
		if stageErr != nil {
			return failedRuntimeError(request, sink, "skill_activation", stageErr)
		}
	}
	stageCtx, endStage = executionTrace.Stage(ctx, "resource_context_resolution")
	closeContext, result, setupErr := r.resolveResourceContext(stageCtx, &request, sink)
	endStage(setupErr)
	if setupErr != nil {
		return result, setupErr
	}
	if closeContext != nil {
		defer closeContext()
	}
	if len(request.InternalTools) > 0 {
		request.Requirements.Capabilities = append(request.Requirements.Capabilities, "tool_calling")
	}

	stageCtx, endStage = executionTrace.Stage(ctx, "agent_execution")
	result, err = r.executeAgentAndFinalize(stageCtx, request, lifecycle, sink, evidenceOnUse)
	endStage(err)
	return result, err
}

func (r *Runtime) resolveResourceContext(ctx context.Context, request *Request, sink EventSink) (func(), Result, error) {
	if request.Context.DynamicResources && r.resolver != nil && (len(request.Context.ResourceIDs) > 0 || slices.ContainsFunc(request.InternalTools, func(item Tool) bool { return item.Definition().Source == "diagnosis-scope" })) {
		cleanup, err := r.setupDynamicContext(ctx, request)
		if err != nil {
			result, setupErr := failedRuntimeError(*request, sink, "context_resolution", err)
			return nil, result, setupErr
		}
		return cleanup, Result{}, nil
	}
	if r.resolver == nil || len(request.Context.ResourceIDs) == 0 {
		return nil, Result{}, nil
	}
	resolved, err := r.resolver.Resolve(ctx, request.Context)
	if err != nil {
		message := publicError(err)
		result := Result{ExecutionID: request.ExecutionID, Status: StatusFailed, ErrorCode: "context_resolution", ErrorMessage: message}
		_ = sink(Event{Type: "execution.failed", Status: StatusFailed, Payload: map[string]any{"error_code": result.ErrorCode, "error": result.ErrorMessage}})
		return nil, result, err
	}
	request.ResolvedContext = &resolved
	if r.gateway != nil {
		request.ToolGateway = r.gateway
	}
	if err := sink(Event{Type: "context.loaded", Status: StatusRunning, Payload: map[string]any{
		"resource_count": len(request.ResolvedContext.Resources),
		"tool_count":     len(request.ResolvedContext.Tools),
		"fact_count":     len(request.ResolvedContext.Facts),
	}}); err != nil {
		resolved.close()
		failure, failErr := failedRuntimeError(*request, sink, "event_sink", err)
		return nil, failure, failErr
	}
	return resolved.close, Result{}, nil
}

func (r *Runtime) prepareKnowledgeContext(ctx context.Context, request *Request, sink EventSink) (Result, error) {
	appendAuxiliaryResources := func(resourceIDs, knowledgeBaseIDs []string) {
		seenResources := make(map[string]struct{}, len(request.Context.ResourceIDs)+len(resourceIDs))
		for _, id := range request.Context.ResourceIDs {
			seenResources[id] = struct{}{}
		}
		if !request.Context.RequireCoverage && !request.RestrictTools {
			for _, id := range resourceIDs {
				if _, exists := seenResources[id]; !exists {
					request.Context.ResourceIDs = append(request.Context.ResourceIDs, id)
					seenResources[id] = struct{}{}
				}
			}
		}
		seenKnowledgeBases := make(map[string]struct{}, len(request.Context.KnowledgeBaseIDs)+len(knowledgeBaseIDs))
		for _, id := range request.Context.KnowledgeBaseIDs {
			seenKnowledgeBases[id] = struct{}{}
		}
		for _, id := range knowledgeBaseIDs {
			if _, exists := seenKnowledgeBases[id]; !exists {
				request.Context.KnowledgeBaseIDs = append(request.Context.KnowledgeBaseIDs, id)
				seenKnowledgeBases[id] = struct{}{}
			}
		}
	}
	if request.ResolvedExpert != nil {
		appendAuxiliaryResources(request.ResolvedExpert.AuxiliaryResourceIDs, request.ResolvedExpert.KnowledgeBaseIDs)
	}
	if request.ResolvedExpertGroup != nil {
		appendAuxiliaryResources(request.ResolvedExpertGroup.AuxiliaryResourceIDs, request.ResolvedExpertGroup.KnowledgeBaseIDs)
		for _, member := range request.ResolvedExpertGroup.Members {
			appendAuxiliaryResources(member.Expert.AuxiliaryResourceIDs, member.Expert.KnowledgeBaseIDs)
		}
	}
	if len(request.Context.KnowledgeBaseIDs) > 0 && !request.RestrictTools {
		available := r.availableKnowledgeBases(ctx, request.ScopeID, request.Context.KnowledgeBaseIDs)
		if len(available) > 0 {
			request.InternalTools = append(request.InternalTools, knowledgeSearchTool(r.retriever, request.ScopeID, request.ExecutionID, available, request.EvidenceSink))
		}
		if unavailable := len(request.Context.KnowledgeBaseIDs) - len(available); unavailable > 0 {
			request.Instruction = joinInstructions(request.Instruction, "部分关联知识库在本轮不可用。若回答依赖这些知识，请在待核实项说明。")
			if err := sink(Event{Type: "knowledge.unavailable", Status: StatusRunning, Payload: map[string]any{"unavailable_count": unavailable}}); err != nil {
				return failedRuntimeError(*request, sink, "event_sink", err)
			}
		}
	}
	return Result{}, nil
}

func (r *Runtime) availableKnowledgeBases(ctx context.Context, scopeID string, ids []string) []string {
	if r.retriever == nil || r.resolver == nil || len(ids) == 0 {
		return nil
	}
	resolved, err := r.resolver.Resolve(ctx, ContextRequest{
		ResourceIDs: ids, MetadataOnly: true,
		AllowedKinds: []string{"KnowledgeBase"}, RestrictKinds: true,
	})
	defer resolved.close()
	if err != nil {
		return nil
	}
	available := make(map[string]struct{}, len(resolved.Resources))
	for _, item := range resolved.Resources {
		if item.Status == "active" && item.ScopeID == scopeID {
			available[item.ID] = struct{}{}
		}
	}
	ordered := make([]string, 0, len(available))
	for _, id := range ids {
		if _, ok := available[id]; ok {
			ordered = append(ordered, id)
			delete(available, id)
		}
	}
	return ordered
}

func (r *Runtime) resolveExecutionCapabilities(ctx context.Context, request *Request, sink EventSink) (Result, error) {
	if request.Purpose != PurposeDiagnosis && request.Purpose != PurposeInspection && (request.SkillID != "" || request.SkillVersionID != "") {
		if r.plans == nil {
			return failedRuntimeResult(*request, sink, "plan_unavailable", "execution plan resolver is unavailable")
		}
		started := time.Now()
		plan, planErr := r.plans.ResolvePlan(ctx, request.ScopeID, request.SkillID, request.SkillVersionID)
		if planErr != nil {
			return failedRuntimeError(*request, sink, "plan_resolution", planErr)
		}
		if strings.TrimSpace(plan.Instruction) == "" {
			return failedRuntimeResult(*request, sink, "plan_invalid", "execution plan instruction is required")
		}
		request.Instruction = joinInstructions(plan.Instruction, request.Instruction)
		request.InputSchema = plan.InputSchema
		request.OutputSchema = plan.OutputSchema
		request.Requirements.Capabilities = append(request.Requirements.Capabilities, plan.Capabilities...)
		if err := sink(Event{Type: "execution.plan.resolved", Status: StatusRunning, Payload: map[string]any{"duration_us": time.Since(started).Microseconds(), "source_skill_id": plan.SourceSkillID, "source_version_id": plan.SourceVersionID, "content_sha256": plan.ContentSHA256, "name": plan.Name, "tool_count": len(plan.Tools), "tool_hint_count": len(plan.ToolHints)}}); err != nil {
			return failedRuntimeError(*request, sink, "capability_reference", err)
		}
	}
	started := time.Now()
	if request.ExpertID != "" && request.ResolvedExpert == nil {
		if r.expertResolver == nil {
			result := Result{ExecutionID: request.ExecutionID, Status: StatusFailed, ErrorCode: "expert_unavailable", ErrorMessage: "expert resolver is unavailable"}
			_ = sink(Event{Type: "execution.failed", Status: StatusFailed, Payload: map[string]any{"error_code": result.ErrorCode, "error": result.ErrorMessage}})
			return result, errors.New(result.ErrorMessage)
		}
		var profile Expert
		var profileErr error
		if request.ExpertVersionID != "" {
			resolver, ok := r.expertResolver.(ExpertVersionResolver)
			if !ok {
				return failedRuntimeResult(*request, sink, "expert_version_unavailable", "expert version resolver is unavailable")
			}
			profile, profileErr = resolver.ResolveVersion(ctx, request.ScopeID, request.ExpertID, request.ExpertVersionID)
		} else {
			profile, profileErr = r.expertResolver.Resolve(ctx, request.ScopeID, request.ExpertID)
		}
		if profileErr != nil {
			message := publicError(profileErr)
			result := Result{ExecutionID: request.ExecutionID, Status: StatusFailed, ErrorCode: "expert_resolution", ErrorMessage: message}
			_ = sink(Event{Type: "execution.failed", Status: StatusFailed, Payload: map[string]any{"error_code": result.ErrorCode, "error": result.ErrorMessage}})
			return result, profileErr
		}
		request.ResolvedExpert = &profile
	}
	if request.ResolvedExpert != nil {
		if err := sink(Event{Type: "expert.resolved", Status: StatusRunning, Payload: map[string]any{"resolution_us": time.Since(started).Microseconds(), "expert_id": request.ResolvedExpert.ExpertID, "expert_version_id": request.ResolvedExpert.ExpertVersionID, "revision": request.ResolvedExpert.Revision, "name": request.ResolvedExpert.Name, "version": request.ResolvedExpert.Version, "capabilities": request.ResolvedExpert.Capabilities, "allowed_tool_count": len(request.ResolvedExpert.AllowedTools)}}); err != nil {
			return failedRuntimeError(*request, sink, "capability_reference", err)
		}
	}
	started = time.Now()
	if request.ExpertGroupID != "" && request.ResolvedExpertGroup == nil {
		resolver, ok := r.expertResolver.(ExpertGroupResolver)
		if !ok {
			return failedRuntimeResult(*request, sink, "expert_group_unavailable", "expert group resolver is unavailable")
		}
		var group ExpertGroup
		var groupErr error
		if request.ExpertGroupVersionID != "" {
			versionResolver, ok := r.expertResolver.(ExpertGroupVersionResolver)
			if !ok {
				return failedRuntimeResult(*request, sink, "expert_group_version_unavailable", "expert group version resolver is unavailable")
			}
			group, groupErr = versionResolver.ResolveGroupVersion(ctx, request.ScopeID, request.ExpertGroupID, request.ExpertGroupVersionID)
		} else {
			group, groupErr = resolver.ResolveGroup(ctx, request.ScopeID, request.ExpertGroupID)
		}
		if groupErr != nil {
			return failedRuntimeError(*request, sink, "expert_group_resolution", groupErr)
		}
		request.ResolvedExpertGroup = &group
	}
	if request.ResolvedExpertGroup != nil {
		if err := sink(Event{Type: "expert_group.resolved", Status: StatusRunning, Payload: map[string]any{"resolution_us": time.Since(started).Microseconds(), "expert_group_id": request.ResolvedExpertGroup.GroupID, "expert_group_version_id": request.ResolvedExpertGroup.ExpertGroupVersionID, "revision": request.ResolvedExpertGroup.Revision, "name": request.ResolvedExpertGroup.Name, "version": request.ResolvedExpertGroup.Version, "member_count": len(request.ResolvedExpertGroup.Members)}}); err != nil {
			return failedRuntimeError(*request, sink, "capability_reference", err)
		}
	}
	if request.Purpose != PurposeDiagnosis && request.Purpose != PurposeInspection && request.ResolvedExpertGroup != nil && strings.TrimSpace(request.ResolvedExpertGroup.Description) != "" {
		request.Instruction = joinInstructions(request.ResolvedExpertGroup.Description, request.Instruction)
	}
	if request.Purpose != PurposeDiagnosis && request.Purpose != PurposeInspection && request.ResolvedExpert != nil && strings.TrimSpace(request.ResolvedExpert.Description) != "" {
		request.Instruction = joinInstructions(request.ResolvedExpert.Description, request.Instruction)
	}
	if request.Purpose != PurposeDiagnosis && request.Purpose != PurposeInspection {
		bindings := []SkillBinding(nil)
		if request.ResolvedExpert != nil {
			bindings = append(bindings, request.ResolvedExpert.SkillBindings...)
		}
		if request.ResolvedExpertGroup != nil {
			for _, member := range request.ResolvedExpertGroup.Members {
				bindings = append(bindings, member.Expert.SkillBindings...)
			}
		}
		if len(bindings) > 0 {
			if r.plans == nil {
				return failedRuntimeResult(*request, sink, "skill_unavailable", "expert skill resolver is unavailable")
			}
			for _, binding := range bindings {
				started := time.Now()
				skillPlan, skillErr := r.plans.ResolvePlan(ctx, request.ScopeID, binding.SkillID, binding.SkillVersionID)
				if skillErr != nil {
					return failedRuntimeError(*request, sink, "skill_resolution", skillErr)
				}
				if strings.TrimSpace(skillPlan.Instruction) == "" {
					return failedRuntimeResult(*request, sink, "skill_invalid", "expert skill instruction is empty")
				}
				request.Instruction = joinInstructions(request.Instruction, skillPlan.Instruction)
				if err := emitSkillActivated(sink, skillCandidate{source: "expert", started: started}, skillPlan); err != nil {
					return failedRuntimeError(*request, sink, "capability_reference", err)
				}
			}
		}
	}
	return Result{}, nil
}
func executionContext(parent context.Context, budget Budget) (context.Context, context.CancelFunc) {
	if budget.NoExecutionTimeout {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, budget.Timeout)
}

func intersectResourceIDs(requested, allowed []string) []string {
	if len(allowed) == 0 {
		return []string{}
	}
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, id := range allowed {
		if id = strings.TrimSpace(id); id != "" {
			allowedSet[id] = struct{}{}
		}
	}
	result := make([]string, 0, len(requested))
	for _, id := range requested {
		if _, ok := allowedSet[id]; ok {
			result = append(result, id)
		}
	}
	return result
}

func resourceKindMatches(expected, actual string) bool {
	normalize := func(value string) string {
		value = strings.ToLower(strings.TrimSpace(value))
		switch value {
		case "postgres", "postgresql":
			return "postgresql"
		case "k8s", "kubernetes":
			return "kubernetes"
		default:
			return value
		}
	}
	return normalize(expected) == normalize(actual)
}

func (r *Runtime) Stream(ctx context.Context, request Request) (<-chan Event, error) {
	if err := request.Normalize(); err != nil {
		return nil, err
	}
	if r.runner == nil {
		return nil, ErrRunnerUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	events := make(chan Event, 32)
	original := request.EventSink
	request.Stream = true
	request.EventSink = func(event Event) error {
		if original != nil {
			if err := original(event); err != nil {
				return err
			}
		}
		select {
		case events <- event:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	go func() {
		defer close(events)
		_, _ = r.Execute(ctx, request)
	}()
	return events, nil
}

func (r *Runtime) Cancel(_ context.Context, executionID string) error {
	value, active := r.active.Load(executionID)
	if active {
		value.(activeExecution).cancel()
	}
	if store, ok := r.store.(ExecutionCancellationStore); ok {
		if err := store.RequestExecutionCancel(context.Background(), executionID); err != nil {
			if active {
				return nil
			}
			return err
		}
		return nil
	}
	if active {
		return nil
	}
	return fmt.Errorf("execution %q is not running", executionID)
}

func (r *Runtime) watchExecutionCancellation(executionID string, cancel context.CancelFunc) func() {
	store, ok := r.store.(ExecutionCancellationStore)
	if !ok {
		return func() {}
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				checkCtx, checkCancel := context.WithTimeout(ctx, time.Second)
				requested, err := store.ExecutionCancelRequested(checkCtx, executionID)
				checkCancel()
				if err == nil && requested {
					cancel()
					return
				}
			}
		}
	}()
	return func() {
		stop()
		<-done
	}
}

func failedRuntimeResult(request Request, sink EventSink, code, message string) (Result, error) {
	result := Result{ExecutionID: request.ExecutionID, Status: StatusFailed, ErrorCode: code, ErrorMessage: message}
	_ = sink(Event{Type: "execution.failed", Status: StatusFailed, Payload: map[string]any{"error_code": code, "error": message}})
	return result, errors.New(message)
}

func failedRuntimeError(request Request, sink EventSink, code string, err error) (Result, error) {
	if err == nil {
		return failedRuntimeResult(request, sink, code, "execution plan resolution failed")
	}
	message := publicError(err)
	result := Result{ExecutionID: request.ExecutionID, Status: StatusFailed, ErrorCode: code, ErrorMessage: message}
	_ = sink(Event{Type: "execution.failed", Status: StatusFailed, Payload: map[string]any{"error_code": code, "error": message}})
	return result, err
}
