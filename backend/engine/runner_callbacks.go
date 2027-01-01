package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"opsseek/backend/observability"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"
)

// agentRunCallbacks owns the state shared by ADK's per-tool and per-model
// callbacks. Keeping the callbacks together makes their budget and event
// accounting use the same execution state.
type agentRunCallbacks struct {
	beginModelTurn        func() bool
	loop                  agentLoopState
	request               Request
	model                 ModelBuildResult
	requestedOutputTokens int
	sink                  EventSink
	loopCancel            context.CancelFunc
	sharedBudget          *executionBudget
	state                 *executionState
	toolCalls             *atomic.Int64
	modelIteration        *atomic.Int64
	toolBudgetExceeded    *atomic.Bool
	startedToolCalls      *sync.Map
	modelTokenReservation func()
	promptTokens          int
}

func (c *agentRunCallbacks) onToolError(toolCtx agent.Context, failedTool tool.Tool, args map[string]any, toolErr error) (map[string]any, error) {
	// functiontool validates arguments before entering our handler. Such a
	// failure must still be visible in the same tool lifecycle as gateway
	// failures, while calls that reached the handler are already covered by
	// PolicyGateway and are marked in startedToolCalls.
	callID := ""
	if toolCtx != nil {
		callID = strings.TrimSpace(toolCtx.FunctionCallID())
	}
	handled := false
	if callID != "" {
		_, handled = c.startedToolCalls.LoadOrStore(callID, struct{}{})
	}
	name := ""
	if failedTool != nil {
		name = strings.TrimSpace(failedTool.Name())
	}
	binding := resolvedToolBinding(c.request, name)
	definition := binding.definition
	if definition.Name == "" {
		definition.Name = name
	}
	count := int64(c.toolCalls.Load())
	if !handled {
		count = c.toolCalls.Add(1)
		if c.sharedBudget != nil {
			c.sharedBudget.addToolCall()
		}
	}
	call := ToolCall{
		ExecutionID: c.request.ExecutionID, Sequence: int(count), ActorID: c.request.ActorID,
		ScopeID: c.request.ScopeID, ResourceID: definition.ResourceID, Name: definition.Name,
		ModelToolName: name,
		ProviderID:    c.request.ProviderID, ModelName: c.request.ModelName,
		Arguments: args, Iteration: int(c.modelIteration.Load()), CallID: callID,
	}
	message := publicError(toolErr)
	if message == "" {
		message = "工具参数校验失败"
	}
	code := classifyToolResponseError(message)
	if !handled && (count > int64(c.request.Budget.MaxToolCalls) || c.sharedBudget != nil && c.sharedBudget.exceededToolCalls()) {
		message = "tool call budget exceeded"
		code = "tool_budget"
		c.toolBudgetExceeded.Store(true)
		c.loopCancel()
	}
	completedAt := time.Now().UTC()
	if !handled && c.request.ToolGateway != nil {
		c.request.ToolGateway.recordToolCall(ToolCallRecord{
			ExecutionID: c.request.ExecutionID, Sequence: call.Sequence,
			ProviderID: call.ProviderID, ModelName: call.ModelName,
			ResourceID: call.ResourceID, ToolName: call.Name, Arguments: call.Arguments,
			Status: StatusFailed, ErrorCode: code, Error: message,
			StartedAt: completedAt, CompletedAt: completedAt,
		})
	}
	if !handled && c.request.EventSink != nil {
		_ = c.request.EventSink(Event{ExecutionID: c.request.ExecutionID, Type: "tool.requested", Status: StatusRunning, Payload: toolEventPayload(call, call.Name, map[string]any{"arguments": redactValue(args)})})
		_ = c.request.EventSink(Event{ExecutionID: c.request.ExecutionID, Type: "tool.failed", Status: StatusFailed, Payload: toolEventPayload(call, call.Name, map[string]any{
			"arguments": redactValue(args), "error": message, "error_code": code,
			"output": map[string]any{"error": message}, "duration_ms": int64(0),
		})})
	}
	// Return the bounded, explicitly untrusted observation to ADK so a later
	// model turn can correct the call.
	return map[string]any{
		"output": map[string]any{"error": message, "error_code": code},
		"error":  message, "error_code": code,
		"untrusted": true, "engine_observation": true,
	}, nil
}

var errTokenBudget = errors.New("total token budget exhausted")

func (c *agentRunCallbacks) beforeModel(_ agent.Context, req *model.LLMRequest) (*model.LLMResponse, error) {
	if req == nil {
		return nil, nil
	}
	if !c.beginModelTurn() {
		return nil, errors.New("iteration budget exceeded")
	}
	if c.sharedBudget != nil && c.sharedBudget.tokens.Load() >= c.sharedBudget.maxTokens {
		return nil, fmt.Errorf("%w before model request (%d / %d)", errTokenBudget, c.sharedBudget.tokens.Load(), c.sharedBudget.maxTokens)
	}
	if req.Config == nil {
		req.Config = &genai.GenerateContentConfig{}
	}
	temperature := float32(c.model.Temperature)
	req.Config.Temperature = &temperature
	maxOutput := 128000
	for _, limit := range []int{c.model.MaxOutputTokens, c.requestedOutputTokens} {
		if limit > 0 {
			maxOutput = min(maxOutput, limit)
		}
	}
	if window := c.model.ContextWindowTokens; window > 0 {
		started := time.Now()
		config, _ := json.Marshal(req.Config)
		reserve := min(maxOutput, max(256, window/8))
		ids, count := trimContextMessages(req, window-reserve-256-(len(config)+3)/4)
		compacted := c.state.markCompacted(ids)
		if count > 0 && c.sink != nil {
			_ = c.sink(Event{ExecutionID: c.request.ExecutionID, Type: EventContextCompacted, Status: StatusRunning, Payload: map[string]any{
				"reason": "model_context_window_budget", "evicted_message_count": count, "iteration": c.modelIteration.Load(),
				"evicted_observation_count": len(ids), "compacted_observations": compacted,
				"retained_evidence_count": c.state.retainedEvidenceCount(), "readback_available": len(ids) > 0,
				"duration_ms": time.Since(started).Milliseconds(),
			}})
		}
	}
	stateText := c.state.prompt()
	if req.Config.SystemInstruction == nil {
		req.Config.SystemInstruction = genai.NewContentFromText(stateText, genai.RoleModel)
	} else {
		parts := make([]*genai.Part, 0, len(req.Config.SystemInstruction.Parts)+1)
		for _, part := range req.Config.SystemInstruction.Parts {
			if part != nil && !strings.HasPrefix(part.Text, "Execution state (machine-maintained") {
				parts = append(parts, part)
			}
		}
		parts = append(parts, &genai.Part{Text: stateText})
		req.Config.SystemInstruction.Parts = parts
	}
	promptTokens := estimateRequestTokens(req)
	c.promptTokens = promptTokens
	if c.sink != nil {
		encoded, _ := json.Marshal(summarizeObservation(req))
		payload := map[string]any{
			"iteration": c.modelIteration.Load(), "prompt_tokens": promptTokens,
			"summary": safeProgressText(string(encoded), 480),
		}
		if observability.FullContentCaptureEnabled() {
			payload["content"] = string(encoded)
		}
		_ = c.sink(Event{ExecutionID: c.request.ExecutionID, Type: "model.input", Status: StatusRunning, Payload: payload})
	}
	if c.model.ContextWindowTokens > 0 {
		remaining := c.model.ContextWindowTokens - promptTokens - 256
		if remaining < maxOutput {
			maxOutput = remaining
		}
	}
	if maxOutput < 1 {
		return nil, errors.New("model context window has no room for output after prompt and safety margin")
	}
	return nil, c.reserveModel(req, maxOutput)
}

func (c *agentRunCallbacks) reserveModel(req *model.LLMRequest, maxOutput int) error {
	if c.sharedBudget != nil {
		var ok bool
		var headroom int64
		if c.request.delegated() {
			headroom = c.sharedBudget.parentPrompt.Load() + min(c.sharedBudget.maxTokens/4, 8192)
		} else if c.request.Investigation != nil {
			c.sharedBudget.parentPrompt.Store(int64(c.promptTokens))
		}
		maxOutput, c.modelTokenReservation, ok = c.sharedBudget.reserveModelTokens(c.promptTokens, maxOutput, headroom)
		if !ok {
			return fmt.Errorf("%w: no room for another model request", errTokenBudget)
		}
	}
	req.Config.MaxOutputTokens = int32(maxOutput)
	return nil
}

func (c *agentRunCallbacks) releaseTokenReservation() {
	if c.modelTokenReservation == nil {
		return
	}
	c.modelTokenReservation()
	c.modelTokenReservation = nil
}

func (c *agentRunCallbacks) accountUnpublished(req *model.LLMRequest, metadata *genai.GenerateContentResponseUsageMetadata) error {
	c.loop.turn.observeUsage(metadata, false)
	c.loop.unpublished.add(c.loop.settleUsage(c.sharedBudget, c.promptTokens))
	c.releaseTokenReservation()
	if c.loop.totalTokens >= c.request.Budget.MaxTokens {
		return errTokenBudget
	}
	return c.reserveModel(req, int(req.Config.MaxOutputTokens))
}
