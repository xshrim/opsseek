package diagnosis

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/observability"
	"opsseek/backend/resource"
)

type Orchestrator struct {
	*Service
	engine        engine.Engine
	timeout       time.Duration
	pending       sync.Map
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
	return &Orchestrator{Service: service, engine: engine, timeout: timeout}
}

func (o *Orchestrator) WithAuthorization(service interface {
	ExecutionContext(context.Context, authorization.Subject, authorization.Permission, string) (context.Context, error)
}) *Orchestrator {
	o.authorization = service
	return o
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
	if err := o.store.Finish(ctx, session.ID, Completion{Status: StatusCancelled, Code: "cancelled", Message: "诊断已取消。"}); err != nil {
		return err
	}
	if cancel, ok := o.pending.Load(session.ID); ok {
		cancel.(context.CancelFunc)()
	}
	o.notifyEventSubscribers(session.ID)
	return nil
}

// GuideQueuedMessage prioritizes a queued question and interrupts a local
// worker when this replica currently owns the active execution. The database
// update remains authoritative for workers on other replicas.
func (o *Orchestrator) GuideQueuedMessage(ctx context.Context, sessionID, messageID string) error {
	if err := o.Service.GuideQueuedMessage(ctx, sessionID, messageID); err != nil {
		return err
	}
	if cancel, ok := o.pending.Load(strings.TrimSpace(sessionID)); ok {
		cancel.(context.CancelFunc)()
	}
	return nil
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

// Process executes one queue reference. Queue consumers may already hold the
// Engine permit, while direct callers acquire it here. The admission context
// makes that nesting a no-op for the same Runtime.
func (o *Orchestrator) Process(parent context.Context, sessionID string) (err error) {
	if o.engine == nil {
		return errors.New("Engine is unavailable")
	}
	traceCtx, executionTrace := observability.StartExecution(parent, "diagnosis",
		attribute.String("opsseek.diagnosis.session_id", sessionID))
	defer executionTrace.End(err)
	parent = traceCtx
	ctx, stop := context.WithCancel(parent)
	if _, loaded := o.pending.LoadOrStore(sessionID, context.CancelFunc(stop)); loaded {
		stop()
		return ErrConflict
	}
	defer o.pending.Delete(sessionID)
	defer stop()
	if admission, ok := o.engine.(engine.ExecutionAdmission); ok {
		acquired, release, err := admission.AcquireExecution(ctx)
		if err != nil {
			return err
		}
		defer release()
		ctx = acquired
	}
	ctx, cancel := diagnosisRunContext(ctx, o.timeout)
	defer cancel()
	return o.run(ctx, sessionID)
}

func diagnosisRunContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, timeout)
}

func (o *Orchestrator) run(ctx context.Context, sessionID string) (runErr error) {
	owner := rand.Text()
	session, claimed, err := o.store.ClaimRunLease(ctx, sessionID, owner, time.Minute)
	if err != nil {
		return err
	}
	if !claimed {
		return
	}
	defer func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = o.store.ReleaseRunLease(cleanupCtx, sessionID, owner)
	}()
	defer func() {
		if errors.Is(context.Cause(ctx), engine.ErrWorkerStopped) {
			runErr = engine.ErrWorkerStopped
		}
	}()
	ctx = session.executionContext(ctx, owner)
	// A lost worker can be reclaimed, but must not trigger unbounded model calls.
	if session.activeRun.Attempt > 3 {
		o.fail(ctx, sessionID, "recovery_exhausted", errors.New("本轮诊断多次恢复失败，已停止重试。"))
		return
	}
	runCtx, runCancel := context.WithCancelCause(ctx)
	ctx = runCtx
	leaseStop := make(chan struct{})
	leaseDone := make(chan struct{})
	go func() {
		defer close(leaseDone)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-leaseStop:
				return
			case <-runCtx.Done():
				return
			case <-ticker.C:
				heartbeatCtx, cancel := context.WithTimeout(context.WithoutCancel(runCtx), 5*time.Second)
				ok, heartbeatErr := o.store.HeartbeatRun(heartbeatCtx, sessionID, owner, 60*time.Second)
				cancel()
				if heartbeatErr != nil || !ok {
					runCancel(engine.ErrWorkerStopped)
					return
				}
			}
		}
	}()
	defer func() { close(leaseStop); <-leaseDone; runCancel(nil) }()
	if o.authorization != nil {
		if session.ActorUserID == nil || strings.TrimSpace(*session.ActorUserID) == "" {
			o.fail(ctx, session.ID, "authorization", errors.New("诊断会话缺少执行人，无法恢复授权上下文"))
			return
		}
		authorized, authorizationErr := o.authorization.ExecutionContext(ctx, authorization.Subject{UserID: *session.ActorUserID}, authorization.DiagnosisStart, session.ScopeID)
		if authorizationErr != nil {
			if !errors.Is(authorizationErr, authorization.ErrForbidden) && !errors.Is(authorizationErr, authorization.ErrInvalidSubject) {
				if session.activeRun.Attempt >= 3 {
					o.fail(ctx, sessionID, "authorization_unavailable", errors.New("暂时无法核验执行授权，请稍后重试。"))
					return
				}
				return authorizationErr
			}
			o.fail(ctx, session.ID, "authorization", fmt.Errorf("执行权限已失效：%w", authorizationErr))
			return
		}
		ctx = authorized
	}
	// Timeline events are best-effort; failure must not stop the diagnosis run.
	_ = o.appendEvent(ctx, session.ID, CreateEventInput{Type: "phase.changed", Payload: map[string]any{"phase": StatusPlanning}})
	if err = o.store.SetStatus(ctx, session.ID, StatusCollecting); err != nil {
		o.fail(ctx, session.ID, "status", err)
		return
	}
	_ = o.appendEvent(ctx, session.ID, CreateEventInput{Type: "phase.changed", Payload: map[string]any{"phase": StatusCollecting}})
	targets, err := o.store.Targets(ctx, session.ID)
	if err != nil {
		o.fail(ctx, session.ID, "target", errors.New("session context is unavailable"))
		return
	}
	messages, err := o.store.Messages(ctx, session.ID, 20)
	if err != nil || len(messages) == 0 {
		o.fail(ctx, session.ID, "message", errors.New("diagnosis question is unavailable"))
		return
	}
	run := session.activeRun
	if run.QuestionMessageID == nil || *run.QuestionMessageID != messages[len(messages)-1].ID {
		o.fail(ctx, session.ID, "message", errors.New("diagnosis question does not match claimed run"))
		return
	}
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
	o.persistTargetStates(ctx, run.ID, initialTargetStates)
	result, err := o.engine.Execute(ctx, request)
	if result.TargetStates != nil {
		o.persistTargetStates(ctx, run.ID, result.TargetStates)
	}
	if errors.Is(context.Cause(ctx), engine.ErrWorkerStopped) {
		return engine.ErrWorkerStopped
	}
	if o.finishDiagnosisExecutionFailure(ctx, session.ID, result, err, requireEvidence, events) {
		return
	}
	completion := events.result(result.Output, false)
	if strings.TrimSpace(completion.Answer) == "" {
		o.fail(ctx, session.ID, "empty_output", errors.New("模型未返回可展示的最终回答，请重试。"))
		return
	}
	o.completeDiagnosisReport(ctx, session, run, result, completion, targetIDs)
	return
}

func (o *Orchestrator) persistTargetStates(parent context.Context, runID string, states []engine.TargetExecutionState) {
	if len(states) == 0 {
		return
	}
	targetStateStore, ok := o.store.(interface {
		saveTargetStates(context.Context, string, json.RawMessage) error
	})
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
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
) bool {
	if executeErr == nil && result.Status != engine.StatusFailed && result.Status != engine.StatusCancelled {
		return false
	}
	completion := events.result(result.Output, true)
	if requireEvidence || len(result.Evidence) > 0 || result.ErrorCode == "evidence_storage" {
		completion.Answer = ""
		completion.Events = slices.DeleteFunc(completion.Events, func(event CreateEventInput) bool { return event.Type == "assistant.partial" })
	}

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
	completion.Code = code
	if cancelled {
		completion.Status = StatusCancelled
		completion.Message = o.cancelMessage(code, cause)
	} else {
		completion.Status = StatusFailed
		completion.Message = failureMessage(cause)
	}
	o.commitFailure(ctx, sessionID, completion)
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
		o.fail(ctx, session.ID, "investigation_context", investigationErr)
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
		activation, ok := event.SkillActivation()
		if !ok {
			return nil
		}
		if activation.Source == "user" {
			skillID, skillVersionID := activation.SkillID, activation.VersionID
			if skillID == "" || skillVersionID == "" {
				return errors.New("resolved user skill is missing its identifier or version")
			}
			pinned, pinErr := o.store.PinMessageExecutionVersions(ctx, session.ID, latestMessage.ID, AppendMessageInput{SkillID: skillID, SkillVersionID: skillVersionID, ExpertID: effectiveExpertID, ExpertVersionID: effectiveExpertVersionID, ExpertGroupID: effectiveExpertGroupID, ExpertGroupVersionID: effectiveExpertGroupVersionID})
			if pinErr != nil {
				return pinErr
			}
			latestMessage = pinned
		}
		if activation.Source == "context" {
			identifier, versionID := activation.Identifier, activation.VersionID
			if identifier != "" && versionID != "" {
				versions := automaticSkillSnapshot(session.SkillSnapshot)
				versions[identifier] = versionID
				updated, snapshotErr := o.store.PinSessionSkillSnapshot(context.WithoutCancel(ctx), session.ID, versions)
				if snapshotErr != nil {
					return snapshotErr
				}
				session.SkillSnapshot = updated.SkillSnapshot
			}
		}
		return nil
	})
	request = engine.Request{ExecutionID: run.executionID("main"), ActorID: dereference(session.ActorUserID), ScopeID: session.ScopeID, ProviderID: session.ProviderID, ModelName: session.ModelName, Purpose: engine.PurposeDiagnosis, Profile: engine.ProfileInteractive, Instruction: instruction, Messages: engineMessages, Context: engine.ContextRequest{ResourceIDs: targetIDs, ResourceBindings: buildApplicationResourceBindings(session.ApplicationContext), DynamicResources: true, TrackTargetStates: true}, LocatorHints: buildApplicationLocatorHints(session.ApplicationContext), SkillID: effectiveSkillID, SkillVersionID: effectiveSkillVersionID, SkillSelection: selection, ExpertID: effectiveExpertID, ExpertVersionID: effectiveExpertVersionID, ExpertGroupID: effectiveExpertGroupID, ExpertGroupVersionID: effectiveExpertGroupVersionID, ResolvedExpert: resolvedExpert, ResolvedExpertGroup: resolvedExpertGroup, Input: input, InternalTools: scopeTools, Budget: engine.Budget{MaxIterations: 100, MaxToolCalls: diagnosisMaxToolCalls, MaxTokens: 1000000, MaxOutputBytes: 64 << 10, Timeout: o.timeout, NoExecutionTimeout: o.timeout <= 0}, Stream: true, EventSink: func(event engine.Event) error { return events.Handle(ctx, event) }, EvidenceSink: func(evidenceCtx context.Context, observed engine.ToolObservation) (string, error) {
		return o.captureObservation(evidenceCtx, session.ID, run.ID, observed)
	}, RequireEvidence: requireEvidence, EvidenceAccess: o.canUseEvidence}
	return request, requireEvidence, events, true
}

func (o *Orchestrator) completeDiagnosisReport(
	ctx context.Context,
	session Session,
	run Run,
	result engine.Result,
	completion Completion,
	targetIDs []string,
) {
	if err := o.store.SetStatus(ctx, session.ID, StatusAnalyzing); err != nil {
		o.fail(ctx, session.ID, "status", err)
		return
	}
	_ = o.appendEvent(ctx, session.ID, CreateEventInput{Type: "phase.changed", Payload: map[string]any{"phase": StatusAnalyzing}})
	output := completion.Answer
	evidenceIDs := result.CitedEvidenceIDs
	if evidenceIDs == nil {
		evidenceIDs = []string{}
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
	completion.Status = StatusSucceeded
	completion.Report = &Report{SessionID: session.ID, Status: reportStatus, Conclusion: conclusion, Recommendations: recommendations, EvidenceIDs: evidenceIDs}
	if err := o.saveCompletion(ctx, session.ID, completion); err != nil {
		o.fail(ctx, session.ID, "session_finish", err)
		return
	}
	o.notifyEventSubscribers(session.ID)
}

// ProcessCausalChain runs the durable supplement after the answer is committed.
func (o *Orchestrator) ProcessCausalChain(ctx context.Context, runID string) error {
	store, ok := o.store.(CausalChainStore)
	if !ok {
		return errors.New("diagnosis causal chain store is unavailable")
	}
	owner := rand.Text()
	work, claimed, err := store.ClaimCausalChain(ctx, runID, owner, 90*time.Second)
	if err != nil || !claimed {
		return err
	}
	if o.authorization != nil {
		if work.Session.ActorUserID == nil || strings.TrimSpace(*work.Session.ActorUserID) == "" {
			return store.FinishCausalChain(ctx, runID, owner, nil)
		}
		authorized, authErr := o.authorization.ExecutionContext(ctx, authorization.Subject{UserID: *work.Session.ActorUserID}, authorization.DiagnosisStart, work.Session.ScopeID)
		if authErr != nil {
			if errors.Is(authErr, authorization.ErrForbidden) || errors.Is(authErr, authorization.ErrInvalidSubject) {
				return store.FinishCausalChain(ctx, runID, owner, nil)
			}
			return authErr
		}
		ctx = authorized
	}
	chain, err := o.compileCausalChain(ctx, work.Session, work.Run, work.Report.Conclusion, work.Evidence, work.Attempt)
	if errors.Is(context.Cause(ctx), engine.ErrWorkerStopped) {
		return engine.ErrWorkerStopped
	}
	if err != nil {
		return err
	}
	if err = store.FinishCausalChain(ctx, runID, owner, &chain); err != nil {
		return err
	}
	o.notifyEventSubscribers(work.Session.ID)
	return nil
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

func (run Run) executionID(task string) string {
	return engine.AttemptExecutionID("diagnosis", run.ID, run.Attempt, task, 1)
}

func (o *Orchestrator) fail(parent context.Context, sessionID, code string, cause error) {
	o.commitFailure(parent, sessionID, Completion{Status: StatusFailed, Code: code, Message: failureMessage(cause)})
}

// Retry the transaction, never the model, for a transient commit error.
func (o *Orchestrator) saveCompletion(parent context.Context, id string, c Completion) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	for n := 0; ; n++ {
		if errors.Is(context.Cause(parent), engine.ErrWorkerStopped) {
			return engine.ErrWorkerStopped
		}
		err := o.store.Finish(ctx, id, c)
		if err == nil || n == 2 || errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) || IsInvalid(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After((100 * time.Millisecond) << n):
		}
	}
}

func (o *Orchestrator) commitFailure(parent context.Context, sessionID string, c Completion) {
	if errors.Is(context.Cause(parent), engine.ErrWorkerStopped) {
		return
	}
	if err := o.saveCompletion(parent, sessionID, c); err == nil {
		o.notifyEventSubscribers(sessionID)
	} else if !errors.Is(err, ErrConflict) {
		slog.Error("diagnosis completion failed", "session_id", sessionID, "error", err)
	}
}
func failureMessage(cause error) string {
	message := "Engine execution failed"
	if cause != nil {
		if value := safeText(cause.Error(), 1000); strings.TrimSpace(value) != "" {
			message = value
		}
	}
	return message
}
func (o *Orchestrator) cancelMessage(code string, cause error) string {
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
	return message
}

// appendEvent persists the event before waking local SSE consumers.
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
