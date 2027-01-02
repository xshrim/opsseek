package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	adkjsonschema "github.com/google/jsonschema-go/jsonschema"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
)

type agentToolFactory struct {
	ctx              context.Context
	request          Request
	calls            *atomic.Int64
	iteration        *atomic.Int64
	stop             context.CancelFunc
	budgetExceeded   *atomic.Bool
	startedToolCalls *sync.Map
	state            *executionState
	sharedBudget     *executionBudget
}

func (factory *agentToolFactory) build() ([]tool.Tool, error) {
	result := make([]tool.Tool, 0)
	readers, err := factory.observationTools()
	if err != nil {
		return nil, err
	}
	result = append(result, readers...)
	resources, err := factory.resourceTools()
	if err != nil {
		return nil, err
	}
	result = append(result, resources...)
	internal, err := factory.internalTools()
	if err != nil {
		return nil, err
	}
	result = append(result, internal...)
	return result, nil
}

func (factory *agentToolFactory) observationTools() ([]tool.Tool, error) {
	request, calls, iteration := factory.request, factory.calls, factory.iteration
	stop, budgetExceeded, state := factory.stop, factory.budgetExceeded, factory.state
	sharedBudget := factory.sharedBudget
	result := make([]tool.Tool, 0)
	// A controlled paging tool lets the model retrieve large observations only
	// when needed, keeping the normal context compact.
	if len(request.InternalTools) > 0 || request.ResolvedContext != nil && request.ToolGateway != nil && len(request.ResolvedContext.Tools) > 0 {
		readTool, err := functiontool.New(functiontool.Config{Name: "read_observation", Description: "按 observation_id、offset、limit 分页读取之前工具结果"}, func(toolCtx agent.Context, args map[string]any) (map[string]any, error) {
			count := calls.Add(1)
			callID := toolCtx.FunctionCallID()
			if sharedBudget != nil {
				sharedBudget.addToolCall()
			}
			if count > int64(request.Budget.MaxToolCalls) || sharedBudget != nil && sharedBudget.exceededToolCalls() {
				if budgetExceeded != nil {
					budgetExceeded.Store(true)
				}
				if stop != nil {
					stop()
				}
				return map[string]any{"error": "tool call budget exceeded", "error_code": "tool_budget"}, nil
			}
			if request.EventSink != nil {
				for _, phase := range []string{"tool.requested", "tool.started"} {
					if err := request.EventSink(Event{ExecutionID: request.ExecutionID, Type: phase, Status: StatusRunning, Payload: map[string]any{"tool": "read_observation", "purpose": "分页读取先前的工具结果", "call_id": callID, "call_sequence": count, "iteration": iteration.Load()}}); err != nil {
						return nil, err
					}
				}
			}
			id, _ := args["observation_id"].(string)
			number := func(key string) int {
				switch value := args[key].(type) {
				case int:
					return value
				case int64:
					return int(value)
				case float64:
					return int(value)
				case json.Number:
					n, _ := value.Int64()
					return int(n)
				}
				return 0
			}
			offset, limit := number("offset"), number("limit")
			value, ok := state.read(id, offset, limit)
			if !ok {
				if request.EventSink != nil {
					if err := request.EventSink(Event{ExecutionID: request.ExecutionID, Type: "tool.failed", Status: StatusFailed, Payload: map[string]any{"tool": "read_observation", "call_id": callID, "call_sequence": count, "error": "observation not found", "error_code": "observation_not_found", "iteration": iteration.Load()}}); err != nil {
						return nil, err
					}
				}
				return map[string]any{"error": "observation not found"}, nil
			}
			if request.EventSink != nil {
				if err := request.EventSink(Event{ExecutionID: request.ExecutionID, Type: "tool.completed", Status: StatusSucceeded, Payload: map[string]any{"tool": "read_observation", "call_id": callID, "call_sequence": count, "iteration": iteration.Load(), "output": value}}); err != nil {
					return nil, err
				}
			}
			return map[string]any{"output": value, "engine_observation": true}, nil
		})
		if err != nil {
			return nil, fmt.Errorf("create observation reader tool: %w", err)
		}
		if readTool != nil && state != nil {
			result = append(result, readTool)
		}
	}
	return result, nil
}

func (factory *agentToolFactory) resourceTools() ([]tool.Tool, error) {
	request, calls, iteration := factory.request, factory.calls, factory.iteration
	stop, budgetExceeded := factory.stop, factory.budgetExceeded
	startedToolCalls, state := factory.startedToolCalls, factory.state
	sharedBudget := factory.sharedBudget
	result := make([]tool.Tool, 0)
	if request.ResolvedContext != nil && request.ToolGateway != nil {
		target := request.ResolvedContext.target
		for _, binding := range buildToolBindings(request.ResolvedContext.Tools) {
			definition := binding.definition
			modelToolName := binding.modelName
			if definition.Name == "" || definition.ResourceID == "" {
				continue
			}
			if !agentToolAllowed(request.ResolvedExpert, request.AllowedTools, request.RestrictTools, definition.Name) {
				continue
			}
			inputSchema, err := parseAgentToolSchema(definition, "tool")
			if err != nil {
				return nil, err
			}
			if request.Context.DynamicResources && !definition.ReadOnly {
				continue
			}
			item, err := functiontool.New(functiontool.Config{Name: modelToolName, Description: definition.Description, InputSchema: inputSchema}, func(toolCtx agent.Context, args map[string]any) (map[string]any, error) {
				if request.Context.dynamicMu != nil {
					request.Context.dynamicMu.RLock()
					defer request.Context.dynamicMu.RUnlock()
					if target != request.ResolvedContext.target {
						return nil, fmt.Errorf("%w: 当前目标已切换，请重新加载目标", ErrToolInvalid)
					}
				}
				implementation := request.ResolvedContext.tool(definition.ResourceID, definition.Name)
				if request.Context.dynamicMu != nil && implementation == nil {
					return nil, ErrToolDenied
				}
				if request.ResolvedContext != nil {
					for _, resource := range request.ResolvedContext.Resources {
						if resource.ID != definition.ResourceID {
							continue
						}
						if IsDatabaseKind(resource.Kind) {
							args = DatabaseToolArguments(resource.Kind, resource.Binding, definition.InputSchema, args)
						} else if len(resource.Binding) > 0 {
							args = ApplyLocatorHints(args, resource.Binding)
						}
					}
				}
				if request.LocatorHints != nil {
					args = ApplyLocatorHints(args, request.LocatorHints[definition.ResourceID])
				}
				if strings.HasPrefix(strings.ToLower(strings.TrimSpace(definition.Name)), "docker_container_") {
					args = NormalizeDockerLocatorArguments(args)
				}
				count := calls.Add(1)
				if sharedBudget != nil {
					sharedBudget.addToolCall()
				}
				call := ToolCall{ExecutionID: request.ExecutionID, Sequence: int(count), ActorID: request.ActorID, ScopeID: request.ScopeID, ResourceID: definition.ResourceID, Name: definition.Name, ModelToolName: modelToolName, ProviderID: request.ProviderID, ModelName: request.ModelName, Arguments: args, Iteration: int(iteration.Load()), CallID: toolCtx.FunctionCallID(), EventSink: request.EventSink}
				if startedToolCalls != nil && call.CallID != "" {
					startedToolCalls.Store(call.CallID, struct{}{})
				}
				if count > int64(request.Budget.MaxToolCalls) || sharedBudget != nil && sharedBudget.exceededToolCalls() {
					message := "tool call budget exceeded"
					completedAt := time.Now().UTC()
					request.ToolGateway.recordToolCall(ToolCallRecord{
						ExecutionID: call.ExecutionID, Sequence: call.Sequence,
						ProviderID: call.ProviderID, ModelName: call.ModelName,
						ResourceID: call.ResourceID, ToolName: call.Name, Arguments: call.Arguments,
						Status: StatusFailed, ErrorCode: "tool_budget", Error: message,
						StartedAt: completedAt, CompletedAt: completedAt,
					})
					if request.EventSink != nil {
						_ = request.EventSink(Event{ExecutionID: request.ExecutionID, Type: "tool.requested", Status: StatusRunning, Payload: toolEventPayload(call, definition.Name, map[string]any{"arguments": redactValue(args)})})
						_ = request.EventSink(Event{ExecutionID: request.ExecutionID, Type: "tool.failed", Status: StatusFailed, Payload: toolEventPayload(call, definition.Name, map[string]any{
							"arguments":   redactValue(args),
							"error":       message,
							"error_code":  "tool_budget",
							"output":      map[string]any{"error": message},
							"duration_ms": int64(0),
						})})
					}
					if budgetExceeded != nil && budgetExceeded.CompareAndSwap(false, true) {
						if request.EventSink != nil {
							_ = request.EventSink(Event{ExecutionID: request.ExecutionID, Type: "phase.changed", Status: StatusFailed, Payload: map[string]any{"phase": "budget_exceeded", "detail": "工具调用预算已用尽", "reason": "tool_budget", "iteration": iteration.Load(), "tool_call_count": count}})
						}
					}
					if stop != nil {
						stop()
					}
					return nil, ErrToolLimited
				}
				// Preserve ADK's per-call cancellation/deadline and invocation values
				// when entering the gateway. The outer loop context remains the hard
				// execution budget, while toolCtx carries any tool-specific cancellation.
				toolResult, invokeErr := request.ToolGateway.Invoke(toolCtx, implementation, call)
				status, code := StatusSucceeded, ""
				if invokeErr != nil {
					status, code = acquisitionFailure(invokeErr)
					toolResult.Output = map[string]any{"error": publicError(invokeErr), "error_code": code}
				}
				toolResult.Untrusted = true
				toolResult.Output = scrubObservationText(redactValue(toolResult.Output))
				observation := summarizeObservation(toolResult.Output)
				observationID, stored := state.save(toolResult.Output)
				observed := ToolObservation{
					ExecutionID: request.ExecutionID, Type: "tool", ToolName: definition.Name,
					Target: target, ResourceID: definition.ResourceID, Iteration: call.Iteration, CallID: call.CallID,
					CallSequence: call.Sequence, Arguments: call.Arguments, CollectedAt: time.Now().UTC(), Status: status,
					ErrorCode: code, ObservationID: observationID, Result: toolResult,
				}
				evidenceID, evidenceErr := saveToolEvidence(toolCtx, request, observed)
				if evidenceErr != nil && request.RequireEvidenceStorage {
					return nil, evidenceErr
				}
				observed.EvidenceID = evidenceID
				state.observe(definition.Name, observationID, evidenceID, status, toolResult.Output)
				if request.ObservationSink != nil {
					request.ObservationSink(observed)
				}
				recommendations := []SkillRecommendation(nil)
				if request.RecommendSkills != nil && status == StatusSucceeded {
					recommendations = request.RecommendSkills(observed)
				}
				if request.Context.coverage != nil {
					request.Context.coverage.observe(observed)
				}
				output := map[string]any{"evidence_id": evidenceID, "summary": observation}
				if len(recommendations) > 0 {
					output["skill_recommendations"] = recommendations
				}
				if stored {
					output["observation_id"] = observationID
					output["read_tool"] = "read_observation"
				} else {
					output["detail_unavailable"] = true
				}
				response := map[string]any{"output": output, "untrusted": true, "truncated": toolResult.Truncated, "engine_observation": true}
				if invokeErr != nil {
					response["error"] = publicError(invokeErr)
					response["error_code"] = code
				}
				return response, nil
			})
			if err != nil {
				return nil, err
			}
			result = append(result, item)
		}
	}
	return result, nil
}

func (factory *agentToolFactory) internalTools() ([]tool.Tool, error) {
	request, ctx := factory.request, factory.ctx
	calls, iteration := factory.calls, factory.iteration
	stop, budgetExceeded := factory.stop, factory.budgetExceeded
	startedToolCalls, state := factory.startedToolCalls, factory.state
	sharedBudget := factory.sharedBudget
	result := make([]tool.Tool, 0)
	// Loading, listing and finishing targets are bounded independently of reads.
	var managementCalls atomic.Int64
	for _, internal := range request.InternalTools {
		definition := internal.Definition()
		if definition.Name == "" || !definition.ReadOnly || !allowedInternalToolSource(definition.Source) {
			continue
		}
		inputSchema, err := parseAgentToolSchema(definition, "internal tool")
		if err != nil {
			return nil, err
		}
		def, toolImpl := definition, internal
		item, err := functiontool.New(functiontool.Config{Name: def.Name, Description: def.Description, InputSchema: inputSchema}, func(toolCtx agent.Context, args map[string]any) (map[string]any, error) {
			callID := toolCtx.FunctionCallID()
			management := def.Source == "engine-context"
			var count int64
			if management {
				count = managementCalls.Add(1)
			} else {
				count = calls.Add(1)
				if sharedBudget != nil {
					sharedBudget.addToolCall()
				}
			}
			call := ToolCall{ExecutionID: request.ExecutionID, Sequence: int(count), ActorID: request.ActorID, ScopeID: request.ScopeID, Name: def.Name, ModelToolName: def.Name, ProviderID: request.ProviderID, ModelName: request.ModelName, Arguments: args, Iteration: int(iteration.Load()), CallID: callID}
			if startedToolCalls != nil && callID != "" {
				startedToolCalls.Store(callID, struct{}{})
			}
			exceeded := count > int64(request.Budget.MaxToolCalls) || sharedBudget != nil && sharedBudget.exceededToolCalls()
			if management {
				exceeded = count > int64(3*request.Budget.MaxToolCalls+8)
			}
			if exceeded {
				if budgetExceeded != nil {
					budgetExceeded.Store(true)
				}
				if request.EventSink != nil {
					_ = request.EventSink(Event{ExecutionID: request.ExecutionID, Type: activityEventType(def.Source, "tool.requested"), Status: StatusRunning, Payload: toolEventPayload(call, def.Name, map[string]any{"arguments": redactValue(args), "activity": def.Source})})
					_ = request.EventSink(Event{ExecutionID: request.ExecutionID, Type: activityEventType(def.Source, "tool.failed"), Status: StatusFailed, Payload: toolEventPayload(call, def.Name, map[string]any{"error": "tool call budget exceeded", "error_code": "tool_budget", "duration_ms": int64(0), "activity": def.Source})})
				}
				if stop != nil {
					stop()
				}
				return map[string]any{"error": "tool call budget exceeded", "error_code": "tool_budget"}, nil
			}
			if request.EventSink != nil {
				for _, phase := range []string{"tool.requested", "tool.started"} {
					payload := toolEventPayload(call, def.Name, map[string]any{"activity": def.Source, "purpose": toolPurpose(def, args)})
					if def.Source == "engine-context" && def.Name == "load_resource_context" {
						request.Context.Targets.describeLoad(args, payload)
					}
					if phase == "tool.requested" {
						payload["arguments"] = redactValue(args)
					}
					if err := request.EventSink(Event{ExecutionID: request.ExecutionID, Type: activityEventType(def.Source, phase), Status: StatusRunning, Payload: payload}); err != nil {
						return nil, err
					}
				}
			}
			started := time.Now()
			invokeCtx := InheritExecutionBudget(toolCtx, ctx)
			if def.Source == "expert-knowledge" {
				invokeCtx = context.WithValue(invokeCtx, knowledgeCallContextKey{}, call)
			}
			toolResult, invokeErr := toolImpl.Invoke(invokeCtx, args)
			if invokeErr != nil {
				message := publicError(invokeErr)
				var evidenceID string
				status, code := acquisitionFailure(invokeErr)
				if def.Source == "expert-knowledge" || def.Source == "diagnosis-scope" {
					evidenceType := "tool"
					if def.Source == "expert-knowledge" {
						evidenceType = "knowledge"
					}
					evidenceID, _ = saveToolEvidence(toolCtx, request, ToolObservation{
						ExecutionID: request.ExecutionID, Type: evidenceType, ToolName: def.Name,
						CallID: callID, CallSequence: call.Sequence, CollectedAt: time.Now().UTC(), Status: status, ErrorCode: code,
						Result: ToolResult{Output: map[string]any{"error": message}, Untrusted: true},
					})
				}
				if request.EventSink != nil {
					if err := request.EventSink(Event{ExecutionID: request.ExecutionID, Type: activityEventType(def.Source, "tool.failed"), Status: status, Payload: toolEventPayload(call, def.Name, map[string]any{"error": message, "error_code": code, "evidence_id": evidenceID, "duration_ms": time.Since(started).Milliseconds(), "activity": def.Source})}); err != nil {
						return nil, err
					}
				}
				return map[string]any{"error": message, "error_code": code, "evidence_id": evidenceID, "untrusted": true}, nil
			}
			output := summarizeObservation(toolResult.Output)
			recommendations := []SkillRecommendation(nil)
			if request.RecommendSkills != nil && invokeErr == nil && def.Source != "diagnosis-scope" && def.Source != builtinSkillSource {
				recommendations = request.RecommendSkills(ToolObservation{ExecutionID: request.ExecutionID, Type: "tool", ToolName: def.Name, ResourceID: call.ResourceID, Status: StatusSucceeded, Result: toolResult})
			}
			if retrieval, ok := toolResult.Output.(RetrievalResult); def.Source == "expert-knowledge" && ok {
				value := scrubObservationText(redactValue(toolResult.Output))
				id, stored := state.save(value)
				if len(retrieval.Chunks) == 0 {
					code, message := "no_matches", "未找到匹配片段"
					if len(retrieval.Issues) > 0 {
						code, message = "knowledge_incomplete", "知识检索未完成，请检查各库状态"
					}
					evidenceID, saveErr := saveToolEvidence(toolCtx, request, ToolObservation{
						ExecutionID: request.ExecutionID, Type: "knowledge", ToolName: def.Name, ObservationID: id,
						CallID: callID, CallSequence: call.Sequence, CollectedAt: retrieval.RetrievedAt,
						Status: StatusFailed, ErrorCode: code, Result: ToolResult{Output: value, Untrusted: true},
					})
					if saveErr != nil {
						return nil, saveErr
					}
					state.observe(def.Name, id, evidenceID, StatusFailed, value)
					if request.EventSink != nil {
						if err := request.EventSink(Event{ExecutionID: request.ExecutionID, Type: activityEventType(def.Source, "tool.failed"), Status: StatusFailed, Payload: toolEventPayload(call, def.Name, map[string]any{"error_code": code, "issues": retrieval.Issues, "evidence_id": evidenceID, "duration_ms": time.Since(started).Milliseconds(), "activity": def.Source})}); err != nil {
							return nil, err
						}
					}
					return map[string]any{"output": message, "evidence_id": evidenceID, "error_code": code, "issues": retrieval.Issues, "untrusted": true, "engine_observation": true}, nil
				}
				state.observe(def.Name, id, "", StatusSucceeded, value)
				summaries := make([]map[string]any, 0, len(retrieval.Chunks))
				for _, chunk := range retrieval.Chunks {
					summaries = append(summaries, map[string]any{
						"evidence_id": chunk.EvidenceID, "document_id": chunk.DocumentID, "chunk_id": chunk.ID,
						"title": safeProgressText(chunk.Title, 160), "source_uri": scrubVisibleText(chunk.SourceURI),
						"excerpt": safeProgressText(chunk.Content, 1000),
					})
				}
				response := map[string]any{"observation_id": id, "results": summaries, "readback_available": stored}
				if len(recommendations) > 0 {
					response["skill_recommendations"] = recommendations
				}
				if stored {
					response["read_tool"] = "read_observation"
				}
				if len(retrieval.Issues) > 0 {
					response["issues"] = retrieval.Issues
					response["partial"] = true
				}
				output = response
			}
			if def.Source == "diagnosis-scope" {
				response := map[string]any{"summary": output}
				value := scrubObservationText(redactValue(toolResult.Output))
				if request.Context.registerResources != nil && len(toolResult.DiscoveredResources) > 0 {
					full := request.Context.registerResources(toolResult.DiscoveredResources)
					for k, v := range full {
						response[k] = v
					}
					full["summary"] = value
					value = full
				}
				id, stored := state.save(value)
				evidenceID, saveErr := saveToolEvidence(toolCtx, request, ToolObservation{
					ExecutionID: request.ExecutionID, Type: "tool", ToolName: def.Name, ObservationID: id,
					CallID: callID, CallSequence: call.Sequence, CollectedAt: time.Now().UTC(), Status: StatusSucceeded,
					Result: ToolResult{Output: value, Truncated: toolResult.Truncated, Untrusted: true},
				})
				if saveErr != nil {
					return nil, saveErr
				}
				state.observe(def.Name, id, evidenceID, StatusSucceeded, value)
				response["evidence_id"], response["observation_id"], response["readback_available"] = evidenceID, id, stored
				output = response
				if request.RecommendSkills != nil {
					recommendations = request.RecommendSkills(ToolObservation{ExecutionID: request.ExecutionID, Type: "tool", ToolName: def.Name, ResourceID: call.ResourceID, Status: StatusSucceeded, Result: toolResult})
				}
				if len(recommendations) > 0 {
					response["skill_recommendations"] = recommendations
				}
			}
			if def.Source == builtinSkillSource {
				output = toolResult.Output
			}
			if def.Source == "engine-investigation" {
				id, stored := state.save(scrubObservationText(redactValue(toolResult.Output)))
				if stored {
					state.observe(def.Name, id, "", StatusSucceeded, toolResult.Output)
					output = map[string]any{"observation_id": id, "results": toolResult.Output, "read_tool": "read_observation"}
				} else {
					output = map[string]any{"summary": output, "truncated": true, "unchecked": "shared observation budget exhausted"}
				}
			}
			if def.Source != builtinSkillSource {
				output = boundedToolOutput(state, output)
			}
			if len(recommendations) > 0 {
				if value, ok := output.(map[string]any); ok {
					value["skill_recommendations"] = recommendations
				} else {
					output = map[string]any{"summary": output, "skill_recommendations": recommendations}
				}
			}
			if request.EventSink != nil {
				if err := request.EventSink(Event{ExecutionID: request.ExecutionID, Type: activityEventType(def.Source, "tool.completed"), Status: StatusSucceeded, Payload: toolEventPayload(call, def.Name, map[string]any{"output": output, "duration_ms": time.Since(started).Milliseconds(), "activity": def.Source})}); err != nil {
					return nil, err
				}
			}
			return map[string]any{"output": output, "untrusted": def.Source != builtinSkillSource, "engine_observation": true}, nil
		})
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, nil
}

const modelToolBytes = 12000

func boundedToolOutput(state *executionState, output any) any {
	encoded, err := json.Marshal(output)
	if err != nil || len(encoded) <= modelToolBytes {
		return output
	}
	object, _ := output.(map[string]any)
	id := observationReference(output)
	if _, hasTargets := object["targets"]; hasTargets && id == "" {
		id, _ = state.save(output)
	}
	result := map[string]any{"truncated": true, "readback_available": id != ""}
	if id != "" {
		result["observation_id"] = id
		result["read_tool"] = "read_observation"
	}
	for _, key := range []string{"targets", "total", "next_offset", "more_targets", "evidence_id", "issues", "partial"} {
		if v, ok := object[key]; ok {
			result[key] = v
		}
	}
	if _, hasTargets := object["targets"]; hasTargets {
		result["details"] = object["details"]
		if raw, _ := json.Marshal(result); len(raw) > modelToolBytes {
			delete(result, "details")
		}
	} else {
		result["summary"] = truncateBytesUTF8(string(encoded), 5000)
	}
	return result
}

func parseAgentToolSchema(definition ToolDefinition, kind string) (*adkjsonschema.Schema, error) {
	if len(definition.InputSchema) == 0 {
		return nil, nil
	}
	var schema adkjsonschema.Schema
	if err := json.Unmarshal(definition.InputSchema, &schema); err != nil {
		return nil, fmt.Errorf("%s %s has invalid input schema: %w", kind, definition.Name, err)
	}
	return &schema, nil
}
