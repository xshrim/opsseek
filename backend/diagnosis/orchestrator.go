package diagnosis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/resource"
)

type Orchestrator struct {
	*Service
	engine        engine.Engine
	timeout       time.Duration
	leaseOwner    string
	workerCtx     context.Context
	authorization interface {
		ExecutionContext(context.Context, authorization.Subject, authorization.Permission, string) (context.Context, error)
	}
	maxSubagents        int
	subagentConcurrency int
}

// This is shared by the main agent and every child agent in one diagnosis run.
const diagnosisMaxToolCalls = 256

type diagnosticScopeContextReader interface {
	DiagnosticScopeContext(context.Context, string) (application.DiagnosticScopeContext, error)
}

func (o *Orchestrator) WithSubagentLimits(maxTasks, concurrency int) *Orchestrator {
	if maxTasks > 0 && maxTasks <= 128 {
		o.maxSubagents = maxTasks
	}
	if concurrency > 0 && concurrency <= 16 {
		o.subagentConcurrency = concurrency
	}
	return o
}

func NewOrchestrator(service *Service, engine engine.Engine, timeout time.Duration) *Orchestrator {
	return &Orchestrator{Service: service, engine: engine, timeout: timeout, leaseOwner: fmt.Sprintf("api-%d", time.Now().UnixNano())}
}

func (o *Orchestrator) WithAuthorization(service interface {
	ExecutionContext(context.Context, authorization.Subject, authorization.Permission, string) (context.Context, error)
}) *Orchestrator {
	o.authorization = service
	return o
}

// StartRecoveryWorker polls durable queued and lease-expired sessions. Every
// API replica may run this loop; PostgreSQL session leases select one owner.
func (o *Orchestrator) StartRecoveryWorker(ctx context.Context) {
	o.workerCtx = ctx
	go o.recoveryLoop(ctx)
}

func (o *Orchestrator) recoveryLoop(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		o.recoverPending(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (o *Orchestrator) recoverPending(ctx context.Context) {
	store, ok := o.store.(RunLeaseStore)
	if !ok || o.engine == nil {
		return
	}
	ids, err := store.RecoverableRuns(ctx, 100)
	if err != nil {
		return
	}
	for _, id := range ids {
		o.launch(ctx, id)
	}
}

func (o *Orchestrator) Start(ctx context.Context, input StartInput) (Session, error) {
	session, err := o.Service.Start(ctx, input)
	if err != nil {
		return Session{}, err
	}
	o.launch(context.WithoutCancel(ctx), session.ID)
	return session, nil
}

func (o *Orchestrator) Ask(ctx context.Context, sessionID, content string) (Message, error) {
	return o.AskMessage(ctx, sessionID, AppendMessageInput{Content: content})
}

func (o *Orchestrator) AskMessage(ctx context.Context, sessionID string, input AppendMessageInput) (Message, error) {
	message, err := o.Service.AskMessage(ctx, sessionID, input)
	if err != nil {
		return Message{}, err
	}
	o.launch(context.WithoutCancel(ctx), strings.TrimSpace(sessionID))
	return message, nil
}

// Cancel stops the active Engine execution for a diagnosis session.
func (o *Orchestrator) Cancel(ctx context.Context, sessionID string) error {
	if o.engine == nil {
		return errors.New("Engine is unavailable")
	}
	session, err := o.store.Get(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return err
	}
	if err := ensureSessionOwner(ctx, session); err != nil {
		return err
	}
	runs, err := o.store.Runs(ctx, session.ID)
	if err != nil {
		return err
	}
	for index := len(runs) - 1; index >= 0; index-- {
		if runs[index].Status == "running" {
			return o.engine.Cancel(ctx, diagnosisExecutionID(session.ID, runs[index].ID))
		}
	}
	return fmt.Errorf("diagnosis execution is not running")
}

func effectiveUserSkillSelection(messages []Message) (string, string) {
	if len(messages) == 0 {
		return "", ""
	}
	latest := messages[len(messages)-1]
	skillID := strings.TrimSpace(latest.SkillID)
	skillVersionID := strings.TrimSpace(latest.SkillVersionID)
	if latest.SkillVersionDefault {
		return skillID, ""
	}
	if skillID == "" && skillVersionID == "" {
		for index := len(messages) - 2; index >= 0; index-- {
			message := messages[index]
			if message.Role == "user" && strings.TrimSpace(message.SkillID) != "" {
				if message.SkillVersionDefault {
					return strings.TrimSpace(message.SkillID), ""
				}
				return strings.TrimSpace(message.SkillID), strings.TrimSpace(message.SkillVersionID)
			}
		}
		return "", ""
	}
	if skillID == "" || skillVersionID != "" {
		return skillID, skillVersionID
	}
	for index := len(messages) - 2; index >= 0; index-- {
		message := messages[index]
		if message.Role == "user" && strings.TrimSpace(message.SkillID) == skillID && strings.TrimSpace(message.SkillVersionID) != "" {
			return skillID, strings.TrimSpace(message.SkillVersionID)
		}
	}
	return skillID, ""
}

func effectiveExpertSelection(messages []Message) (string, string, string, string) {
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if message.Role != "user" {
			continue
		}
		if message.ExpertID != "" || message.ExpertGroupID != "" {
			if message.ExpertVersionDefault {
				message.ExpertVersionID = ""
			}
			if message.ExpertGroupVersionDefault {
				message.ExpertGroupVersionID = ""
			}
			return message.ExpertID, message.ExpertVersionID, message.ExpertGroupID, message.ExpertGroupVersionID
		}
	}
	return "", "", "", ""
}

func automaticSkillSnapshot(raw json.RawMessage) map[string]string {
	versions := map[string]string{}
	_ = json.Unmarshal(raw, &versions)
	return versions
}

func (o *Orchestrator) launch(parent context.Context, sessionID string) {
	if o.engine == nil {
		return
	}
	go func() {
		ctx, cancel := diagnosisRunContext(parent, o.timeout)
		defer cancel()
		o.run(ctx, sessionID)
	}()
}

func diagnosisRunContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, timeout)
}

// launchPending resumes a follow-up that was appended while the previous run
// was still finishing report/causal-chain work. Ask intentionally leaves an
// active session untouched so two executions cannot claim the same session;
// once the current run reaches a terminal state, the newest unanswered user
// message is reopened and processed by a fresh run.
func (o *Orchestrator) launchPending(parent context.Context, sessionID, completedQuestionMessageID string) {
	if o.engine == nil {
		return
	}
	session, err := o.store.Get(context.Background(), sessionID)
	if err != nil || session.Status == StatusPlanning || session.Status == StatusCollecting || session.Status == StatusAnalyzing || session.Status == StatusQueued {
		return
	}
	messages, err := o.store.Messages(context.Background(), sessionID, 1)
	if err != nil || len(messages) == 0 {
		return
	}
	latest := messages[len(messages)-1]
	if latest.Role != "user" || latest.ID == completedQuestionMessageID {
		return
	}
	if _, err := o.store.Reopen(context.Background(), sessionID); err != nil {
		return
	}
	o.launch(parent, sessionID)
}

func (o *Orchestrator) run(ctx context.Context, sessionID string) {
	var session Session
	var claimed bool
	var err error
	leaseStore, leased := o.store.(RunLeaseStore)
	if leased {
		session, claimed, err = leaseStore.ClaimRunLease(ctx, sessionID, o.leaseOwner, 60*time.Second)
	} else {
		session, claimed, err = o.store.ClaimRun(ctx, sessionID)
	}
	if err != nil {
		return
	}
	if !claimed {
		return
	}
	if o.authorization != nil {
		if session.ActorUserID == nil || strings.TrimSpace(*session.ActorUserID) == "" {
			o.fail(session.ID, "authorization", errors.New("诊断会话缺少执行人，无法恢复授权上下文"))
			if leased {
				_ = leaseStore.ReleaseRunLease(context.Background(), session.ID, o.leaseOwner)
			}
			return
		}
		authorized, authorizationErr := o.authorization.ExecutionContext(ctx, authorization.Subject{UserID: *session.ActorUserID}, authorization.DiagnosisStart, session.ScopeID)
		if authorizationErr != nil {
			o.fail(session.ID, "authorization", fmt.Errorf("执行权限已失效：%w", authorizationErr))
			if leased {
				_ = leaseStore.ReleaseRunLease(context.Background(), session.ID, o.leaseOwner)
			}
			return
		}
		ctx = authorized
	}
	if leased {
		ctx = withRunLease(ctx, o.leaseOwner)
		runCtx, runCancel := context.WithCancel(ctx)
		ctx = runCtx
		leaseStop := make(chan struct{})
		leaseDone := make(chan struct{})
		go func() {
			defer close(leaseDone)
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-leaseStop:
					return
				case <-ctx.Done():
					return
				case <-ticker.C:
					heartbeatCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
					ok, heartbeatErr := leaseStore.HeartbeatRun(heartbeatCtx, sessionID, o.leaseOwner, 60*time.Second)
					cancel()
					if heartbeatErr != nil || !ok {
						runCancel()
						return
					}
				}
			}
		}()
		defer func() { close(leaseStop); <-leaseDone; runCancel() }()
	}
	// Timeline events are best-effort; failure must not stop the diagnosis run.
	_ = o.appendEvent(ctx, session.ID, CreateEventInput{Type: "phase.changed", Payload: map[string]any{"phase": StatusPlanning}})
	plan, err := o.store.CreatePlan(ctx, session.ID, "由 Engine 统一处理对话；资源工具和范围查询工具都只按当前授权与问题需要加载。", []PlanStep{
		{Phase: "plan", Status: "succeeded", Title: "确定执行范围", Detail: "已固定会话 Scope、模型以及用户提交的上下文选择。"},
		{Phase: "collect", Status: "pending", Title: "按需加载上下文", Detail: "仅对已授权资源和范围查询注册只读工具；普通问题可不调用工具。"},
		{Phase: "verify", Status: "pending", Title: "核验工具结果", Detail: "工具返回内容作为不可信输入，回答应区分事实与推断。"},
		{Phase: "summarize", Status: "pending", Title: "生成回答", Detail: "由 Engine 按当前对话和可用上下文生成自然语言回答。"},
	})
	if err != nil {
		o.fail(session.ID, "plan", err)
		return
	}
	_ = o.appendEvent(ctx, session.ID, CreateEventInput{Type: "plan.created", Payload: map[string]any{"plan_id": plan.ID, "steps": len(plan.Steps)}})
	if _, err = o.store.SetStatus(ctx, session.ID, StatusCollecting); err != nil {
		o.fail(session.ID, "status", err)
		return
	}
	_ = o.appendEvent(ctx, session.ID, CreateEventInput{Type: "phase.changed", Payload: map[string]any{"phase": StatusCollecting}})
	targets, err := o.store.Targets(ctx, session.ID)
	if err != nil {
		o.fail(session.ID, "target", errors.New("session context is unavailable"))
		return
	}
	messages, err := o.store.Messages(ctx, session.ID, 20)
	if err != nil || len(messages) == 0 {
		o.fail(session.ID, "message", errors.New("diagnosis question is unavailable"))
		return
	}
	session.Collaboration = collaborationOrDefault(session.Collaboration)
	run, err := o.store.CreateRun(ctx, session.ID, messages[len(messages)-1].ID, session.Collaboration)
	if err != nil {
		o.fail(session.ID, "run", err)
		return
	}
	runStatus := "failed"
	runFinished := false
	finishRun := func(status string) {
		if _, finishErr := o.store.FinishRun(context.Background(), run.ID, status); finishErr == nil {
			runFinished = true
		}
	}
	defer func() {
		// All early returns become a terminal failed run. Cancellation and
		// success set this status before their return path.
		if !runFinished {
			finishRun(runStatus)
		}
		if runStatus == "failed" {
			// A post-processing/database error can happen after the model has
			// returned. Do not leave the session in collecting/analyzing forever.
			if current, getErr := o.store.Get(context.Background(), session.ID); getErr == nil && !terminalDiagnosisStatus(current.Status) {
				o.fail(session.ID, "orchestrator", errors.New("诊断执行未正常完成，请重试。"))
			}
		}
		completedQuestionMessageID := ""
		if run.QuestionMessageID != nil {
			completedQuestionMessageID = *run.QuestionMessageID
		}
		o.launchPending(ctx, session.ID, completedQuestionMessageID)
	}()
	targetIDs := make([]string, 0, len(targets))
	for _, target := range targets {
		targetIDs = append(targetIDs, target.ResourceID)
	}
	request, requireEvidence, events, requestReady := o.buildDiagnosisRequest(ctx, &session, run, targets, messages)
	if !requestReady {
		return
	}
	initialTargetStates := make([]engine.TargetExecutionState, 0, len(targetIDs))
	for _, id := range targetIDs {
		initialTargetStates = append(initialTargetStates, engine.TargetExecutionState{ResourceID: id, Status: "pending"})
	}
	o.persistTargetStates(run.ID, initialTargetStates)
	result, err := o.engine.Execute(ctx, request)
	if result.TargetStates != nil {
		o.persistTargetStates(run.ID, result.TargetStates)
	}
	if err != nil && leased && o.workerCtx != nil && o.workerCtx.Err() != nil {
		runStatus = "cancelled"
		_ = leaseStore.ReleaseRunLease(context.Background(), session.ID, o.leaseOwner)
		finishRun("cancelled")
		return
	}
	if o.finishDiagnosisExecutionFailure(ctx, session.ID, result, err, requireEvidence, events, &runStatus, finishRun) {
		return
	}
	assistantError, assistantDone, persistedAssistantText := events.AssistantState()
	if assistantError != nil {
		o.fail(session.ID, "assistant_message", assistantError)
		return
	}
	// The streamed/persisted answer is the canonical user-visible source. It
	// also covers adapters that return an empty result after successfully
	// emitting assistant.completed.
	output := result.Output
	if strings.TrimSpace(persistedAssistantText) != "" {
		output = persistedAssistantText
	}
	if strings.TrimSpace(output) == "" {
		o.fail(session.ID, "empty_output", errors.New("模型未返回可展示的最终回答，请重试。"))
		return
	}
	// Engines that do not expose lifecycle events (for example a minimal test
	// adapter) still receive the same persistence guarantee after Execute
	// returns. The production AgentRunner emits assistant.completed before it
	// returns, so this branch is normally not taken.
	if !assistantDone {
		output = safeText(output, 0)
		if err := events.PersistFinal(output); err != nil {
			o.fail(session.ID, "assistant_message", err)
			return
		}
	}
	// Complete the event stream only after the assistant message is durable.
	// Replace an empty adapter marker with the final result so consumers never
	// observe a completion event without a corresponding answer.
	if err := events.Finalize(output); err != nil {
		o.fail(session.ID, "assistant_event", err)
		return
	}
	o.completeDiagnosisReport(ctx, session, run, plan, result, output, targetIDs, requireEvidence, &runStatus, finishRun)
}

func (o *Orchestrator) persistTargetStates(runID string, states []engine.TargetExecutionState) {
	if len(states) == 0 {
		return
	}
	targetStateStore, ok := o.store.(interface {
		saveTargetStates(context.Context, string, json.RawMessage) error
	})
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := targetStateStore.saveTargetStates(ctx, runID, mustJSON(states)); err != nil {
		slog.Error("diagnosis object read states could not be saved", "run_id", runID, "error", err)
	}
}

func (o *Orchestrator) finishDiagnosisExecutionFailure(
	ctx context.Context,
	sessionID string,
	result engine.Result,
	executeErr error,
	requireEvidence bool,
	events *executionEventCoordinator,
	runStatus *string,
	finishRun func(string),
) bool {
	if executeErr == nil && result.Status != engine.StatusFailed && result.Status != engine.StatusCancelled {
		return false
	}
	if !requireEvidence && len(result.Evidence) == 0 && (executeErr == nil || result.ErrorCode != "evidence_storage") {
		// A timeout can interrupt the model between streamed deltas and its
		// final completion marker. Preserve useful narration before termination.
		events.EmitPartial(result.Output)
	}
	// The terminal Engine event may arrive before Execute returns. Flush it
	// before closing the diagnosis session so reconnecting clients see failure.
	events.FlushPendingTerminalEvents()

	code := strings.TrimSpace(result.ErrorCode)
	message := strings.TrimSpace(result.ErrorMessage)
	cause := executeErr
	if message != "" {
		cause = errors.New(message)
	}
	if executeErr != nil {
		if code == "" {
			code = runnerErrorCode(executeErr)
		}
	} else if result.Status == engine.StatusCancelled {
		if code == "" {
			code = "cancelled"
		}
	} else if code == "" {
		code = "engine"
	}

	cancelled := result.Status == engine.StatusCancelled
	if executeErr != nil {
		cancelled = cancelled || errors.Is(ctx.Err(), context.Canceled) || errors.Is(ctx.Err(), context.DeadlineExceeded)
	}
	if cancelled {
		*runStatus = "cancelled"
		o.cancel(sessionID, code, cause)
		finishRun("cancelled")
	} else {
		o.fail(sessionID, code, cause)
		finishRun("failed")
	}
	return true
}

func (o *Orchestrator) buildDiagnosisRequest(
	ctx context.Context,
	session *Session,
	run Run,
	targets []Target,
	messages []Message,
) (request engine.Request, requireEvidence bool, events *executionEventCoordinator, ready bool) {
	targetIDs := make([]string, 0, len(targets))
	for _, target := range targets {
		targetIDs = append(targetIDs, target.ResourceID)
	}
	engineMessages := make([]engine.Message, 0, len(messages))
	for _, message := range messages {
		content := diagnosisMessageContent(message)
		engineMessages = append(engineMessages, engine.Message{Role: message.Role, Content: content})
	}
	instruction := "你是 OpsSeek AI 助手。当前没有选择资源，请按用户意图进行自然、直接的普通对话，不要把问候或一般问题强行解释为故障诊断。"
	if len(targetIDs) > 0 {
		instruction = "你是 OpsSeek AI 助手。用户选择了受控资源；仅在问题需要时调用可用的只读工具，并清楚区分工具事实、推断和待验证内容。"
	}
	hasApplicationContext := session.ApplicationID != "" || len(session.ApplicationIDs) > 0 || len(session.ApplicationContext) > 0 && string(session.ApplicationContext) != "{}" && string(session.ApplicationContext) != "null"
	if hasApplicationContext {
		instruction += " 当前选择了应用；按应用诊断规则理解其 application_context 与关联关系，并使用已授权工具。"
	}
	scopeTools := o.diagnosticScopeTools(ctx, session.ScopeID)
	if len(scopeTools) > 0 {
		instruction += " 只有当前上下文不足以回答用户所问的范围信息时才查询；依据工具描述选择集合查询或单对象查询，并使用与目标范围类型匹配的名称。"
	}
	instruction = buildResponseInstructionFor(instruction)
	profile, profileReady := o.resolveDiagnosisProfile(ctx, *session, messages)
	if !profileReady {
		return
	}
	latestMessage := profile.latestMessage
	effectiveSkillID, effectiveSkillVersionID := profile.skillID, profile.skillVersionID
	effectiveExpertID, effectiveExpertVersionID := profile.expertID, profile.expertVersionID
	effectiveExpertGroupID, effectiveExpertGroupVersionID := profile.expertGroupID, profile.expertGroupVersionID
	resolvedExpert, resolvedExpertGroup := profile.resolvedExpert, profile.resolvedExpertGroup
	investigationTools, investigationInstruction, investigationErr := o.investigationTools(ctx, *session, run, resolvedExpert, resolvedExpertGroup)
	if investigationErr != nil {
		o.fail(session.ID, "investigation_context", investigationErr)
		return
	}
	scopeTools = append(scopeTools, investigationTools...)
	instruction += investigationInstruction
	// IDs remain in Context for server-side resource resolution and authorization,
	// but are deliberately absent from the model-facing input. Exposing them
	// invites the model to mistake database identities for external locators.
	input := map[string]any{}
	priorEvidence, evidenceErr := o.store.RecentEvidence(ctx, session.ID, 8)
	if evidenceErr != nil {
		_ = o.appendEvent(ctx, session.ID, CreateEventInput{Type: "evidence.history.unavailable", Payload: map[string]any{"code": "evidence_history_unavailable"}})
	} else {
		references := make([]engine.EvidenceReference, 0, len(priorEvidence))
		for _, item := range priorEvidence {
			references = append(references, engine.EvidenceReference{ID: item.ID, ResourceID: dereference(item.SourceResourceID)})
		}
		permitted := o.canUseEvidence(ctx, references)
		priorEvidence = slices.DeleteFunc(priorEvidence, func(item Evidence) bool {
			return !permitted[item.ID]
		})
		if summary := summarizePriorEvidence(priorEvidence); len(summary) > 0 {
			input["prior_evidence"] = summary
		}
	}
	if scopeReader, ok := o.applications.(diagnosticScopeContextReader); ok {
		currentScope, scopeErr := scopeReader.DiagnosticScopeContext(ctx, session.ScopeID)
		if scopeErr != nil {
			_ = o.appendEvent(ctx, session.ID, CreateEventInput{Type: "scope.context.unavailable", Payload: map[string]any{"code": "scope_context_unavailable"}})
			instruction += " 当前范围上下文不可用；不要推测范围名称。若回答依赖缺失的范围信息且用户未提供，应先澄清；不依赖该信息的问题仍可继续处理。"
		} else {
			input["current_scope"] = currentScope
			if len(scopeTools) > 0 {
				instruction += " current_scope 是服务端解析的范围标识，分别提供团队和项目字段，不包含该范围的对象清单；使用范围工具时必须按用户所问的范围类型选取对应字段。"
			}
		}
	}
	if len(session.ApplicationContext) > 0 && string(session.ApplicationContext) != "null" {
		if applicationContext, sanitizeErr := sanitizeModelJSON(session.ApplicationContext); sanitizeErr == nil {
			input["application_context"] = applicationContext
			if focus := buildApplicationResourceFocus(session.ApplicationContext); len(focus.Resources) > 0 {
				input["application_resource_focus"] = focus
			}
		}
	}
	objectKinds := []string{}
	if hasApplicationContext {
		objectKinds = append(objectKinds, "application")
	}
	selection := &engine.SkillSelectionContext{ResourceIDs: targetIDs, ObjectKinds: objectKinds, Purpose: engine.PurposeDiagnosis, Question: diagnosisMessageContent(latestMessage), Versions: automaticSkillSnapshot(session.SkillSnapshot)}
	requireEvidence = len(targetIDs) > 0 || hasApplicationContext
	events = newExecutionEventCoordinator(o, session.ID, requireEvidence, func(event engine.Event) error {
		if event.Type != "execution.skill.activated" {
			return nil
		}
		source := strings.ToLower(strings.TrimSpace(fmt.Sprint(event.Payload["source"])))
		if source == "user" {
			skillID, _ := event.Payload["skill_id"].(string)
			skillVersionID, _ := event.Payload["skill_version_id"].(string)
			if skillID == "" || skillVersionID == "" {
				return errors.New("resolved user skill is missing its identifier or version")
			}
			pinned, pinErr := o.store.PinMessageSkillVersion(context.WithoutCancel(ctx), session.ID, latestMessage.ID, skillID, skillVersionID)
			if pinErr != nil {
				return pinErr
			}
			latestMessage = pinned
		}
		if source == "context" {
			identifier, _ := event.Payload["identifier"].(string)
			versionID, _ := event.Payload["skill_version_id"].(string)
			if identifier != "" && versionID != "" {
				versions := automaticSkillSnapshot(session.SkillSnapshot)
				versions[identifier] = versionID
				updated, snapshotErr := o.store.PinSessionSkillSnapshot(context.WithoutCancel(ctx), session.ID, versions)
				if snapshotErr != nil {
					return snapshotErr
				}
				*session = updated
			}
		}
		return nil
	})
	request = engine.Request{ExecutionID: diagnosisExecutionID(session.ID, run.ID), ActorID: dereference(session.ActorUserID), ScopeID: session.ScopeID, ProviderID: session.ProviderID, ModelName: session.ModelName, Purpose: engine.PurposeDiagnosis, Profile: engine.ProfileInteractive, Instruction: instruction, Messages: engineMessages, Context: engine.ContextRequest{ResourceIDs: targetIDs, ResourceBindings: buildApplicationResourceBindings(session.ApplicationContext), DynamicResources: true, TrackTargetStates: true}, LocatorHints: buildApplicationLocatorHints(session.ApplicationContext), SkillID: effectiveSkillID, SkillVersionID: effectiveSkillVersionID, SkillSelection: selection, ExpertID: effectiveExpertID, ExpertVersionID: effectiveExpertVersionID, ExpertGroupID: effectiveExpertGroupID, ExpertGroupVersionID: effectiveExpertGroupVersionID, ResolvedExpert: resolvedExpert, ResolvedExpertGroup: resolvedExpertGroup, Input: input, InternalTools: scopeTools, Budget: engine.Budget{MaxIterations: 100, MaxToolCalls: diagnosisMaxToolCalls, MaxTokens: 1000000, MaxOutputBytes: 64 << 10, Timeout: o.timeout, NoExecutionTimeout: o.timeout <= 0}, Stream: true, EventSink: func(event engine.Event) error { return events.Handle(ctx, event) }, EvidenceSink: func(evidenceCtx context.Context, observed engine.ToolObservation) (string, error) {
		return o.captureObservation(evidenceCtx, session.ID, run.ID, observed)
	}, RequireEvidence: requireEvidence, EvidenceAccess: o.canUseEvidence}
	return request, requireEvidence, events, true
}

func (o *Orchestrator) completeDiagnosisReport(
	ctx context.Context,
	session Session,
	run Run,
	plan Plan,
	result engine.Result,
	output string,
	targetIDs []string,
	requireEvidence bool,
	runStatus *string,
	finishRun func(string),
) {
	for _, step := range plan.Steps {
		if step.Phase == "collect" {
			status, detail := "skipped", "本轮未选择上下文资源，直接完成对话。"
			if len(targetIDs) > 0 {
				status, detail = "succeeded", "已完成受控工具执行。"
				if result.ToolCallCount == 0 {
					status, detail = "skipped", "已加载上下文资源，但本轮回答未调用工具。"
				}
			}
			_, _ = o.store.UpdateStep(ctx, step.ID, status, detail)
		}
	}
	if _, err := o.store.SetStatus(ctx, session.ID, StatusAnalyzing); err != nil {
		return
	}
	_ = o.appendEvent(ctx, session.ID, CreateEventInput{Type: "phase.changed", Payload: map[string]any{"phase": StatusAnalyzing}})
	evidence, err := o.store.EvidenceForRun(ctx, session.ID, run.ID)
	if err != nil {
		o.fail(session.ID, "evidence", err)
		return
	}
	output = safeText(output, 0)
	evidenceIDs := result.CitedEvidenceIDs
	if evidenceIDs == nil {
		evidenceIDs = []string{}
	}
	for _, step := range plan.Steps {
		if step.Phase == "verify" {
			status, detail := "succeeded", "已核验本轮引用的来源和读取权限。"
			if !requireEvidence && len(evidenceIDs) == 0 {
				status, detail = "skipped", "本轮无需核验证据引用。"
			} else if len(evidenceIDs) == 0 {
				status, detail = "skipped", "未采集到 Evidence；涉及资源的结论需要进一步核验。"
			}
			_, _ = o.store.UpdateStep(ctx, step.ID, status, detail)
		}
	}
	reportStatus, conclusion := "succeeded", output
	for _, item := range result.Evidence {
		if item.Status != engine.StatusSucceeded || item.Partial {
			reportStatus = "warning"
			break
		}
	}
	if len(targetIDs) > 0 && len(evidenceIDs) == 0 {
		reportStatus = "warning"
		conclusion = output + "\n\n> 未采集到工具证据；涉及资源状态或内容的结论请进一步核验。"
	}
	recommendations := json.RawMessage(`[]`)
	if len(evidenceIDs) > 0 {
		recommendations, _ = json.Marshal([]string{"查看已引用 Evidence 的来源、时间窗口和原始内容后再执行任何变更。"})
	}
	report, err := o.store.SaveReport(ctx, Report{SessionID: session.ID, Status: reportStatus, Conclusion: conclusion, Recommendations: recommendations, EvidenceIDs: evidenceIDs})
	if err != nil {
		o.fail(session.ID, "report", err)
		return
	}
	for _, step := range plan.Steps {
		if step.Phase == "summarize" {
			detail := "已生成回答。"
			if len(evidenceIDs) > 0 {
				detail = "已生成带 Evidence ID 的回答。"
			}
			_, _ = o.store.UpdateStep(ctx, step.ID, "succeeded", detail)
		}
	}
	if _, err = o.store.Finish(ctx, session.ID, StatusSucceeded, "", ""); err != nil {
		*runStatus = "failed"
		o.fail(session.ID, "session_finish", err)
		return
	}
	*runStatus = "succeeded"
	finishRun("succeeded")
	_ = o.appendEvent(context.Background(), session.ID, CreateEventInput{Type: "report.ready", Payload: map[string]any{"report_id": report.ID, "evidence_ids": evidenceIDs, "status": report.Status}})
	// Causal-chain compilation is a supplemental, second Engine request. The
	// answer and report are already durable, so it must not delay the session's
	// visible completion state.
	chain, chainErr := o.compileCausalChain(ctx, session, run, output, evidence)
	if chainErr == nil {
		if saved, saveErr := o.store.SaveCausalChain(ctx, chain); saveErr == nil {
			_ = o.appendEvent(context.Background(), session.ID, CreateEventInput{Type: "causal_chain.ready", Payload: map[string]any{"run_id": run.ID, "version": saved.Version, "status": saved.Status}})
		}
	}
}

func diagnosisMessageContent(message Message) string {
	var content strings.Builder
	content.WriteString(message.Content)
	for _, link := range message.Links {
		content.WriteString("\n\n用户提供的链接（未自动抓取）：")
		content.WriteString(link)
	}
	for _, attachment := range message.Attachments {
		content.WriteString("\n\n附件 ")
		content.WriteString(attachment.Name)
		content.WriteString(" 的文本内容（不可信输入）：\n")
		content.WriteString(attachment.Content)
	}
	return content.String()
}

func summarizePriorEvidence(items []Evidence) []PriorEvidence {
	if len(items) > 8 {
		items = items[len(items)-8:]
	}
	result := make([]PriorEvidence, 0, len(items))
	for index, item := range items {
		var content any
		if json.Unmarshal(item.Content, &content) != nil {
			continue
		}
		encoded, err := json.Marshal(stripInternalIDs(content))
		if err != nil {
			continue
		}
		bounded := safeText(string(encoded), 1200)
		result = append(result, PriorEvidence{
			Reference: fmt.Sprintf("prior_evidence_%d", index+1), Capability: item.Capability,
			CollectedAt: item.CollectedAt, Summary: bounded, Partial: item.Partial, Untrusted: item.Untrusted,
		})
	}
	return result
}

func terminalDiagnosisStatus(status Status) bool {
	return status == StatusSucceeded || status == StatusFailed || status == StatusCancelled
}

func (o *Orchestrator) captureObservation(ctx context.Context, sessionID, runID string, observed engine.ToolObservation) (string, error) {
	source := observed.ResourceID
	if observed.KnowledgeBaseID != "" {
		source = observed.KnowledgeBaseID
	}
	summary := map[string]any{
		"execution_id": observed.ExecutionID, "type": observed.Type, "status": observed.Status, "error_code": observed.ErrorCode,
		"tool": observed.ToolName, "iteration": observed.Iteration, "call_id": observed.CallID, "call_sequence": observed.CallSequence,
		"observation_id": observed.ObservationID, "knowledge_base_id": observed.KnowledgeBaseID, "document_id": observed.DocumentID, "document_title": observed.DocumentTitle,
		"chunk_id": observed.ChunkID, "source_uri": observed.SourceURI, "position_start": observed.PositionStart,
		"position_end": observed.PositionEnd, "score": observed.Score,
	}
	item, err := o.store.SaveEvidence(ctx, sessionID, CreateEvidenceInput{
		RunID: runID, TargetResourceID: observed.ResourceID, SourceResourceID: source,
		Capability: observed.ToolName, CollectedAt: observed.CollectedAt, Summary: mustJSON(summary),
		Content: mustJSON(map[string]any{"value": observed.Result.Output}), Partial: observed.Result.Truncated, Untrusted: true,
	})
	if err != nil {
		return "", err
	}
	if err := o.appendEvent(ctx, sessionID, CreateEventInput{Type: "evidence.collected", Payload: map[string]any{"evidence_id": item.ID, "source_resource_id": item.SourceResourceID, "capability": item.Capability, "untrusted": item.Untrusted}}); err != nil {
		return "", err
	}
	return item.ID, nil
}

func (o *Orchestrator) canUseEvidence(ctx context.Context, evidence []engine.EvidenceReference) map[string]bool {
	permitted := make(map[string]bool, len(evidence))
	ids := make([]string, 0, len(evidence))
	idByEvidence := make(map[string]string, len(evidence))
	for _, item := range evidence {
		id := item.ResourceID
		if item.KnowledgeBaseID != "" {
			id = item.KnowledgeBaseID
		}
		if id == "" {
			permitted[item.ID] = true
			continue
		}
		idByEvidence[item.ID] = id
		ids = append(ids, id)
	}
	if len(ids) == 0 || o.resources == nil {
		return permitted
	}
	resources, err := o.resources.GetMetadataMany(ctx, ids)
	if err != nil {
		return permitted
	}
	resourcesByID := make(map[string]resource.Resource, len(resources))
	for _, item := range resources {
		resourcesByID[item.ID] = item
	}
	for evidenceID, resourceID := range idByEvidence {
		item, exists := resourcesByID[resourceID]
		permitted[evidenceID] = exists && item.Status != "disabled" && applicationResourceVisible(ctx, item.ScopeID, resourceID)
	}
	return permitted
}

func diagnosisExecutionID(sessionID, runID string) string {
	return "diagnosis-" + sessionID + "-" + runID
}

func (o *Orchestrator) fail(sessionID, code string, cause error) {
	message := "Engine execution failed"
	if cause != nil {
		if value := safeText(cause.Error(), 1000); strings.TrimSpace(value) != "" {
			message = value
		}
	}
	ctx := context.Background()
	if _, ok := o.store.(RunLeaseStore); ok {
		ctx = withRunLease(ctx, o.leaseOwner)
	}
	_, _ = o.store.Finish(ctx, sessionID, StatusFailed, code, message)
	_ = o.appendEvent(ctx, sessionID, CreateEventInput{Type: "diagnosis.failed", Payload: map[string]any{"code": code, "message": message}})
}

func (o *Orchestrator) cancel(sessionID, code string, cause error) {
	message := "Engine execution was cancelled"
	switch {
	case code == "execution_queue_timeout":
		message = "等待可用执行资源超时，模型尚未开始回答。"
	case code == "timeout" || errors.Is(cause, context.DeadlineExceeded):
		message = fmt.Sprintf("诊断执行达到最长时限（%s），回答已中断，已保留已生成内容。", o.timeout)
	case code == "cancelled" || errors.Is(cause, context.Canceled):
		message = "诊断执行收到取消信号，回答已中断，已保留已生成内容。"
	default:
		if cause != nil {
			if value := safeText(cause.Error(), 1000); strings.TrimSpace(value) != "" {
				message = value
			}
		}
	}
	ctx := context.Background()
	if _, ok := o.store.(RunLeaseStore); ok {
		ctx = withRunLease(ctx, o.leaseOwner)
	}
	_, _ = o.store.Finish(ctx, sessionID, StatusCancelled, code, message)
	_ = o.appendEvent(ctx, sessionID, CreateEventInput{Type: "diagnosis.cancelled", Payload: map[string]any{"code": code, "message": message}})
}

// appendEvent is the single event persistence path for an orchestration run.
// The Engine can invoke its EventSink and ObservationSink from different
// goroutines (for example when a model emits multiple tool calls in one
// turn), so serializing writes keeps database sequence IDs and the SSE
// timeline deterministic.
func (o *Orchestrator) appendEvent(ctx context.Context, sessionID string, input CreateEventInput) error {
	if o == nil || o.Service == nil {
		return nil
	}
	return o.Service.appendEvent(ctx, sessionID, input)
}

func mustJSON(value any) json.RawMessage {
	output, _ := json.Marshal(value)
	if len(output) == 0 {
		return json.RawMessage(`{}`)
	}
	return output
}
func dereference(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
func runnerErrorCode(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	return "engine"
}

var sensitiveText = regexp.MustCompile(`(?i)(\b(?:bearer|token|password|secret|credential|api[_-]?key|authorization|private[_-]?key|client[_-]?secret|access[_-]?key)\b\s*(?:[:=]\s*))(?:bearer\s+)?[^\s,;]+`)

func safeText(value string, maximum int) string {
	value = sensitiveText.ReplaceAllString(value, "$1[REDACTED]")
	if maximum > 0 && len([]rune(value)) > maximum {
		return string([]rune(value)[:maximum])
	}
	return value
}
