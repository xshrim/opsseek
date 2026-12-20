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
	"opsseek/backend/pagination"
)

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

func registerEngineEvidenceRoutes(router chi.Router, store engine.EvidenceStore, requirePermission func(authorization.Permission) func(http.Handler) http.Handler) {
	if store == nil || requirePermission == nil {
		return
	}
	router.With(requirePermission(authorization.InspectionManage)).Get("/ai-executions/{executionID}/evidence", engineEvidenceHandler{store: store}.list)
}

type engineToolHandler struct {
	store  engine.ToolCallStore
	access engine.ExecutionAccessStore
}

type engineEvidenceHandler struct {
	store engine.EvidenceStore
}

func (h engineEvidenceHandler) list(w http.ResponseWriter, r *http.Request) {
	executionID := strings.TrimSpace(chi.URLParam(r, "executionID"))
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "executionID is required")
		return
	}
	filter, ok := authorization.ResourceFilterFromContext(r.Context())
	if !ok || filter.Permission != authorization.InspectionManage {
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for this execution")
		return
	}
	allowed, err := h.store.CanReadInspectionEvidence(r.Context(), executionID, authorization.ScopeFilter{ScopeIDs: filter.ScopeIDs})
	if err != nil {
		writeInternalError(w, r, "execution evidence access lookup", err)
		return
	}
	if !allowed {
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for this execution")
		return
	}
	query := r.URL.Query()
	id := query.Get("id")
	limit, after, ok := historyRequest(w, r)
	if !ok {
		return
	}
	if id != "" {
		if after != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "id cannot be combined with cursor")
			return
		}
		limit = 1
	}
	items, err := h.store.ListExecutionEvidence(r.Context(), executionID, id, after, limit+1)
	if errors.Is(err, authorization.ErrForbidden) {
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission to read this evidence")
		return
	}
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	writeHistory(w, r, items, limit, func(item engine.StoredEvidence) pagination.Position {
		return pagination.Position{CreatedAt: item.CreatedAt, ID: item.ID}
	})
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
	req, ok := parseCursorRequest(w, r)
	if !ok {
		return
	}
	after := 0
	if req.Cursor != "" {
		seq, err := pagination.DecodeCursor[int](req.Cursor)
		if err != nil || seq < 1 {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "cursor is invalid")
			return
		}
		after = seq
	}
	items, err := h.store.ListToolCalls(r.Context(), executionID, after, req.Limit+1)
	if err != nil {
		writeEngineError(w, r, err)
		return
	}
	writeHistory(w, r, items, req.Limit, func(item engine.ToolCallRecord) int { return item.Sequence })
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
	if errors.Is(err, engine.ErrAlreadyRunning) {
		writeError(w, r, http.StatusConflict, "conflict", message)
		return
	}
	if errors.Is(err, engine.ErrExecutionQueueFull) {
		writeError(w, r, http.StatusServiceUnavailable, "execution_queue_full", message)
		return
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
