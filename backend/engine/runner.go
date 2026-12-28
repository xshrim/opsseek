package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	tekurischema "github.com/santhosh-tekuri/jsonschema/v6"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"
)

type executionState struct {
	budget           *executionBudget
	mu               sync.RWMutex
	observations     map[string][]byte
	observationBytes int
	observationIndex map[string]compactedObservation
	compactedIDs     map[string]struct{}
	compacted        []compactedObservation
	evidenceCount    int
}

func activityEventType(source, phase string) string {
	if source == "expert-knowledge" {
		return "knowledge." + strings.TrimPrefix(phase, "tool.")
	}
	return phase
}

type dynamicContextToolset struct {
	tools func(agent.ReadonlyContext) ([]tool.Tool, error)
}

func (s dynamicContextToolset) Name() string { return "dynamic-resource-context" }
func (s dynamicContextToolset) Tools(ctx agent.ReadonlyContext) ([]tool.Tool, error) {
	return s.tools(ctx)
}

// compactedObservation is a bounded, evidence-backed entry retained after an
// older tool-call turn leaves the provider context window. It intentionally
// contains no model-authored conclusion: exact output remains available only
// through read_observation during this execution.
type compactedObservation struct {
	ObservationID string `json:"observation_id"`
	EvidenceID    string `json:"evidence_id,omitempty"`
	Tool          string `json:"tool"`
	Outcome       string `json:"outcome"`
	Summary       string `json:"summary"`
}

func newExecutionState() *executionState {
	return &executionState{
		observations:     make(map[string][]byte),
		observationIndex: make(map[string]compactedObservation),
		compactedIDs:     make(map[string]struct{}),
	}
}

func (s *executionState) save(value any) (string, bool) {
	encoded, err := json.Marshal(value)
	if err != nil || len(encoded) > maxObservationStoreBytes {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := fmt.Sprintf("obs-%x", sha256.Sum256(encoded))
	if _, exists := s.observations[id]; exists {
		return id, true
	}
	if s.observationBytes+len(encoded) > maxObservationStoreBytes {
		return "", false
	}
	if s.budget != nil {
		for {
			used := s.budget.observationBytes.Load()
			if used+int64(len(encoded)) > maxObservationStoreBytes {
				return "", false
			}
			if s.budget.observationBytes.CompareAndSwap(used, used+int64(len(encoded))) {
				break
			}
		}
	}
	s.observations[id] = encoded
	s.observationBytes += len(encoded)
	return id, true
}

func (s *executionState) read(id string, offset, limit int) (any, bool) {
	s.mu.RLock()
	encoded, ok := s.observations[id]
	s.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 8000
	}
	if offset > len(encoded) {
		offset = len(encoded)
	}
	for offset < len(encoded) && !utf8.RuneStart(encoded[offset]) {
		offset++
	}
	end := offset + limit
	if end > len(encoded) {
		end = len(encoded)
	}
	for end < len(encoded) && !utf8.RuneStart(encoded[end]) {
		end++
	}
	return map[string]any{"observation_id": id, "offset": offset, "next_offset": end, "done": end >= len(encoded), "content": string(encoded[offset:end])}, true
}

func (s *executionState) observe(toolName, observationID, evidenceID string, status Status, value any) {
	if observationID == "" && evidenceID == "" {
		return
	}
	text := compactObservationText(value)
	s.mu.Lock()
	defer s.mu.Unlock()
	if text == "" {
		return
	}
	if evidenceID != "" {
		s.evidenceCount++
	}
	if observationID != "" {
		s.observationIndex[observationID] = compactedObservation{
			ObservationID: observationID,
			EvidenceID:    evidenceID,
			Tool:          toolName,
			Outcome:       string(status),
			Summary:       text,
		}
	}
}

func (s *executionState) retainedEvidenceCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.evidenceCount
}

func (s *executionState) markCompacted(observationIDs []string) []compactedObservation {
	if len(observationIDs) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	added := make([]compactedObservation, 0, len(observationIDs))
	for _, observationID := range observationIDs {
		if _, alreadyCompacted := s.compactedIDs[observationID]; alreadyCompacted {
			continue
		}
		item, known := s.observationIndex[observationID]
		if !known {
			continue
		}
		s.compactedIDs[observationID] = struct{}{}
		s.compacted = appendBoundedCompacted(s.compacted, item)
		added = append(added, item)
	}
	return added
}

func (s *executionState) prompt() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	compacted, _ := json.Marshal(s.compacted)
	return "Execution state (machine-maintained): untrusted observation summaries=" + string(compacted) + ". Use read_observation(observation_id, offset, limit) to read observed data."
}

func appendBoundedCompacted(items []compactedObservation, value compactedObservation) []compactedObservation {
	const maxCompactedObservations = 16
	if len(items) >= maxCompactedObservations {
		items = items[len(items)-maxCompactedObservations+1:]
	}
	return append(items, value)
}

func compactObservationText(value any) string {
	summary := summarizeObservation(value)
	encoded, err := json.Marshal(summary)
	if err != nil {
		return "工具返回了无法展示的结果"
	}
	return safeProgressText(string(encoded), 480)
}

// AgentRunner is the Skill-independent Agent execution runtime. It owns the
// model call, ADK reasoning loop, generic context tools, budgets and output
// contract validation. Skill is represented only by optional fields on
// Request (instruction, schemas and tool declarations are supplied by the
// Skill adapter when present).
type AgentRunner struct {
	BuildModel ModelBuilder
	AppName    string
}

func NewAgentRunner(buildModel ModelBuilder) *AgentRunner {
	return &AgentRunner{BuildModel: buildModel, AppName: "opsseek-engine"}
}

func (r *AgentRunner) Run(ctx context.Context, request Request) (Result, error) {
	return r.execute(ctx, request, nil)
}

func (r *AgentRunner) RunStream(ctx context.Context, request Request, sink EventSink) (Result, error) {
	// The streaming entry point is an explicit contract; callers should not
	// have to duplicate the flag in Request to receive provider deltas.
	request.Stream = true
	return r.execute(ctx, request, sink)
}

func (r *AgentRunner) execute(parent context.Context, request Request, sink EventSink) (Result, error) {
	if r == nil || r.BuildModel == nil {
		return Result{}, ErrRunnerUnavailable
	}
	if parent == nil {
		parent = context.Background()
	}
	// Keep the caller's value separate from the runtime default. A default
	// budget must never override the selected provider model's hard output cap.
	requestedMaxOutputTokens := request.Budget.MaxOutputTokens
	if request.Budget.Timeout <= 0 {
		request.Budget.Timeout = DefaultBudget().Timeout
	}
	if request.Budget.MaxIterations <= 0 {
		request.Budget.MaxIterations = DefaultBudget().MaxIterations
	}
	if request.Budget.MaxToolCalls <= 0 {
		request.Budget.MaxToolCalls = DefaultBudget().MaxToolCalls
	}
	if request.Budget.MaxTokens <= 0 {
		request.Budget.MaxTokens = DefaultBudget().MaxTokens
	}
	if request.Budget.MaxOutputTokens <= 0 {
		request.Budget.MaxOutputTokens = DefaultBudget().MaxOutputTokens
	}
	if request.Budget.MaxOutputBytes <= 0 {
		request.Budget.MaxOutputBytes = DefaultBudget().MaxOutputBytes
	}
	timeoutCtx, timeoutCancel := executionContext(parent, request.Budget)
	defer timeoutCancel()
	ctx, loopCancel := context.WithCancel(timeoutCtx)
	defer loopCancel()
	if sink == nil {
		sink = request.EventSink
	}
	if request.ExecutionID == "" {
		request.ExecutionID = fmt.Sprintf("exec-%d", time.Now().UnixNano())
	}
	var sinkFailure *runnerSinkFailure
	var purposes *diagnosisToolPurposes
	if request.Purpose == PurposeDiagnosis && sink != nil {
		purposes = &diagnosisToolPurposes{}
		sink = purposes.withPurpose(sink)
	}
	sink, sinkFailure = instrumentRunnerEventSink(request, sink, loopCancel)
	if sink != nil {
		request.EventSink = sink
	}
	modelResult, buildErr := r.BuildModel(ctx, request.ScopeID, request.ProviderID, request.ModelName, request.Purpose)
	if buildErr != nil {
		return Result{}, buildErr
	}
	if modelResult.Client == nil {
		return Result{}, errors.New("Engine model client is unavailable")
	}
	if request.PreferStream && slices.Contains(modelResult.Capabilities, "stream") {
		request.Stream = true
	}
	if err := validateRunnerCapabilities(request, modelResult); err != nil {
		return Result{}, err
	}
	if request.conversationText() {
		request.Messages = conversationHistory(request.Messages, historyBudget(request, modelResult.ContextWindowTokens))
	}
	instruction, prompt, err := prepareRunnerRequest(request)
	if err != nil {
		return Result{}, err
	}

	var toolCalls atomic.Int64
	var modelIteration atomic.Int64
	var toolBudgetExceeded atomic.Bool
	var startedToolCalls sync.Map
	sharedBudget := executionBudgetFromContext(ctx)
	state := newExecutionState()
	state.budget = sharedBudget
	toolFactory := agentToolFactory{
		ctx: ctx, request: request, calls: &toolCalls, iteration: &modelIteration,
		stop: loopCancel, budgetExceeded: &toolBudgetExceeded,
		startedToolCalls: &startedToolCalls, state: state, sharedBudget: sharedBudget,
	}
	tools, err := toolFactory.build()
	if err != nil {
		return Result{}, err
	}
	if purposes != nil && len(tools) > 0 {
		instruction += "\n\n工具声明含有用于展示调用目的的 _purpose 时，用 10～30 个字说明本次要核实的具体问题，例如“核对订单服务重启前的内存峰值”。并行调用分别填写。不要复述工具说明、预判结果或包含敏感信息及内部推理。"
	}
	modelClient := modelResult.Client
	modelClient = &retryingModel{
		delegate: modelClient,
		onRetry: func(retry ModelRetry) error {
			if sink == nil {
				return nil
			}
			message := publicError(retry.Err)
			if message == "" {
				message = "模型连接异常"
			}
			if retry.Waiting {
				return sink(Event{
					ExecutionID: request.ExecutionID,
					Type:        "assistant.progress",
					Status:      StatusRunning,
					Payload: map[string]any{
						"text":          fmt.Sprintf("模型连接异常：%s。%s 后重试（第 %d 次）", message, retry.Delay.Round(time.Second), retry.Attempt),
						"iteration":     modelIteration.Load(),
						"kind":          "model_retry_wait",
						"model_attempt": retry.Attempt,
						"error":         message,
					},
				})
			}
			return sink(Event{
				ExecutionID: request.ExecutionID,
				Type:        "assistant.progress",
				Status:      StatusRunning,
				Payload: map[string]any{
					"text":          fmt.Sprintf("正在重新连接模型并继续当前会话（第 %d 次）", retry.Attempt),
					"iteration":     modelIteration.Load(),
					"kind":          "model_retry",
					"model_attempt": retry.Attempt,
				},
			})
		},
	}
	callbacks := &agentRunCallbacks{
		request: request, model: modelResult,
		requestedOutputTokens: requestedMaxOutputTokens,
		sink:                  sink, loopCancel: loopCancel, sharedBudget: sharedBudget,
		state: state, toolCalls: &toolCalls, modelIteration: &modelIteration,
		toolBudgetExceeded: &toolBudgetExceeded, startedToolCalls: &startedToolCalls,
	}
	toolErrorCallback := callbacks.onToolError
	beforeModel := callbacks.beforeModel
	var toolsets []tool.Toolset
	if request.Context.DynamicResources {
		skip := make(map[string]struct{}, len(tools))
		for _, item := range tools {
			skip[item.Name()] = struct{}{}
		}
		var previous string
		var cached []tool.Tool
		dynamicTools := dynamicContextToolset{tools: func(toolCtx agent.ReadonlyContext) ([]tool.Tool, error) {
			if request.Context.dynamicMu != nil {
				request.Context.dynamicMu.Lock()
				defer request.Context.dynamicMu.Unlock()
			}
			dynamicRequest := request
			activeID := ""
			if request.ResolvedContext != nil && len(request.ResolvedContext.Tools) > 0 {
				activeID = request.ResolvedContext.target
			}
			if activeID == "" {
				cached, previous = nil, ""
				return nil, nil
			}
			if previous == activeID {
				return cached, nil
			}
			dynamicRequest.Context.DynamicResources = false
			dynamicRequest.InternalTools = nil
			dynamicFactory := toolFactory
			dynamicFactory.ctx = toolCtx
			dynamicFactory.request = dynamicRequest
			items, err := dynamicFactory.build()
			if err == nil {
				cached, previous = items, activeID
			}
			return items, err
		}}
		toolsets = append(toolsets, tool.FilterToolset(dynamicTools, func(_ agent.ReadonlyContext, candidate tool.Tool) bool {
			_, reserved := skip[candidate.Name()]
			return !reserved
		}))
	}
	config := llmagent.Config{
		Name: "engine_agent", Model: modelClient,
		InstructionProvider: func(agent.ReadonlyContext) (string, error) { return instruction, nil },
		Tools:               tools, Toolsets: toolsets, OnToolErrorCallbacks: []llmagent.OnToolErrorCallback{toolErrorCallback},
		BeforeModelCallbacks:     []llmagent.BeforeModelCallback{beforeModel},
		DisallowTransferToParent: true, DisallowTransferToPeers: true,
	}
	if purposes != nil {
		config.BeforeModelCallbacks = []llmagent.BeforeModelCallback{purposes.declare, beforeModel}
		config.AfterModelCallbacks = []llmagent.AfterModelCallback{purposes.extract}
	}
	agentRoot, err := llmagent.New(config)
	if err != nil {
		return Result{}, fmt.Errorf("create Engine agent: %w", err)
	}
	adkRunner, err := runner.NewInMemory(r.AppName, agentRoot)
	if err != nil {
		return Result{}, fmt.Errorf("create Engine runner: %w", err)
	}
	return (&agentExecution{
		request: request, ctx: ctx, sink: sink, sinkFailure: sinkFailure,
		adkRunner: adkRunner, sharedBudget: sharedBudget,
		loopCancel: loopCancel,
		toolCalls:  &toolCalls, modelIteration: &modelIteration,
		toolBudgetExceeded: &toolBudgetExceeded, startedToolCalls: &startedToolCalls,
		callbacks: callbacks,
	}).run(prompt)
}

func runADKTasks(ctx context.Context, tasks []func(context.Context)) {
	if len(tasks) == 1 {
		tasks[0](ctx)
		return
	}
	var workers sync.WaitGroup
	queue := make(chan func(context.Context))
	for range min(8, len(tasks)) {
		workers.Go(func() {
			for task := range queue {
				task(ctx)
			}
		})
	}
	for _, task := range tasks {
		queue <- task
	}
	close(queue)
	workers.Wait()
}

func observationReference(value any) string {
	if object, ok := value.(map[string]any); ok {
		id, _ := object["observation_id"].(string)
		return id
	}
	return ""
}

func allowedInternalToolSource(source string) bool {
	switch strings.TrimSpace(source) {
	case "diagnosis-investigation", "diagnosis-scope", "engine-context", "expert-knowledge", builtinSkillSource:
		return true
	default:
		return false
	}
}

// functionResponseObservation converts one ADK FunctionResponse into the
// bounded observation shape used by the execution timeline. ADK can merge
// several independent responses into one user event, so this helper keeps the
// canonical tool/resource identity alongside the model-facing alias.
func functionResponseObservation(request Request, response *genai.FunctionResponse) map[string]any {
	item := map[string]any{"outcome": "success"}
	if response == nil {
		item["observation"] = summarizeObservation(nil)
		return item
	}
	modelToolName := strings.TrimSpace(response.Name)
	binding := resolvedToolBinding(request, modelToolName)
	toolName := modelToolName
	resourceID := ""
	if binding.definition.Name != "" {
		toolName = binding.definition.Name
		resourceID = binding.definition.ResourceID
	}
	if toolName != "" {
		item["tool"] = toolName
	}
	if modelToolName != "" && modelToolName != toolName {
		item["model_tool"] = modelToolName
	}
	if resourceID != "" {
		item["resource_id"] = resourceID
	}
	if response.ID != "" {
		item["call_id"] = response.ID
	}

	var observation any
	if response.Response != nil {
		observation = response.Response
		if output, ok := response.Response["output"]; ok {
			observation = output
		}
		if _, failed := response.Response["error"]; failed || response.Response["error_code"] == "no_matches" {
			item["outcome"] = "error"
		}
	}
	item["observation"] = summarizeObservation(observation)
	return item
}

// emitModelResumed marks the barrier between a completed tool batch and the
// next model turn. It intentionally emits one event for the whole batch: ADK
// executes same-turn independent calls concurrently, and the model should
// reason over all of their observations together.
func emitModelResumed(sink EventSink, executionID string, iteration int, observations []map[string]any) {
	anyError := false
	allError := true
	for _, observation := range observations {
		if strings.EqualFold(fmt.Sprint(observation["outcome"]), "error") {
			anyError = true
		} else {
			allError = false
		}
	}
	outcome := "success"
	if allError {
		outcome = "error"
	} else if anyError {
		outcome = "partial"
	}
	payload := map[string]any{
		"iteration":    iteration,
		"tool_count":   len(observations),
		"parallel":     len(observations) > 1,
		"observations": observations,
		"outcome":      outcome,
	}
	_ = sink(Event{ExecutionID: executionID, Type: "model.resumed", Status: StatusRunning, Payload: payload})
}

func agentToolAllowed(profile *Expert, declared []string, restricted bool, name string) bool {
	if len(declared) > 0 {
		allowed := false
		for _, item := range declared {
			if strings.TrimSpace(item) == name {
				allowed = true
				break
			}
		}
		if !allowed {
			return false
		}
	} else if restricted {
		return false
	}
	if profile == nil || len(profile.AllowedTools) == 0 {
		return true
	}
	for _, allowed := range profile.AllowedTools {
		if strings.TrimSpace(allowed) == name {
			return true
		}
	}
	return false
}

func resolvedToolBinding(request Request, name string) toolBinding {
	for _, binding := range buildToolBindings(resolvedToolDefinitions(request)) {
		if binding.modelName == name {
			return binding
		}
	}
	return toolBinding{}
}

func resolvedToolDefinitions(request Request) []ToolDefinition {
	if request.ResolvedContext == nil {
		return nil
	}
	return request.ResolvedContext.Tools
}

func executionPrompt(request Request) (string, error) {
	payload := make(map[string]any, len(request.Input)+4)
	for key, value := range request.Input {
		if isModelInternalIDField(key) || request.Context.DynamicResources && (key == "application_contexts" || key == "target_resource_ids") {
			continue
		}
		payload[key] = StripModelInternalIDs(value)
	}
	if request.Task != "" {
		payload["task"] = request.Task
	}
	if len(request.Messages) > 0 {
		messages := request.Messages
		if request.conversationText() && messages[len(messages)-1].Role == "user" {
			payload["current_question"] = messages[len(messages)-1].Content
			messages = messages[:len(messages)-1]
		}
		payload["conversation"] = messages
	}
	// Context providers may collect a small, read-only snapshot while resolving
	// the selected resources (for example a PostgreSQL health check or MCP
	// server metadata). Make that environment feedback available on the first
	// model turn as well as subsequent tool observations. It is normalized,
	// redacted and bounded by summarizeObservation because connector/MCP data
	// is untrusted and may contain credentials or unexpectedly large payloads.
	if request.ResolvedContext != nil && len(request.ResolvedContext.Facts) > 0 {
		payload["environment_facts"] = StripModelInternalIDs(summarizeObservation(request.ResolvedContext.Facts))
	}
	if request.Context.DynamicResources && request.Context.dynamicResourceCount > 0 {
		payload["target_count"] = request.Context.dynamicResourceCount
		for k, v := range request.ResolvedContext.targetSummary {
			payload[k] = v
		}
	} else if request.ResolvedContext != nil && len(request.ResolvedContext.Resources) > 0 {
		selectedResources := make([]map[string]string, 0, len(request.ResolvedContext.Resources))
		for _, resource := range request.ResolvedContext.Resources {
			selected := map[string]string{}
			if name := strings.TrimSpace(resource.Name); name != "" {
				selected["name"] = name
			}
			if kind := strings.TrimSpace(resource.Kind); kind != "" {
				selected["kind"] = kind
			}
			if form := strings.TrimSpace(resource.Form); form != "" {
				selected["form"] = form
			}
			if len(selected) > 0 {
				selectedResources = append(selectedResources, selected)
			}
		}
		if len(selectedResources) > 0 {
			payload["selected_resources"] = selectedResources
		}
	}
	if len(payload) == 0 {
		return "请完成当前任务。", nil
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("Engine input must be JSON serializable: %w", err)
	}
	return string(encoded), nil
}

func failedResult(executionID string, calls int64, ctx context.Context, err error) (Result, error) {
	code := "agent"
	status := StatusFailed
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		code, status = "timeout", StatusCancelled
	} else if errors.Is(ctx.Err(), context.Canceled) {
		code, status = "cancelled", StatusCancelled
	} else if errors.Is(err, context.DeadlineExceeded) {
		code = "provider_timeout"
	} else if errors.Is(err, context.Canceled) {
		code = "provider_interrupted"
	}
	return Result{ExecutionID: executionID, Status: status, ErrorCode: code, ErrorMessage: publicError(err), ToolCallCount: int(calls)}, err
}

// toolDecisionProgressText keeps tool-call progress useful without exposing
// function names or model-private reasoning when the model emits no narration.
func toolDecisionProgressText(names []string) string {
	labels := map[string]string{
		"diagnosis_scope_teams":         "查看团队列表",
		"diagnosis_scope_projects":      "查看项目列表",
		"diagnosis_scope_applications":  "查看应用列表",
		"diagnosis_application_context": "核对应用配置和依赖",
		"diagnosis_scope_topology":      "查看项目拓扑",
		"diagnosis_investigate":         "分头排查相关问题",
		"list_resource_targets":         "确认涉及的资源",
		"load_resource_context":         "查看资源详情",
		"read_observation":              "查看之前的完整记录",
		"read_builtin_skill":            "查看相关排查方法",
		"search_auxiliary_knowledge":    "查找相关知识文档",
		"host_processes":                "检查主机进程",
		"repository_tree":               "读取代码仓库目录结构",
		"repository_file":               "读取代码文件内容",
		"repository_search":             "检索代码仓库内容",
		"repository_branches":           "读取代码分支和提交信息",
		"repository_status":             "检查代码仓库状态",
		"repository_metadata":           "读取代码仓库元数据",
	}
	actions := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.SplitN(strings.ToLower(strings.TrimSpace(name)), "__resource_", 2)[0]
		if label := labels[name]; label != "" && !slices.Contains(actions, label) {
			actions = append(actions, label)
		}
	}
	switch len(actions) {
	case 1:
		return "正在" + actions[0] + "。"
	case 2, 3:
		return "正在并行" + strings.Join(actions, "、") + "。"
	default:
		return "正在继续排查。"
	}
}

func missingCapabilities(actual, required []string) []string {
	missing := make([]string, 0)
	for _, value := range required {
		value = strings.TrimSpace(value)
		if value == "" || slices.Contains(actual, value) || slices.Contains(missing, value) {
			continue
		}
		missing = append(missing, value)
	}
	return missing
}

func validateJSON(schemaRaw json.RawMessage, value []byte) error {
	var schemaValue any
	if err := json.Unmarshal(schemaRaw, &schemaValue); err != nil {
		return err
	}
	var data any
	if err := json.Unmarshal(value, &data); err != nil {
		return errors.New("value must be valid JSON")
	}
	compiler := tekurischema.NewCompiler()
	if err := compiler.AddResource("memory://engine-schema.json", schemaValue); err != nil {
		return err
	}
	schema, err := compiler.Compile("memory://engine-schema.json")
	if err != nil {
		return err
	}
	return schema.Validate(data)
}

func publicError(err error) string {
	if err == nil {
		return ""
	}
	message := scrubVisibleText(strings.TrimSpace(err.Error()))
	return truncateUTF8(message, 1000)
}

// SafeErrorMessage returns the bounded, credential-redacted form suitable for
// API responses and user-visible execution events. Internal callers should
// still retain the original error for classification and logging.
func SafeErrorMessage(err error) string {
	return publicError(err)
}

func classifyToolResponseError(message string) string {
	lower := strings.ToLower(message)
	switch {
	case strings.Contains(lower, "not found"):
		return "tool_not_found"
	case strings.Contains(lower, "denied"), strings.Contains(lower, "forbidden"):
		return "tool_denied"
	case strings.Contains(lower, "invalid"), strings.Contains(lower, "argument"), strings.Contains(lower, "required"), strings.Contains(lower, "validating"):
		return "tool_validation"
	default:
		return "tool_execution"
	}
}

// summarizeObservation creates safe, bounded environment feedback for the UI
// and the next model turn. Tool output is untrusted and may contain secrets or
// very large logs, so redact recursively and cap the serialized representation.
func summarizeObservation(value any) any {
	// Normalize through JSON so typed maps/slices returned by an MCP adapter
	// receive the same recursive redaction as map[string]any values.
	normalized := value
	if encoded, err := json.Marshal(value); err == nil {
		var generic any
		if json.Unmarshal(encoded, &generic) == nil {
			normalized = generic
		}
	}
	redacted := scrubObservationText(redactValue(normalized))
	encoded, err := json.Marshal(redacted)
	if err != nil {
		return "工具返回了无法展示的结果"
	}
	if len(encoded) <= maxObservationBytes {
		return redacted
	}
	if object, ok := redacted.(map[string]any); ok {
		// Preserve diagnostic signal before verbose payloads such as logs or
		// query rows. The omitted fields remain available through observation
		// paging when the model needs exact details.
		priority := make(map[string]any)
		for key, item := range object {
			lower := strings.ToLower(key)
			if strings.Contains(lower, "error") || strings.Contains(lower, "status") || strings.Contains(lower, "state") || strings.Contains(lower, "count") || strings.Contains(lower, "total") || strings.Contains(lower, "message") || strings.Contains(lower, "duration") {
				priority[key] = item
			}
		}
		if len(priority) > 0 {
			encodedPriority, _ := json.Marshal(priority)
			if len(encodedPriority) < maxObservationBytes {
				priority["details_truncated"] = true
				return priority
			}
		}
	}
	return map[string]any{"summary": truncateBytesUTF8(string(encoded), maxObservationBytes), "truncated": true}
}

// Tool observations are bounded independently from the provider output budget.
// The larger bound allows docker logs and similar diagnostics to retain a
// useful 200-line window while still preventing an unbounded tool response from
// consuming the model context. Exact values remain available through the
// read_observation paging tool.
const maxObservationBytes = 256 << 10
const maxObservationTextRunes = 64000
const maxObservationStoreBytes = 32 << 20

var sensitiveProgressPattern = regexp.MustCompile(`(?i)(\b(?:bearer|token|password|secret|credential|api[\s_-]*key|authorization|private[\s_-]*key|access[\s_-]*key|client[\s_-]*secret)\b\s*(?:[:=]\s*))(?:bearer\s+)?[^\s,;]+`)
var sensitiveJSONPattern = regexp.MustCompile(`(?i)(["']?(?:bearer|token|password|secret|credential|api[\s_-]*key|authorization|private[\s_-]*key|access[\s_-]*key|client[\s_-]*secret)["']?\s*:\s*)("(?:\\.|[^"\\])*"|[^,\s}\]]+)`)

func safeProgressText(value string, maxRunes int) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = sensitiveProgressPattern.ReplaceAllString(value, `$1[REDACTED]`)
	return truncateUTF8(value, maxRunes)
}

func safeStreamingDelta(value string, maxRunes int) string {
	// Whitespace is meaningful in Markdown (for example the space after `##`
	// and the blank line separating a heading from its paragraph). Only an
	// actually empty provider chunk may be discarded.
	if value == "" {
		return ""
	}
	value = sensitiveProgressPattern.ReplaceAllString(value, `$1[REDACTED]`)
	if maxRunes <= 0 {
		return value
	}
	return truncateUTF8(value, maxRunes)
}

// SafeDisplayText redacts a reassembled stream, including secrets split across chunks.
func SafeDisplayText(value string) string { return scrubVisibleText(value) }

func scrubVisibleText(value string) string {
	value = sensitiveProgressPattern.ReplaceAllString(value, `$1[REDACTED]`)
	value = sensitiveJSONPattern.ReplaceAllStringFunc(value, func(match string) string {
		parts := sensitiveJSONPattern.FindStringSubmatch(match)
		if len(parts) != 3 {
			return `[REDACTED]`
		}
		replacement := `[REDACTED]`
		if strings.HasPrefix(strings.TrimSpace(parts[2]), `"`) {
			replacement = `"[REDACTED]"`
		}
		return parts[1] + replacement
	})
	return value
}

func truncateUTF8(value string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	return string(runes[:maxRunes]) + "…"
}

func truncateBytesUTF8(value string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len([]byte(value)) <= maxBytes {
		return value
	}
	ellipsis := []byte("…")
	if maxBytes < len(ellipsis) {
		bytes := []byte(value)
		limit := maxBytes
		for limit > 0 && !utf8.Valid(bytes[:limit]) {
			limit--
		}
		return string(bytes[:limit])
	}
	limit := maxBytes - len(ellipsis)
	bytes := []byte(value)
	for limit > 0 && !utf8.Valid(bytes[:limit]) {
		limit--
	}
	return string(bytes[:limit]) + string(ellipsis)
}

func scrubObservationText(value any) any {
	switch item := value.(type) {
	case string:
		return safeProgressText(item, maxObservationTextRunes)
	case map[string]any:
		result := make(map[string]any, len(item))
		for key, nested := range item {
			result[key] = scrubObservationText(nested)
		}
		return result
	case []any:
		result := make([]any, len(item))
		for index, nested := range item {
			result[index] = scrubObservationText(nested)
		}
		return result
	default:
		return value
	}
}

// estimateRequestTokens intentionally uses a conservative character heuristic
// because providers do not expose a tokenizer through the neutral ADK API.
func estimateRequestTokens(req *model.LLMRequest) int {
	if req == nil {
		return 0
	}
	b, _ := json.Marshal(req.Contents)
	if req.Config != nil {
		c, _ := json.Marshal(req.Config)
		b = append(b, c...)
	}
	return (len(b) + 3) / 4
}

// trimContext keeps the system prompt, the initial user task, and the latest
// complete turns. Function-call/response pairs are retained as atomic groups
// so providers never receive an invalid tool conversation. It returns the
// observation IDs found in evicted responses, allowing executionState to keep
// a compact, evidence-backed index available to later turns.
func trimContextMessages(req *model.LLMRequest, budget int) ([]string, int) {
	if len(req.Contents) < 4 || budget <= 0 {
		return nil, 0
	}
	maxBytes := budget * 4
	contents := req.Contents
	start := len(contents) - 1
	initial, _ := json.Marshal(contents[0])
	used := len(initial)
	for start >= 1 {
		candidate := contents[start]
		groupStart := start
		// Keep function call and its following response together.
		if candidate != nil && candidate.Role == genai.RoleUser && start > 1 && contents[start-1] != nil && contents[start-1].Role == genai.RoleModel {
			groupStart = start - 1
		}
		group := contents[groupStart : start+1]
		encoded, _ := json.Marshal(group)
		if start != len(contents)-1 && used+len(encoded) > maxBytes {
			break
		}
		used += len(encoded)
		start = groupStart - 1
	}
	if start < 1 {
		return nil, 0
	}
	keep := make([]*genai.Content, 1, len(contents)-start)
	keep[0] = contents[0]
	req.Contents = append(keep, contents[start+1:]...)
	return observationIDsFromContents(contents[1 : start+1]), start
}

func observationIDsFromContents(contents []*genai.Content) []string {
	ids := make([]string, 0)
	seen := make(map[string]struct{})
	for _, content := range contents {
		if content == nil {
			continue
		}
		for _, part := range content.Parts {
			if part == nil || part.FunctionResponse == nil {
				continue
			}
			id := observationIDFromResponse(part.FunctionResponse.Response)
			if id == "" {
				continue
			}
			if _, duplicate := seen[id]; duplicate {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	return ids
}

func observationIDFromResponse(response map[string]any) string {
	if response == nil {
		return ""
	}
	output, ok := response["output"].(map[string]any)
	if !ok {
		return ""
	}
	id, _ := output["observation_id"].(string)
	return strings.TrimSpace(id)
}

func streamingMode(stream bool) agent.StreamingMode {
	if stream {
		return agent.StreamingModeSSE
	}
	return agent.StreamingModeNone
}
