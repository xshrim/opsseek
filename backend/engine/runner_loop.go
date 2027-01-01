package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/adk/v2/agent"

	"google.golang.org/adk/v2/platform"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/genai"
)

type agentLoopState struct {
	unpublished                                 turnUsage
	estimated                                   bool
	output                                      strings.Builder
	lastToolEnd                                 int
	promptTokens, completionTokens, totalTokens int64
	iterations                                  int
	turn                                        modelTurnState
	holdDraft, iterationDenied                  bool
}

func (request Request) interactiveDiagnosis() bool {
	return request.Purpose == PurposeDiagnosis && request.Profile == ProfileInteractive
}

func (request Request) conversationText() bool {
	return request.interactiveDiagnosis() &&
		len(request.OutputSchema) == 0 && (request.ResolvedExpert == nil || len(request.ResolvedExpert.OutputSchema) == 0)
}

func (state *agentLoopState) commitText(request Request, sink EventSink) {
	if !state.turn.open {
		return
	}
	if !request.conversationText() {
		if !state.turn.hasFunctionCall {
			state.output.WriteString(state.turn.output(sink != nil))
		}
		return
	}
	if state.holdDraft && !state.turn.hasFunctionCall {
		return
	}
	state.publishText(request, sink)
}

func (state *agentLoopState) publishText(request Request, sink EventSink) {
	if state.holdDraft {
		state.turn.streamText.Reset()
	}
	text := state.turn.publicText()
	if strings.TrimSpace(text) == "" {
		return
	}
	if state.output.Len() > 0 {
		state.output.WriteString("\n\n")
	}
	state.output.WriteString(text)
	if state.turn.hasFunctionCall {
		state.lastToolEnd = state.output.Len()
	}
	if sink != nil {
		streamed := state.turn.streamText.String()
		if suffix, ok := strings.CutPrefix(text, streamed); ok && suffix != "" {
			_ = sink(Event{ExecutionID: request.ExecutionID, Type: "assistant.delta", Status: StatusRunning, Payload: map[string]any{"text": suffix, "iteration": state.iterations}})
		}
	}
}

func (state *agentLoopState) partialOutput(streaming bool) string {
	text := state.output.String()
	if state.turn.open && !state.turn.hasFunctionCall && !state.holdDraft {
		next := state.turn.output(streaming)
		if text != "" && next != "" {
			text += "\n\n"
		}
		text += next
	}
	return scrubVisibleText(strings.TrimSpace(text))
}

func (state *agentLoopState) partialResult(request Request, toolCalls int64, streaming bool, status Status, code, message string) Result {
	return Result{
		ExecutionID: request.ExecutionID, Status: status, ErrorCode: code,
		ErrorMessage: message, Output: state.partialOutput(streaming),
		ToolCallCount: int(toolCalls),
	}
}

func (state *agentLoopState) beginTurn(request Request, sharedBudget *executionBudget, sink EventSink, iteration *atomic.Int64, model ModelBuildResult) bool {
	state.iterations++
	iteration.Store(int64(state.iterations))
	state.iterationDenied = state.iterations > request.Budget.MaxIterations || sharedBudget != nil && !sharedBudget.beginIteration(request.delegated())
	if state.iterationDenied {
		if sink != nil {
			_ = sink(Event{ExecutionID: request.ExecutionID, Type: "phase.changed", Status: StatusFailed, Payload: map[string]any{"phase": "budget_exceeded", "detail": "模型回合预算已用尽", "iteration": state.iterations, "reason": "iteration_budget"}})
		}
		return false
	}
	state.turn.begin()
	if sink != nil {
		_ = sink(Event{ExecutionID: request.ExecutionID, Type: "model.started", Status: StatusRunning, Payload: map[string]any{"iteration": state.iterations, "provider_id": model.ProviderID, "provider_name": model.ProviderName, "provider_revision": model.ProviderRevision, "model_name": model.ModelName, "detail": "正在分析当前目标并评估下一步"}})
	}
	return true
}

func (state *agentLoopState) commitTurn(sharedBudget *executionBudget, callbacks *agentRunCallbacks) {
	if !state.turn.open {
		return
	}
	usage := state.settleUsage(sharedBudget, callbacks.promptTokens)
	usage.add(state.unpublished)
	state.unpublished = turnUsage{}
	if callbacks.sink != nil {
		payload := map[string]any{"iteration": state.iterations, "has_tool_calls": state.turn.hasFunctionCall,
			"input_tokens": usage.input, "output_tokens": usage.output, "total_tokens": usage.total, "estimated": usage.estimated}
		_ = callbacks.sink(Event{Type: "model.completed", Status: StatusRunning, Payload: payload})
	}
	callbacks.releaseTokenReservation()
	state.turn.open = false
}

type turnUsage struct {
	input, output, total int64
	estimated            bool
}

func (u *turnUsage) add(other turnUsage) {
	u.input += other.input
	u.output += other.output
	u.total += other.total
	u.estimated = u.estimated || other.estimated
}

// A supplied total is authoritative, even when the provider omits the split.
// Only estimate missing counts for a response we actually observed.
func (state *agentLoopState) settleUsage(shared *executionBudget, prompt int) turnUsage {
	t := &state.turn
	var u turnUsage
	if m := t.usage; m != nil {
		u.input = int64(max(0, m.PromptTokenCount))
		u.output = int64(max(0, m.CandidatesTokenCount))
		u.total = int64(max(0, m.TotalTokenCount))
	}
	bytes := max(t.partialText.Len(), t.text.Len()) + t.callBytes
	if u.total > 0 {
		if u.input > 0 && u.output == 0 {
			u.output = max(0, u.total-u.input)
		}
		if u.output > 0 && u.input == 0 {
			u.input = max(0, u.total-u.output)
		}
	} else if bytes > 0 || t.usage != nil {
		if u.input == 0 && prompt > 0 {
			u.input = int64(prompt)
			u.estimated = true
		}
		if u.output == 0 && bytes > 0 {
			u.output = int64((bytes + 3) / 4)
			u.estimated = true
		}
		u.total = u.input + u.output
	}
	state.promptTokens += u.input
	state.completionTokens += u.output
	state.totalTokens += u.total
	state.estimated = state.estimated || u.estimated
	if shared != nil {
		shared.addTokens(u.total)
	}
	t.usage = nil
	t.usageFinal = false
	return u
}

type agentExecution struct {
	request            Request
	ctx                context.Context
	sink               EventSink
	sinkFailure        *runnerSinkFailure
	adkRunner          *runner.Runner
	sharedBudget       *executionBudget
	loopCancel         context.CancelFunc
	toolCalls          *atomic.Int64
	modelIteration     *atomic.Int64
	toolBudgetExceeded *atomic.Bool
	startedToolCalls   *sync.Map
	callbacks          *agentRunCallbacks
}

// Allow for a context load, a resource read and the final answer.
const applicationFollowUpTurns = 3

func (execution *agentExecution) canFollowUp(state *agentLoopState) bool {
	b := execution.request.Budget
	needed := int64(applicationFollowUpTurns * (execution.callbacks.promptTokens + len(state.turn.publicText()) + 256))
	if execution.toolCalls.Load() >= int64(b.MaxToolCalls) || state.totalTokens+needed > b.MaxTokens {
		return false
	}
	shared := execution.sharedBudget
	return shared == nil || shared.iterations.Load()+applicationFollowUpTurns <= shared.maxIterations &&
		shared.toolCalls.Load() < shared.maxToolCalls && shared.tokens.Load()+shared.reservedTokens.Load()+needed <= shared.maxTokens
}

func (execution *agentExecution) run(prompt string) (result Result, err error) {
	request := execution.request
	ctx := platform.WithTaskRunner(execution.ctx, runADKTasks)
	sink := execution.sink
	sinkFailure := execution.sinkFailure
	adkRunner := execution.adkRunner
	sharedBudget := execution.sharedBudget
	toolCalls := execution.toolCalls
	modelIteration := execution.modelIteration
	toolBudgetExceeded := execution.toolBudgetExceeded
	callbacks := execution.callbacks
	defer callbacks.releaseTokenReservation()
	state := &callbacks.loop
	defer func() {
		// Include the last partial usage sample even when ADK interrupts a turn.
		if state.turn.open {
			state.settleUsage(sharedBudget, callbacks.promptTokens)
		}
		result.Estimated = state.estimated
		result.PromptTokens, result.CompletionTokens, result.TotalTokens = state.promptTokens, state.completionTokens, state.totalTokens
	}()
	interactiveDiagnosis := request.interactiveDiagnosis()
	checkApplication := request.conversationText() && request.Context.InvestigateApplication && request.Context.coverage != nil && request.Context.Targets != nil && request.ToolGateway != nil
	// Open each turn before ADK builds its input, including provider latency.
	callbacks.beginModelTurn = func() bool {
		if state.turn.open {
			return true
		}
		state.holdDraft = checkApplication && state.iterations+1+applicationFollowUpTurns <= request.Budget.MaxIterations &&
			request.Context.coverage.needsApplicationRead(request.Context.Targets)
		return state.beginTurn(request, sharedBudget, sink, modelIteration, callbacks.model)
	}
	for {
		if !callbacks.beginModelTurn() {
			return state.partialResult(request, toolCalls.Load(), sink != nil, StatusFailed, "iteration_budget", "iteration budget exceeded"), errors.New("iteration budget exceeded")
		}
		for event, eventErr := range adkRunner.Run(ctx, request.ActorID, request.ExecutionID, genai.NewContentFromText(prompt, genai.RoleUser), agent.RunConfig{StreamingMode: streamingMode(request.Stream)}) {
			if eventErr != nil {
				if state.iterationDenied {
					return state.partialResult(request, toolCalls.Load(), sink != nil, StatusFailed, "iteration_budget", "iteration budget exceeded"), eventErr
				}
				if sinkErr := sinkFailure.get(); sinkErr != nil {
					return state.partialResult(request, toolCalls.Load(), sink != nil, StatusFailed, "event_sink", publicError(sinkErr)), sinkErr
				}
				if toolBudgetExceeded.Load() {
					return state.partialResult(request, toolCalls.Load(), sink != nil, StatusFailed, "tool_budget", "tool call budget exceeded"), errors.New("tool call budget exceeded")
				}
				result, runErr := failedResult(request.ExecutionID, toolCalls.Load(), ctx, eventErr)
				result.Output = state.partialOutput(sink != nil)
				return result, runErr
			}
			if event == nil {
				continue
			}
			// Partial usage may be cumulative. Only settle the turn once.
			state.turn.observeUsage(event.UsageMetadata, event.Partial)
			if event.ErrorCode != "" || event.ErrorMessage != "" {
				code := strings.TrimSpace(event.ErrorCode)
				if code == "" {
					code = "model_response"
				}
				message := strings.TrimSpace(event.ErrorMessage)
				if message == "" {
					message = strings.TrimSpace(event.ErrorCode)
				}
				if message == "" {
					message = "模型返回了无法处理的响应"
				}
				return state.partialResult(request, toolCalls.Load(), sink != nil, StatusFailed, code, publicError(errors.New(message))), errors.New(message)
			}
			if event.Content != nil {
				for _, part := range event.Content.Parts {
					if part == nil {
						continue
					}
					if part.FunctionCall != nil {
						state.turn.hasFunctionCall = true
						if !event.Partial {
							call, _ := json.Marshal(part.FunctionCall)
							state.turn.callBytes += len(call)
						}
						if name := strings.TrimSpace(part.FunctionCall.Name); name != "" && !slices.Contains(state.turn.toolNames, name) {
							state.turn.toolNames = append(state.turn.toolNames, name)
						}
					}
					// Thought parts are model-private reasoning. Do not expose or
					// persist them; only ordinary response text can be streamed.
					if part.Text != "" {
						if text := state.turn.addText(part.Text, event.Partial, part.Thought, sink); text != "" && !state.holdDraft {
							_ = sink(Event{ExecutionID: request.ExecutionID, Type: "assistant.delta", Status: StatusRunning, Payload: map[string]any{"text": text, "iteration": state.iterations}})
						}
					}
				}
				if event.Content.Role == genai.RoleUser {
					observations := execution.observeFunctionResponses(event.Content)
					if len(observations) > 0 && sink != nil {
						emitModelResumed(sink, request.ExecutionID, state.iterations, observations)
					}
					// A batch of function responses does not close another model turn.
					continue
				}
				if !event.Partial {
					state.commitText(request, sink)
					if state.turn.hasFunctionCall {
						decisionText := strings.TrimSpace(state.turn.text.String())
						if decisionText == "" {
							decisionText = strings.TrimSpace(state.turn.partialText.String())
						}
						decisionText = safeProgressText(decisionText, 2000)
						if decisionText == "" && !interactiveDiagnosis {
							decisionText = toolDecisionProgressText(state.turn.toolNames)
						}
						if sink != nil && decisionText != "" {
							_ = sink(Event{ExecutionID: request.ExecutionID, Type: "assistant.progress", Status: StatusRunning, Payload: map[string]any{"text": decisionText, "iteration": state.iterations, "kind": "tool_decision", "tool_count": len(state.turn.toolNames), "parallel": len(state.turn.toolNames) > 1, "in_answer": request.conversationText() && strings.TrimSpace(state.turn.output(true)) != ""}})
						}
					} else if sink != nil && !interactiveDiagnosis && state.turn.output(true) == "" {
						_ = sink(Event{ExecutionID: request.ExecutionID, Type: "assistant.progress", Status: StatusRunning, Payload: map[string]any{"text": "正在分析当前目标并评估下一步", "iteration": state.iterations, "kind": "analysis"}})
					}
					state.commitTurn(sharedBudget, callbacks)
				}
			} else if state.turn.open && !event.Partial {
				// A provider may send a usage-only/turn-complete response after the
				// streamed text. Close the turn so the next model request receives a
				// fresh iteration and flush any text accumulated in partial chunks.
				state.commitText(request, sink)
				state.commitTurn(sharedBudget, callbacks)
			}
			if state.totalTokens > request.Budget.MaxTokens || sharedBudget != nil && sharedBudget.exceededTokens() {
				usedTokens, maxTokens := state.totalTokens, request.Budget.MaxTokens
				if sharedBudget != nil {
					usedTokens, maxTokens = sharedBudget.tokens.Load(), sharedBudget.maxTokens
				}
				budgetDetail := fmt.Sprintf("模型累计 Token 预算已用尽（已使用 %d / %d；当前执行输入 %d，模型输出 %d）", usedTokens, maxTokens, state.promptTokens, state.completionTokens)
				if sink != nil {
					_ = sink(Event{ExecutionID: request.ExecutionID, Type: "phase.changed", Status: StatusFailed, Payload: map[string]any{"phase": "budget_exceeded", "detail": budgetDetail, "reason": "token_budget", "iteration": state.iterations, "used_tokens": usedTokens, "max_tokens": maxTokens, "prompt_tokens": state.promptTokens, "completion_tokens": state.completionTokens}})
				}
				return state.partialResult(request, toolCalls.Load(), sink != nil, StatusFailed, "token_budget", budgetDetail), errors.New(budgetDetail)
			}
		}
		if sinkErr := sinkFailure.get(); sinkErr != nil {
			return state.partialResult(request, toolCalls.Load(), sink != nil, StatusFailed, "event_sink", publicError(sinkErr)), sinkErr
		}
		if state.turn.open {
			state.commitText(request, sink)
			state.commitTurn(sharedBudget, callbacks)
		}
		if toolBudgetExceeded.Load() {
			return state.partialResult(request, toolCalls.Load(), sink != nil, StatusFailed, "tool_budget", "tool call budget exceeded"), errors.New("tool call budget exceeded")
		}
		if err := ctx.Err(); err != nil {
			code := "cancelled"
			if errors.Is(err, context.DeadlineExceeded) {
				code = "timeout"
			}
			return state.partialResult(request, toolCalls.Load(), sink != nil, StatusCancelled, code, publicError(err)), err
		}
		if !state.holdDraft || state.turn.hasFunctionCall || strings.TrimSpace(state.turn.publicText()) == "" {
			break
		}
		if !execution.canFollowUp(state) {
			state.publishText(request, sink)
			break
		}
		checkApplication = false
		prompt = "继续处理原问题，上一版草稿未发送。本轮尚未获得关联资源的直接观察。遵守原问题的范围和工具限制，选择最相关的 targets，加载后调用具体只读工具核实；如只问静态信息、用户限制调用或无法核验，直接回答并说明必要的限制。给出完整答复。"
	}
	// The model's final text is returned to API callers and may be persisted by
	// a business adapter. Apply the same credential redaction used for streamed
	// and persisted assistant events before exposing it through Result.Output.
	text := scrubVisibleText(strings.TrimSpace(state.output.String()))
	if text == "" || state.lastToolEnd == state.output.Len() {
		if sink != nil {
			_ = sink(Event{ExecutionID: request.ExecutionID, Type: "phase.changed", Status: StatusFailed, Payload: map[string]any{"phase": "failed", "detail": "模型未返回可展示的最终回答", "reason": "empty_output", "iteration": state.iterations}})
		}
		message := "模型未返回可展示的最终回答，请重试。"
		return Result{ExecutionID: request.ExecutionID, Status: StatusFailed, ErrorCode: "empty_output", ErrorMessage: message, ToolCallCount: int(toolCalls.Load())}, errors.New(message)
	}
	if len([]byte(text)) > request.Budget.MaxOutputBytes {
		if sink != nil {
			_ = sink(Event{ExecutionID: request.ExecutionID, Type: "phase.changed", Status: StatusFailed, Payload: map[string]any{"phase": "budget_exceeded", "detail": "最终输出大小超过预算", "reason": "output_budget", "iteration": state.iterations}})
		}
		return state.partialResult(request, toolCalls.Load(), sink != nil, StatusFailed, "output_budget", "output budget exceeded"), errors.New("output budget exceeded")
	}
	outputSchema := request.OutputSchema
	if len(outputSchema) == 0 && request.ResolvedExpert != nil {
		outputSchema = request.ResolvedExpert.OutputSchema
	}
	if len(outputSchema) > 0 {
		if err := validateJSON(outputSchema, []byte(text)); err != nil {
			return state.partialResult(request, toolCalls.Load(), sink != nil, StatusFailed, "agent_output_schema", publicError(err)), err
		}
	}
	if sink != nil && !request.deferCompletion {
		_ = sink(Event{ExecutionID: request.ExecutionID, Type: "assistant.completed", Status: StatusRunning, Payload: map[string]any{"text": scrubVisibleText(text), "iteration": state.iterations}})
		if sinkErr := sinkFailure.get(); sinkErr != nil {
			return state.partialResult(request, toolCalls.Load(), sink != nil, StatusFailed, "event_sink", publicError(sinkErr)), sinkErr
		}
	}
	result = Result{ExecutionID: request.ExecutionID, Status: StatusSucceeded, Output: text, ToolCallCount: int(toolCalls.Load())}
	return result, nil
}

func (execution *agentExecution) observeFunctionResponses(content *genai.Content) []map[string]any {
	observations := make([]map[string]any, 0)
	for _, part := range content.Parts {
		if part == nil || part.FunctionResponse == nil {
			continue
		}
		functionResponse := part.FunctionResponse
		response := functionResponse.Response
		observations = append(observations, functionResponseObservation(execution.request, functionResponse))

		// ADK's unknown-function errors bypass functiontool callbacks. Calls
		// handled by the gateway already emitted their own lifecycle events.
		if response == nil {
			continue
		}
		if handled, _ := response["engine_observation"].(bool); handled {
			continue
		}
		if functionResponse.ID != "" {
			if _, handled := execution.startedToolCalls.Load(functionResponse.ID); handled {
				continue
			}
		}
		if _, failed := response["error"]; !failed {
			continue
		}
		execution.recordADKFunctionFailure(functionResponse, response)
	}
	return observations
}

func (execution *agentExecution) recordADKFunctionFailure(functionResponse *genai.FunctionResponse, response map[string]any) {
	request := execution.request
	modelToolName := strings.TrimSpace(functionResponse.Name)
	binding := resolvedToolBinding(request, modelToolName)
	toolName, resourceID := modelToolName, ""
	if binding.definition.Name != "" {
		toolName, resourceID = binding.definition.Name, binding.definition.ResourceID
	}
	call := ToolCall{
		ExecutionID: request.ExecutionID, Sequence: int(execution.toolCalls.Add(1)),
		Iteration: int(execution.modelIteration.Load()), CallID: functionResponse.ID,
		ActorID: request.ActorID, ScopeID: request.ScopeID, ResourceID: resourceID,
		Name: toolName, ModelToolName: modelToolName,
		ProviderID: request.ProviderID, ModelName: request.ModelName,
	}
	if execution.sharedBudget != nil {
		execution.sharedBudget.addToolCall()
	}
	message := publicError(fmt.Errorf("%v", response["error"]))
	if message == "" {
		message = "工具调用失败"
	}
	code := classifyToolResponseError(message)
	if int64(call.Sequence) > int64(request.Budget.MaxToolCalls) || execution.sharedBudget != nil && execution.sharedBudget.exceededToolCalls() {
		message, code = "tool call budget exceeded", "tool_budget"
		execution.toolBudgetExceeded.Store(true)
		execution.loopCancel()
	}
	completedAt := time.Now().UTC()
	if request.ToolGateway != nil {
		request.ToolGateway.recordToolCall(ToolCallRecord{
			ExecutionID: call.ExecutionID, Sequence: call.Sequence,
			ProviderID: call.ProviderID, ModelName: call.ModelName,
			ResourceID: call.ResourceID, ToolName: call.Name, Arguments: call.Arguments,
			Status: StatusFailed, ErrorCode: code, Error: message,
			StartedAt: completedAt, CompletedAt: completedAt,
		})
	}
	if execution.sink != nil {
		_ = execution.sink(Event{ExecutionID: request.ExecutionID, Type: "tool.requested", Status: StatusRunning, Payload: toolEventPayload(call, call.Name, map[string]any{"arguments": redactValue(call.Arguments)})})
		_ = execution.sink(Event{ExecutionID: request.ExecutionID, Type: "tool.failed", Status: StatusFailed, Payload: toolEventPayload(call, call.Name, map[string]any{
			"error": message, "error_code": code,
			"output": summarizeObservation(response), "duration_ms": int64(0),
		})})
	}
}
