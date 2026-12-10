package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Runtime struct {
	runner             Runner
	resolver           ContextResolver
	expertResolver     ExpertResolver
	plans              PlanResolver
	gateway            *PolicyGateway
	store              EventStore
	retriever          KnowledgeRetriever
	active             sync.Map
	executionSlotsOnce sync.Once
	executionSlots     chan struct{}
}

const maxConcurrentExecutions = 8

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

func (r *Runtime) Name() string { return "Engine" }

type skillCandidate struct {
	source         string
	reason         string
	id             string
	skillID        string
	skillVersionID string
}

type activatedSkill struct {
	source string
	plan   ExecutionPlan
}

func (r *Runtime) activateSkills(ctx context.Context, request *Request, sink EventSink) error {
	var catalog []BuiltinSkillSummary
	if request.SkillSelection != nil {
		request.SkillSelection.ResourceIDs = request.Context.ResourceIDs
	}
	if provider, ok := r.plans.(BuiltinSkillCatalog); ok && request.SkillSelection != nil {
		var err error
		catalog, err = provider.ListBuiltinSkills(ctx, request.ScopeID, *request.SkillSelection)
		if err != nil {
			return err
		}
		request.SkillSelection.Catalog = catalog
	}
	if request.SkillSelection != nil {
		selector, ok := r.plans.(BuiltinSkillSelector)
		if !ok {
			return errors.New("built-in skill selector is unavailable")
		}
		selected, err := selector.SelectBuiltinSkills(ctx, request.ScopeID, *request.SkillSelection)
		if err != nil {
			return err
		}
		request.AutomaticSkills = selected
	}
	candidates := make([]skillCandidate, 0, len(request.AutomaticSkills)+1)
	seenAutomatic := make(map[string]struct{}, len(request.AutomaticSkills))
	for _, item := range request.AutomaticSkills {
		if catalog != nil && !item.Preload {
			continue
		}
		id := strings.TrimSpace(item.ID)
		versionID := strings.TrimSpace(item.VersionID)
		identity := id
		if item.SkillID != "" {
			identity = item.SkillID
		}
		if _, exists := seenAutomatic[identity]; exists {
			_ = sink(Event{Type: "execution.skill.skipped", Status: StatusRunning, Payload: map[string]any{"source": "context", "id": id, "reason": "duplicate context skill"}})
			continue
		}
		seenAutomatic[identity] = struct{}{}
		candidates = append(candidates, skillCandidate{source: "context", skillID: item.SkillID, id: id, skillVersionID: versionID, reason: item.Reason})
	}
	if request.SkillID != "" || request.SkillVersionID != "" {
		candidates = append(candidates, skillCandidate{source: "user", reason: "用户指定的技能", skillID: request.SkillID, skillVersionID: request.SkillVersionID})
	}
	if request.ResolvedExpert != nil {
		for _, binding := range request.ResolvedExpert.SkillBindings {
			candidates = append(candidates, skillCandidate{source: "expert", reason: "专家绑定的技能", skillID: binding.SkillID, skillVersionID: binding.SkillVersionID})
		}
	}
	if request.ResolvedExpertGroup != nil {
		for _, member := range request.ResolvedExpertGroup.Members {
			for _, binding := range member.Expert.SkillBindings {
				candidates = append(candidates, skillCandidate{source: "expert", reason: "专家组成员绑定的技能", skillID: binding.SkillID, skillVersionID: binding.SkillVersionID})
			}
		}
	}
	// Explicit choices reserve budget before automatic candidates, without
	// changing the order in which their instructions are presented below.
	sort.SliceStable(candidates, func(i, j int) bool {
		priority := func(source string) int {
			if source == "user" {
				return 0
			}
			if source == "expert" {
				return 1
			}
			return 2
		}
		return priority(candidates[i].source) < priority(candidates[j].source)
	})
	if len(candidates) > 0 && r.plans == nil {
		return errors.New("execution plan resolver is unavailable")
	}

	activated := make([]activatedSkill, 0, len(candidates))
	seenSkills := make(map[string]struct{}, len(candidates))
	instructionBytes := 0
	for _, candidate := range candidates {
		var (
			plan ExecutionPlan
			err  error
		)
		if candidate.source == "context" && candidate.skillID == "" {
			resolver, ok := r.plans.(BuiltinPlanResolver)
			if !ok {
				return errors.New("built-in skill resolver is unavailable")
			}
			if candidate.skillVersionID == "" {
				plan, err = resolver.ResolveBuiltinPlan(ctx, request.ScopeID, candidate.id)
			} else if versionResolver, ok := r.plans.(BuiltinPlanVersionResolver); ok {
				plan, err = versionResolver.ResolveBuiltinPlanVersion(ctx, request.ScopeID, candidate.id, candidate.skillVersionID)
			} else {
				return errors.New("built-in skill version resolver is unavailable")
			}
		} else {
			plan, err = r.plans.ResolvePlan(ctx, request.ScopeID, candidate.skillID, candidate.skillVersionID)
		}
		if err != nil {
			return fmt.Errorf("resolve %s skill: %w", candidate.source, err)
		}
		if strings.TrimSpace(plan.SourceSkillID) == "" || strings.TrimSpace(plan.Instruction) == "" {
			return fmt.Errorf("%s skill plan is incomplete", candidate.source)
		}
		if _, exists := seenSkills[plan.SourceSkillID]; exists {
			_ = sink(Event{Type: "execution.skill.skipped", Status: StatusRunning, Payload: map[string]any{"source": candidate.source, "skill_id": plan.SourceSkillID, "skill_version_id": plan.SourceVersionID, "name": plan.Name, "reason": "higher-priority skill is already active"}})
			continue
		}
		if instructionBytes+len(plan.Instruction) > maxSkillInstructionBytes {
			if candidate.source != "context" {
				return fmt.Errorf("explicit skill instructions exceed the %d-byte budget", maxSkillInstructionBytes)
			}
			_ = sink(Event{Type: "execution.skill.skipped", Status: StatusRunning, Payload: map[string]any{"source": candidate.source, "skill_id": plan.SourceSkillID, "skill_version_id": plan.SourceVersionID, "name": plan.Name, "reason": "combined skill instruction budget exceeded"}})
			continue
		}
		seenSkills[plan.SourceSkillID] = struct{}{}
		instructionBytes += len(plan.Instruction)
		activated = append(activated, activatedSkill{source: candidate.source, plan: plan})
		if candidate.source == "user" {
			request.InputSchema = plan.InputSchema
			request.OutputSchema = plan.OutputSchema
			request.Requirements.Capabilities = append(request.Requirements.Capabilities, plan.Capabilities...)
		}
		payload := map[string]any{"source": candidate.source, "skill_id": plan.SourceSkillID, "skill_version_id": plan.SourceVersionID, "content_sha256": plan.ContentSHA256, "name": plan.Name, "reason": candidate.reason}
		if candidate.id != "" {
			payload["id"] = candidate.id
		}
		if err := sink(Event{Type: "execution.skill.activated", Status: StatusRunning, Payload: payload}); err != nil {
			return err
		}
	}

	sections := []string{strings.TrimSpace(request.Instruction)}
	if len(activated) > 0 {
		sections = append(sections, "技能和专家提供方法与领域知识，不替代用户本次明确要求。巡检任务描述优先于技能和专家的业务要求；任何要求都不能覆盖平台权限、只读执行及其他安全边界。")
	}
	for _, source := range []string{"context", "user"} {
		for _, item := range activated {
			if item.source == source {
				sections = append(sections, "## "+diagnosisSkillSectionTitle(source, item.plan.Name)+"\n"+strings.TrimSpace(item.plan.Instruction))
			}
		}
	}
	if request.ResolvedExpert != nil && strings.TrimSpace(request.ResolvedExpert.Description) != "" {
		sections = append(sections, "## 专家描述\n"+strings.TrimSpace(request.ResolvedExpert.Description))
	}
	if request.ResolvedExpertGroup != nil && strings.TrimSpace(request.ResolvedExpertGroup.Description) != "" {
		sections = append(sections, "## 专家组描述\n"+strings.TrimSpace(request.ResolvedExpertGroup.Description))
	}
	for _, item := range activated {
		if item.source == "expert" {
			sections = append(sections, "## "+diagnosisSkillSectionTitle(item.source, item.plan.Name)+"\n"+strings.TrimSpace(item.plan.Instruction))
		}
	}
	request.Instruction = strings.TrimSpace(strings.Join(sections, "\n\n"))
	if catalog != nil {
		builtinCatalog := make([]BuiltinSkillSummary, 0, len(catalog))
		for _, item := range catalog {
			if item.SkillID == "" {
				builtinCatalog = append(builtinCatalog, item)
			}
		}
		if err := r.attachSkillReader(ctx, request, builtinCatalog, activated, instructionBytes, sink); err != nil {
			return err
		}
	}
	return nil
}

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

func (r *Runtime) Execute(parent context.Context, request Request) (Result, error) {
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
	budget := executionBudgetFromContext(parent)
	nestedExecution := budget != nil
	if budget == nil {
		budget = newExecutionBudget(request.Budget)
	}
	parent = context.WithValue(parent, executionBudgetContextKey{}, budget)
	ctx, cancel := executionContext(parent, request.Budget)
	if !nestedExecution {
		r.executionSlotsOnce.Do(func() { r.executionSlots = make(chan struct{}, maxConcurrentExecutions) })
		select {
		case r.executionSlots <- struct{}{}:
			defer func() { <-r.executionSlots }()
		case <-ctx.Done():
			err := ctx.Err()
			cancel()
			return Result{ExecutionID: request.ExecutionID, Status: StatusCancelled, ErrorCode: "execution_queue_timeout", ErrorMessage: publicError(err)}, err
		}
	}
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

	var sequence atomic.Int64
	executionStartedAt := time.Now()
	var sinkMu sync.Mutex
	var sinkErrMu sync.Mutex
	var sinkErr error
	recordSinkErr := func(err error) {
		if err == nil {
			return
		}
		sinkErrMu.Lock()
		if sinkErr == nil {
			sinkErr = err
		}
		sinkErrMu.Unlock()
	}
	originalSink := request.EventSink
	sink := func(event Event) error {
		sinkMu.Lock()
		defer sinkMu.Unlock()
		if event.ExecutionID == "" {
			event.ExecutionID = request.ExecutionID
		}
		if event.Timestamp.IsZero() {
			event.Timestamp = time.Now().UTC()
		}
		event.ScopeID, event.ActorID = request.ScopeID, request.ActorID
		if event.Sequence <= 0 {
			event.Sequence = sequence.Add(1)
		} else {
			for {
				current := sequence.Load()
				next := event.Sequence
				if next <= current {
					next = current + 1
				}
				if sequence.CompareAndSwap(current, next) {
					event.Sequence = next
					break
				}
			}
		}
		if event.Payload == nil {
			event.Payload = make(map[string]any)
		}
		// Runtime owns the execution clock. Always replace a nested runner's
		// relative value so persisted/SSE events share the execution.started base.
		event.Payload["elapsed_ms"] = time.Since(executionStartedAt).Milliseconds()
		var persistenceErr error
		if r.store != nil {
			persistCtx, persistCancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			if err := r.store.AppendEvent(persistCtx, event); err != nil {
				persistenceErr = fmt.Errorf("persist Engine event: %w", err)
				recordSinkErr(persistenceErr)
			}
			persistCancel()
		}
		if originalSink == nil {
			return persistenceErr
		}
		if err := originalSink(event); err != nil {
			recordSinkErr(err)
			return err
		}
		return persistenceErr
	}
	request.EventSink = sink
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
	if request.Purpose != PurposeDiagnosis && request.Purpose != PurposeInspection && (request.SkillID != "" || request.SkillVersionID != "") {
		if r.plans == nil {
			return failedRuntimeResult(request, sink, "plan_unavailable", "execution plan resolver is unavailable")
		}
		plan, planErr := r.plans.ResolvePlan(ctx, request.ScopeID, request.SkillID, request.SkillVersionID)
		if planErr != nil {
			return failedRuntimeError(request, sink, "plan_resolution", planErr)
		}
		if strings.TrimSpace(plan.Instruction) == "" {
			return failedRuntimeResult(request, sink, "plan_invalid", "execution plan instruction is required")
		}
		request.Instruction = joinInstructions(plan.Instruction, request.Instruction)
		request.InputSchema = plan.InputSchema
		request.OutputSchema = plan.OutputSchema
		request.Requirements.Capabilities = append(request.Requirements.Capabilities, plan.Capabilities...)
		if err := sink(Event{Type: "execution.plan.resolved", Status: StatusRunning, Payload: map[string]any{"source_skill_id": plan.SourceSkillID, "source_version_id": plan.SourceVersionID, "content_sha256": plan.ContentSHA256, "name": plan.Name, "tool_count": len(plan.Tools), "tool_hint_count": len(plan.ToolHints)}}); err != nil {
			return failedRuntimeError(request, sink, "capability_reference", err)
		}
	}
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
				return failedRuntimeResult(request, sink, "expert_version_unavailable", "expert version resolver is unavailable")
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
	if request.ExpertGroupID != "" && request.ResolvedExpertGroup == nil {
		resolver, ok := r.expertResolver.(ExpertGroupResolver)
		if !ok {
			return failedRuntimeResult(request, sink, "expert_group_unavailable", "expert group resolver is unavailable")
		}
		var group ExpertGroup
		var groupErr error
		if request.ExpertGroupVersionID != "" {
			versionResolver, ok := r.expertResolver.(ExpertGroupVersionResolver)
			if !ok {
				return failedRuntimeResult(request, sink, "expert_group_version_unavailable", "expert group version resolver is unavailable")
			}
			group, groupErr = versionResolver.ResolveGroupVersion(ctx, request.ScopeID, request.ExpertGroupID, request.ExpertGroupVersionID)
		} else {
			group, groupErr = resolver.ResolveGroup(ctx, request.ScopeID, request.ExpertGroupID)
		}
		if groupErr != nil {
			return failedRuntimeError(request, sink, "expert_group_resolution", groupErr)
		}
		request.ResolvedExpertGroup = &group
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
				return failedRuntimeResult(request, sink, "skill_unavailable", "expert skill resolver is unavailable")
			}
			for _, binding := range bindings {
				skillPlan, skillErr := r.plans.ResolvePlan(ctx, request.ScopeID, binding.SkillID, binding.SkillVersionID)
				if skillErr != nil {
					return failedRuntimeError(request, sink, "skill_resolution", skillErr)
				}
				if strings.TrimSpace(skillPlan.Instruction) == "" {
					return failedRuntimeResult(request, sink, "skill_invalid", "expert skill instruction is empty")
				}
				request.Instruction = joinInstructions(request.Instruction, skillPlan.Instruction)
				if err := sink(Event{Type: "execution.skill.activated", Status: StatusRunning, Payload: map[string]any{"source": "expert", "skill_id": skillPlan.SourceSkillID, "skill_version_id": skillPlan.SourceVersionID, "content_sha256": skillPlan.ContentSHA256, "name": skillPlan.Name}}); err != nil {
					return failedRuntimeError(request, sink, "capability_reference", err)
				}
			}
		}
	}
	if request.ResolvedExpert != nil {
		if err := sink(Event{Type: "expert.resolved", Status: StatusRunning, Payload: map[string]any{"expert_id": request.ResolvedExpert.ExpertID, "expert_version_id": request.ResolvedExpert.ExpertVersionID, "revision": request.ResolvedExpert.Revision, "name": request.ResolvedExpert.Name, "version": request.ResolvedExpert.Version, "capabilities": request.ResolvedExpert.Capabilities, "allowed_tool_count": len(request.ResolvedExpert.AllowedTools)}}); err != nil {
			return failedRuntimeError(request, sink, "capability_reference", err)
		}
	}
	if request.ResolvedExpertGroup != nil {
		if err := sink(Event{Type: "expert_group.resolved", Status: StatusRunning, Payload: map[string]any{"expert_group_id": request.ResolvedExpertGroup.GroupID, "expert_group_version_id": request.ResolvedExpertGroup.ExpertGroupVersionID, "revision": request.ResolvedExpertGroup.Revision, "name": request.ResolvedExpertGroup.Name, "version": request.ResolvedExpertGroup.Version, "member_count": len(request.ResolvedExpertGroup.Members)}}); err != nil {
			return failedRuntimeError(request, sink, "capability_reference", err)
		}
	}
	appendAuxiliaryResources := func(resourceIDs, knowledgeBaseIDs []string) {
		seenResources := make(map[string]struct{}, len(request.Context.ResourceIDs)+len(resourceIDs))
		for _, id := range request.Context.ResourceIDs {
			seenResources[id] = struct{}{}
		}
		for _, id := range resourceIDs {
			if _, exists := seenResources[id]; !exists {
				request.Context.ResourceIDs = append(request.Context.ResourceIDs, id)
				seenResources[id] = struct{}{}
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
	if len(request.Context.KnowledgeBaseIDs) > 0 && r.retriever != nil {
		request.InternalTools = append(request.InternalTools, knowledgeSearchTool(r.retriever, request.ScopeID, request.Context.KnowledgeBaseIDs))
	}
	if request.Purpose == PurposeDiagnosis || request.Purpose == PurposeInspection {
		if err := r.activateSkills(ctx, &request, sink); err != nil {
			return failedRuntimeError(request, sink, "skill_activation", err)
		}
	}
	if r.resolver != nil && len(request.Context.ResourceIDs) > 0 {
		resolved, resolveErr := r.resolver.Resolve(ctx, request.Context)
		if resolveErr != nil {
			message := publicError(resolveErr)
			result := Result{ExecutionID: request.ExecutionID, Status: StatusFailed, ErrorCode: "context_resolution", ErrorMessage: message}
			_ = sink(Event{Type: "execution.failed", Status: StatusFailed, Payload: map[string]any{"error_code": result.ErrorCode, "error": result.ErrorMessage}})
			return result, resolveErr
		}
		request.ResolvedContext = &resolved
		defer resolved.close()
		if r.gateway != nil {
			request.ToolGateway = r.gateway
		}
		_ = sink(Event{Type: "context.loaded", Status: StatusRunning, Payload: map[string]any{"resource_count": len(request.ResolvedContext.Resources), "tool_count": len(request.ResolvedContext.Tools), "fact_count": len(request.ResolvedContext.Facts)}})
	}
	if len(request.InternalTools) > 0 {
		request.Requirements.Capabilities = append(request.Requirements.Capabilities, "tool_calling")
	}

	var result Result
	var err error
	if streaming, ok := r.runner.(StreamingRunner); ok && request.Stream {
		result, err = streaming.RunStream(ctx, request, sink)
	} else {
		result, err = r.runner.Run(ctx, request)
	}
	if err != nil {
		sinkErrMu.Lock()
		eventErr := sinkErr
		sinkErrMu.Unlock()
		if eventErr != nil {
			result.ExecutionID, result.Status, result.ErrorCode = request.ExecutionID, StatusFailed, "event_sink"
			result.ErrorMessage = publicError(eventErr)
			_ = sink(Event{Type: "execution.failed", Status: StatusFailed, Payload: map[string]any{"error_code": result.ErrorCode, "error": result.ErrorMessage}})
			return result, eventErr
		}
		status, code := result.Status, result.ErrorCode
		if status != StatusCancelled && status != StatusFailed {
			status = StatusFailed
		}
		if code == "" {
			code = "runtime"
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			status, code = StatusCancelled, "timeout"
		} else if errors.Is(ctx.Err(), context.Canceled) {
			status, code = StatusCancelled, "cancelled"
		}
		result.ExecutionID, result.Status, result.ErrorCode = request.ExecutionID, status, code
		if strings.TrimSpace(result.ErrorMessage) == "" {
			result.ErrorMessage = publicError(err)
		} else {
			result.ErrorMessage = publicError(errors.New(result.ErrorMessage))
		}
		eventType := "execution.failed"
		if status == StatusCancelled {
			eventType = "execution.cancelled"
		}
		_ = sink(Event{Type: eventType, Status: status, Payload: map[string]any{"error_code": code, "error": result.ErrorMessage}})
		return result, err
	}
	sinkErrMu.Lock()
	eventErr := sinkErr
	sinkErrMu.Unlock()
	if eventErr != nil {
		result.ExecutionID, result.Status, result.ErrorCode = request.ExecutionID, StatusFailed, "event_sink"
		result.ErrorMessage = publicError(eventErr)
		_ = sink(Event{Type: "execution.failed", Status: StatusFailed, Payload: map[string]any{"error_code": result.ErrorCode, "error": result.ErrorMessage}})
		return result, eventErr
	}
	if err := ctx.Err(); err != nil {
		result.ExecutionID, result.Status, result.ErrorCode, result.ErrorMessage = request.ExecutionID, StatusCancelled, "cancelled", publicError(err)
		_ = sink(Event{Type: "execution.cancelled", Status: StatusCancelled, Payload: map[string]any{"error": publicError(err)}})
		return result, err
	}
	result.ExecutionID = request.ExecutionID
	if result.Status == "" {
		result.Status = StatusSucceeded
	}
	if result.Status == StatusFailed {
		_ = sink(Event{Type: "execution.failed", Status: result.Status, Payload: map[string]any{
			"error_code": result.ErrorCode, "error": result.ErrorMessage,
			"tool_call_count": result.ToolCallCount, "total_tokens": result.TotalTokens,
		}})
	} else if result.Status == StatusCancelled {
		_ = sink(Event{Type: "execution.cancelled", Status: result.Status, Payload: map[string]any{
			"error_code": result.ErrorCode, "error": result.ErrorMessage,
			"tool_call_count": result.ToolCallCount, "total_tokens": result.TotalTokens,
		}})
	} else {
		_ = sink(Event{Type: "execution.completed", Status: result.Status, Payload: map[string]any{"tool_call_count": result.ToolCallCount, "total_tokens": result.TotalTokens}})
	}
	return result, nil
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
