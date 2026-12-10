package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
)

type engineHandler struct {
	engine engine.Engine
	access engine.ExecutionAccessStore
}

type executeEngineRequest struct {
	ExecutionID     string                `json:"execution_id,omitempty"`
	ScopeID         string                `json:"scope_id"`
	Purpose         engine.Purpose        `json:"purpose,omitempty"`
	ProviderID      string                `json:"provider_id,omitempty"`
	ModelName       string                `json:"model_name,omitempty"`
	Profile         engine.Profile        `json:"profile,omitempty"`
	Task            string                `json:"task,omitempty"`
	Messages        []engine.Message      `json:"messages,omitempty"`
	Input           map[string]any        `json:"input,omitempty"`
	Context         engine.ContextRequest `json:"context,omitempty"`
	SkillID         string                `json:"skill_id,omitempty"`
	SkillVersionID  string                `json:"skill_version_id,omitempty"`
	ExpertID        string                `json:"expert_id,omitempty"`
	WorkflowID      string                `json:"workflow_id,omitempty"`
	Requirements    engine.Requirements   `json:"requirements,omitempty"`
	MaxIterations   int                   `json:"max_iterations,omitempty"`
	MaxToolCalls    int                   `json:"max_tool_calls,omitempty"`
	MaxTokens       int64                 `json:"max_tokens,omitempty"`
	MaxOutputTokens int                   `json:"max_output_tokens,omitempty"`
	MaxOutputBytes  int                   `json:"max_output_bytes,omitempty"`
	TimeoutSeconds  int                   `json:"timeout_seconds,omitempty"`
	Stream          bool                  `json:"stream,omitempty"`
}

func registerEngineRoutes(router chi.Router, engine engine.Engine, access engine.ExecutionAccessStore, requirePermission func(authorization.Permission) func(http.Handler) http.Handler) {
	if engine == nil {
		return
	}
	guard := func(permission authorization.Permission) func(http.Handler) http.Handler {
		if requirePermission == nil {
			return func(next http.Handler) http.Handler { return next }
		}
		return requirePermission(permission)
	}
	h := engineHandler{engine: engine, access: access}
	router.With(guard(authorization.DiagnosisStart)).Post("/ai-executions", h.execute)
	router.With(guard(authorization.DiagnosisStart)).Post("/ai-executions/{executionID}/cancel", h.cancel)
}

func registerEngineEventRoutes(router chi.Router, store engine.EventStore, access engine.ExecutionAccessStore, requirePermission func(authorization.Permission) func(http.Handler) http.Handler) {
	if store == nil {
		return
	}
	guard := func(next http.Handler) http.Handler { return next }
	if requirePermission != nil {
		guard = requirePermission(authorization.DiagnosisRead)
	}
	h := engineEventHandler{store: store, access: access}
	router.With(guard).Get("/ai-executions/{executionID}/events", h.events)
}

func registerEngineToolRoutes(router chi.Router, store engine.ToolCallStore, access engine.ExecutionAccessStore, requirePermission func(authorization.Permission) func(http.Handler) http.Handler) {
	if store == nil {
		return
	}
	guard := func(next http.Handler) http.Handler { return next }
	if requirePermission != nil {
		guard = requirePermission(authorization.DiagnosisRead)
	}
	h := engineToolHandler{store: store, access: access}
	router.With(guard).Get("/ai-executions/{executionID}/tool-calls", h.list)
}

type engineToolHandler struct {
	store  engine.ToolCallStore
	access engine.ExecutionAccessStore
}

func (h engineToolHandler) list(w http.ResponseWriter, r *http.Request) {
	executionID := strings.TrimSpace(chi.URLParam(r, "executionID"))
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "executionID is required")
		return
	}
	if !allowExecutionAccess(w, r, h.access, executionID) {
		return
	}
	items, err := h.store.ListToolCalls(r.Context(), executionID, 200)
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

type engineEventHandler struct {
	store  engine.EventStore
	access engine.ExecutionAccessStore
}

func (h engineEventHandler) events(w http.ResponseWriter, r *http.Request) {
	after, err := eventCursor(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	executionID := strings.TrimSpace(chi.URLParam(r, "executionID"))
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "executionID is required")
		return
	}
	if !allowExecutionAccess(w, r, h.access, executionID) {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// ResponseWriter is wrapped by the HTTP observability middleware. Use the
	// response controller so Flush can unwrap middleware writers that expose
	// flushing through FlushError rather than implementing http.Flusher directly.
	controller := http.NewResponseController(w)
	for {
		events, listErr := h.store.ListEvents(r.Context(), executionID, after, 200)
		if listErr != nil {
			return
		}
		for _, event := range events {
			payload, marshalErr := json.Marshal(event.Payload)
			if marshalErr != nil {
				return
			}
			if _, writeErr := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", event.Sequence, event.Type, payload); writeErr != nil {
				return
			}
			after = event.Sequence
			if terminalAIEvent(event) {
				_ = controller.Flush()
				return
			}
		}
		if err := controller.Flush(); err != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func terminalAIEvent(event engine.Event) bool {
	switch event.Type {
	case "execution.completed", "execution.failed", "execution.cancelled":
		return true
	default:
		return false
	}
}

func (h engineHandler) execute(w http.ResponseWriter, r *http.Request) {
	var body executeEngineRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.ScopeID) == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "scope_id is required")
		return
	}
	user := currentUser(r)
	request := engine.Request{
		ExecutionID: body.ExecutionID, ActorID: user.ID, ScopeID: body.ScopeID,
		Purpose: body.Purpose, ProviderID: body.ProviderID, ModelName: body.ModelName, Profile: body.Profile, Task: body.Task,
		Messages: body.Messages, Input: body.Input, Context: body.Context,
		SkillID: body.SkillID, SkillVersionID: body.SkillVersionID,
		ExpertID: body.ExpertID, WorkflowID: body.WorkflowID,
		Requirements: body.Requirements, Stream: body.Stream,
		Budget: engine.Budget{MaxIterations: body.MaxIterations, MaxToolCalls: body.MaxToolCalls, MaxTokens: body.MaxTokens, MaxOutputTokens: body.MaxOutputTokens, MaxOutputBytes: body.MaxOutputBytes, Timeout: time.Duration(body.TimeoutSeconds) * time.Second},
	}
	result, err := h.engine.Execute(r.Context(), request)
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (h engineHandler) cancel(w http.ResponseWriter, r *http.Request) {
	executionID := strings.TrimSpace(chi.URLParam(r, "executionID"))
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "executionID is required")
		return
	}
	if !allowExecutionAccess(w, r, h.access, executionID) {
		return
	}
	if err := h.engine.Cancel(r.Context(), executionID); err != nil {
		if strings.Contains(err.Error(), "not running") {
			writeError(w, r, http.StatusNotFound, "not_found", "AI execution is not running")
			return
		}
		writeEngineError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func allowExecutionAccess(w http.ResponseWriter, r *http.Request, access engine.ExecutionAccessStore, executionID string) bool {
	if access == nil {
		return true
	}
	filter, ok := authorization.ScopeFilterFromContext(r.Context())
	if !ok {
		writeError(w, r, http.StatusForbidden, "forbidden", "Execution access is unavailable")
		return false
	}
	allowed, err := access.CanAccessExecution(r.Context(), executionID, filter)
	if err != nil {
		writeInternalError(w, r, "execution access lookup", err)
		return false
	}
	if !allowed {
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for this execution")
		return false
	}
	return true
}

func writeEngineError(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	message := engine.SafeErrorMessage(err)
	if message == "" {
		message = "AI execution failed"
	}
	if errorsIsContext(err) {
		code := "cancelled"
		status := http.StatusRequestTimeout
		message = "AI execution was cancelled"
		if errors.Is(err, context.DeadlineExceeded) {
			code = "timeout"
			status = http.StatusGatewayTimeout
			message = "AI execution timed out"
		}
		writeError(w, r, status, code, message)
		return
	}
	if strings.Contains(strings.ToLower(err.Error()), "request is invalid") || strings.Contains(strings.ToLower(err.Error()), "required") {
		writeError(w, r, http.StatusBadRequest, "invalid_request", message)
		return
	}
	writeError(w, r, http.StatusBadGateway, "ai_runtime_error", message)
}

func errorsIsContext(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}
