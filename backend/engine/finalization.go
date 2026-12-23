package engine

import (
	"context"
	"errors"
	"strings"
	"time"
)

func (r *Runtime) executeAgentAndFinalize(ctx context.Context, request Request, lifecycle *executionLifecycle, sink EventSink) (Result, error) {
	var result Result
	var runErr error
	if streaming, ok := r.runner.(StreamingRunner); ok && request.Stream {
		result, runErr = streaming.RunStream(ctx, request, sink)
	} else {
		result, runErr = r.runner.Run(ctx, request)
	}
	lifecycle.flushDelta()
	var persistErr error
	result.Evidence, persistErr = lifecycle.evidenceSnapshot()
	if request.Context.coverage != nil {
		result.TargetStates = request.Context.coverage.snapshot(ctx.Err() != nil || result.Status == StatusCancelled, request.Context.RequireCoverage)
	}
	if (runErr != nil || result.Status == StatusCancelled || result.Status == StatusFailed || ctx.Err() != nil) && request.Purpose == PurposeDiagnosis && request.Stream {
		// The provider may have timed out. Recheck authorization before publishing partial text.
		accessCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if _, accessErr := validateEvidenceOutput(accessCtx, request, &result); accessErr != nil {
			result.Output, result.ErrorCode, result.ErrorMessage = "", "evidence_access", "当前已无权读取采集结果"
			result.Status = StatusFailed
			_ = sink(Event{Type: "execution.failed", Status: StatusFailed, Payload: map[string]any{"error_code": result.ErrorCode, "error": result.ErrorMessage}})
			return result, accessErr
		}
	}
	if runErr != nil {
		return finishAgentFailure(ctx, request, lifecycle, sink, result, runErr)
	}
	return finishAgentResult(ctx, request, lifecycle, sink, result, persistErr)
}

func finishAgentFailure(ctx context.Context, request Request, lifecycle *executionLifecycle, sink EventSink, result Result, runErr error) (Result, error) {
	if request.RequireEvidenceStorage {
		result.Output = ""
	}
	if eventErr := lifecycle.firstSinkError(); eventErr != nil {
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
		status, code = StatusFailed, "timeout"
	} else if errors.Is(ctx.Err(), context.Canceled) {
		status, code = StatusCancelled, "cancelled"
	}
	result.ExecutionID, result.Status, result.ErrorCode = request.ExecutionID, status, code
	if strings.TrimSpace(result.ErrorMessage) == "" {
		result.ErrorMessage = publicError(runErr)
	} else {
		result.ErrorMessage = publicError(errors.New(result.ErrorMessage))
	}
	eventType := "execution.failed"
	if status == StatusCancelled {
		eventType = "execution.cancelled"
	}
	_ = sink(Event{Type: eventType, Status: status, Payload: map[string]any{"error_code": code, "error": result.ErrorMessage}})
	return result, runErr
}

func finishAgentResult(ctx context.Context, request Request, lifecycle *executionLifecycle, sink EventSink, result Result, persistErr error) (Result, error) {
	if request.RequireEvidenceStorage && (result.Status == StatusFailed || result.Status == StatusCancelled) {
		result.Output = ""
	}
	if persistErr != nil {
		result.ExecutionID, result.Status, result.ErrorCode = request.ExecutionID, StatusFailed, "evidence_storage"
		result.Output, result.ErrorMessage = "", "evidence could not be persisted"
		_ = sink(Event{Type: "execution.failed", Status: result.Status, Payload: map[string]any{"error_code": result.ErrorCode, "error": result.ErrorMessage}})
		return result, persistErr
	}
	eventErr := lifecycle.firstSinkError()
	if eventErr != nil {
		result.ExecutionID, result.Status, result.ErrorCode = request.ExecutionID, StatusFailed, "event_sink"
		result.ErrorMessage = publicError(eventErr)
		_ = sink(Event{Type: "execution.failed", Status: StatusFailed, Payload: map[string]any{"error_code": result.ErrorCode, "error": result.ErrorMessage}})
		return result, eventErr
	}
	if err := ctx.Err(); err != nil {
		return finishAgentFailure(ctx, request, lifecycle, sink, result, err)
	}
	result.ExecutionID = request.ExecutionID
	if result.Status == "" || result.Status == StatusSucceeded {
		ids, evidenceErr := validateEvidenceOutput(ctx, request, &result)
		if evidenceErr != nil {
			result.Output = ""
			result.Status, result.ErrorCode, result.ErrorMessage = StatusFailed, "evidence_access", "当前已无权读取采集结果"
			_ = sink(Event{Type: "execution.failed", Status: StatusFailed, Payload: map[string]any{"error_code": result.ErrorCode, "error": result.ErrorMessage}})
			return result, evidenceErr
		}
		result.CitedEvidenceIDs = ids
	}
	if result.Status == "" {
		result.Status = StatusSucceeded
	}
	if result.Status == StatusSucceeded && request.Context.RequireCoverage {
		if len(result.TargetStates) == 0 {
			result.Status, result.ErrorCode, result.ErrorMessage = StatusFailed, "target_coverage_incomplete", "no authorized targets were checked"
		}
		for _, target := range result.TargetStates {
			if target.Status != "succeeded" {
				result.Status = StatusFailed
				result.ErrorCode = "target_coverage_incomplete"
				result.ErrorMessage = "one or more targets were not fully checked"
				break
			}
		}
	}
	if request.Context.RequireCoverage && len(result.TargetStates) > 0 {
		completed := 0
		for _, target := range result.TargetStates {
			if target.Status == "succeeded" {
				completed++
			}
		}
		_ = sink(Event{Type: "coverage.completed", Status: StatusRunning, Payload: map[string]any{
			"checked": completed, "total": len(result.TargetStates), "states": result.TargetStates,
		}})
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
		if request.deferCompletion && request.Stream {
			payload := map[string]any{"text": result.Output, "evidence_validated": len(result.CitedEvidenceIDs) > 0 && !result.EvidenceIncomplete, "evidence_incomplete": result.EvidenceIncomplete}
			if err := sink(Event{Type: "assistant.completed", Status: StatusRunning, Payload: payload}); err != nil {
				result.Status, result.ErrorCode, result.ErrorMessage = StatusFailed, "event_sink", publicError(err)
				_ = sink(Event{Type: "execution.failed", Status: StatusFailed, Payload: map[string]any{"error_code": result.ErrorCode, "error": result.ErrorMessage}})
				return result, err
			}
		}
		if err := sink(Event{Type: "execution.completed", Status: result.Status, Payload: map[string]any{"tool_call_count": result.ToolCallCount, "prompt_tokens": result.PromptTokens, "completion_tokens": result.CompletionTokens, "total_tokens": result.TotalTokens}}); err != nil {
			result.Status, result.ErrorCode, result.ErrorMessage = StatusFailed, "event_sink", publicError(err)
			return result, err
		}
	}
	return result, nil
}
