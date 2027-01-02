package engine

import (
	"context"
	"errors"
	"strings"
	"time"

	"opsseek/backend/authorization"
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
		result.TargetStates = request.Context.coverage.snapshot(ctx.Err() != nil || result.Status == StatusCancelled)
	}
	result.Coverage = assessCoverage(request, result)
	if request.CoveragePolicy != nil {
		if err := sink(Event{Type: "execution.coverage.checked", Status: StatusRunning, Payload: map[string]any{
			"complete": result.Coverage.Complete, "target_count": result.Coverage.TargetCount,
			"observed_targets": result.Coverage.ObservedTargets, "evidence_count": result.Coverage.EvidenceCount,
			"missing_targets": result.Coverage.MissingTargets,
		}}); err != nil {
			return result.fail(sink, "event_sink", err)
		}
	}
	result.ExecutionID = request.ExecutionID
	eventErr := lifecycle.firstSinkError()
	switch {
	case persistErr != nil:
		result.ErrorCode, result.ErrorMessage, runErr = "evidence_storage", "evidence could not be persisted", persistErr
	case eventErr != nil:
		runErr = eventErr
		result.ErrorCode, result.ErrorMessage = "event_sink", publicError(runErr)
	case runErr == nil && ctx.Err() != nil:
		runErr = ctx.Err()
	}
	interrupted := runErr != nil || result.Status == StatusCancelled || result.Status == StatusFailed
	if interrupted {
		stop := result.Interruption(ctx, runErr)
		result.Status, result.ErrorCode = StatusFailed, stop.Code
		if stop.Cancelled {
			result.Status = StatusCancelled
		}
		if stop.AccessDenied {
			result.ErrorMessage = "当前已无权读取采集结果"
		} else if strings.TrimSpace(result.ErrorMessage) != "" {
			result.ErrorMessage = publicError(errors.New(result.ErrorMessage))
		} else if runErr != nil {
			result.ErrorMessage = publicError(runErr)
		}
		// A cancelled provider context must not bypass the final access check.
		diagnosis := request.Purpose == PurposeDiagnosis && request.Stream
		draft := request.Purpose == PurposeInspection && result.Output != "" && len(result.Evidence) > 0 && request.EvidenceAccess != nil
		if !stop.AllowPartial || request.RequireEvidenceStorage && !draft {
			result.Output = ""
		} else if diagnosis || draft {
			check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			if _, err := validateEvidenceOutput(check, request, &result); err != nil {
				return result.fail(sink, "evidence_access", err)
			}
		}
		if err := sink(result.terminalEvent()); err != nil && stop.AllowPartial {
			result.Output, result.Status, result.ErrorCode, result.ErrorMessage = "", StatusFailed, "event_sink", publicError(err)
			return result, err
		}
		return result, runErr
	}
	if result.Status == "" || result.Status == StatusSucceeded {
		ids, err := validateEvidenceOutput(ctx, request, &result)
		if err != nil {
			return result.fail(sink, "evidence_access", err)
		}
		result.CitedEvidenceIDs = ids
		result.Status = StatusSucceeded
	}
	if request.deferCompletion && request.Stream {
		payload := map[string]any{"text": result.Output, "evidence_validated": len(result.CitedEvidenceIDs) > 0 && !result.EvidenceIncomplete, "evidence_incomplete": result.EvidenceIncomplete}
		if err := sink(Event{Type: "assistant.completed", Status: StatusRunning, Payload: payload}); err != nil {
			return result.fail(sink, "event_sink", err)
		}
	}
	if err := sink(result.terminalEvent()); err != nil {
		result.Output, result.Status, result.ErrorCode, result.ErrorMessage = "", StatusFailed, "event_sink", publicError(err)
		return result, err
	}
	return result, nil
}

func assessCoverage(request Request, result Result) CoverageReport {
	policy := request.CoveragePolicy
	report := CoverageReport{TargetCount: len(request.Context.ResourceIDs), EvidenceCount: len(result.Evidence)}
	if len(result.TargetStates) > report.TargetCount {
		report.TargetCount = len(result.TargetStates)
	}
	for _, state := range result.TargetStates {
		if state.Status == "observed" || state.Status == "succeeded" {
			report.ObservedTargets++
			continue
		}
		if state.ResourceID != "" {
			report.MissingTargets = append(report.MissingTargets, state.ResourceID)
		}
	}
	if policy != nil && policy.RequireAllTargets && report.TargetCount > 0 && len(result.TargetStates) == 0 {
		report.MissingTargets = append(report.MissingTargets, request.Context.ResourceIDs...)
	}
	report.Complete = len(report.MissingTargets) == 0
	if policy != nil && policy.RequireEvidence && report.EvidenceCount == 0 {
		report.Complete = false
	}
	if policy == nil || !policy.RequireAllTargets {
		if report.EvidenceCount > 0 || report.TargetCount == 0 {
			report.Complete = true
		}
	}
	return report
}

func (r Result) fail(sink EventSink, code string, err error) (Result, error) {
	r.Output, r.Status, r.ErrorCode, r.ErrorMessage = "", StatusFailed, code, publicError(err)
	if code == "evidence_access" {
		r.ErrorMessage = "当前已无权读取采集结果"
	}
	_ = sink(r.terminalEvent())
	return r, err
}

func (r Result) terminalEvent() Event {
	payload := map[string]any{"tool_call_count": r.ToolCallCount, "prompt_tokens": r.PromptTokens, "completion_tokens": r.CompletionTokens, "total_tokens": r.TotalTokens, "estimated": r.Estimated}
	kind := "execution.completed"
	if r.Status == StatusFailed || r.Status == StatusCancelled {
		payload["error_code"], payload["error"] = r.ErrorCode, r.ErrorMessage
		kind = "execution.failed"
		if r.Status == StatusCancelled {
			kind = "execution.cancelled"
		}
	}
	return Event{Type: kind, Status: r.Status, Payload: payload}
}

type Interruption struct {
	Code                                                            string
	Cancelled, Timeout, AccessDenied, BudgetExhausted, AllowPartial bool
}

// Interruption classifies a failed execution or report decode. Persistence
// and permission failures take precedence over a concurrent cancellation.
func (r Result) Interruption(ctx context.Context, err error) Interruption {
	code := strings.TrimSpace(r.ErrorCode)
	switch {
	case code == "forbidden" || code == "evidence_access" || errors.Is(err, authorization.ErrForbidden):
		return Interruption{Code: "evidence_access", AccessDenied: true}
	case code == "event_sink" || code == "evidence_storage":
		return Interruption{Code: code}
	case code == "execution_queue_timeout":
		return Interruption{Code: code, Timeout: true}
	case code == "timeout" || errors.Is(ctx.Err(), context.DeadlineExceeded) || code == "" && errors.Is(err, context.DeadlineExceeded):
		return Interruption{Code: "timeout", Timeout: true, AllowPartial: true}
	case code == "cancelled" || r.Status == StatusCancelled || errors.Is(ctx.Err(), context.Canceled) || code == "" && errors.Is(err, context.Canceled):
		return Interruption{Code: "cancelled", Cancelled: true, AllowPartial: true}
	case code == "":
		code = "engine"
	}
	stop := Interruption{Code: code, AllowPartial: true}
	switch code {
	case "token_budget", "tool_budget", "iteration_budget", "output_budget":
		stop.BudgetExhausted = true
	}
	return stop
}
