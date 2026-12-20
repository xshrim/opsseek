package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/observability"
)

func registerObservabilityRoutes(router chi.Router, query *observability.Query, requirePermission func(authorization.Permission) func(http.Handler) http.Handler) {
	if query == nil {
		return
	}
	guard := func(next http.Handler) http.Handler { return next }
	if requirePermission != nil {
		guard = requirePermission(authorization.DiagnosisRead)
	}
	h := observabilityHandler{query: query}
	router.With(guard).Get("/observability/executions", h.list)
	router.With(guard).Get("/observability/executions/stream", h.streamList)
	router.With(guard).Get("/observability/executions/{kind}/{id}", h.get)
	router.With(guard).Get("/observability/executions/{kind}/{id}/stream", h.streamDetail)
}

type observabilityHandler struct{ query *observability.Query }

func (h observabilityHandler) list(w http.ResponseWriter, r *http.Request) {
	filter, ok := authorization.ScopeFilterFromContext(r.Context())
	if !ok {
		writeError(w, r, http.StatusForbidden, "forbidden", "Execution visibility is unavailable")
		return
	}
	page, size := 1, 30
	if value := r.URL.Query().Get("page"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "page is invalid")
			return
		}
		page = parsed
	}
	if value := r.URL.Query().Get("page_size"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 100 {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "page_size is invalid")
			return
		}
		size = parsed
	}
	result, err := h.query.List(r.Context(), filter, currentUser(r).ID, r.URL.Query().Get("scope_id"), r.URL.Query().Get("kind"), r.URL.Query().Get("status"), r.URL.Query().Get("q"), page, size)
	if errors.Is(err, authorization.ErrForbidden) {
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for these executions")
		return
	}
	if err != nil {
		writeInternalError(w, r, "observability execution lookup", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h observabilityHandler) streamList(w http.ResponseWriter, r *http.Request) {
	filter, ok := authorization.ScopeFilterFromContext(r.Context())
	if !ok {
		writeError(w, r, http.StatusForbidden, "forbidden", "Execution visibility is unavailable")
		return
	}
	page, size, err := observabilityPage(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	actorID := currentUser(r).ID
	result, err := h.query.List(r.Context(), filter, actorID, r.URL.Query().Get("scope_id"), r.URL.Query().Get("kind"), r.URL.Query().Get("status"), r.URL.Query().Get("q"), page, size)
	if errors.Is(err, authorization.ErrForbidden) {
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for these executions")
		return
	}
	if err != nil {
		writeInternalError(w, r, "observability execution stream lookup", err)
		return
	}
	if !writeObservationStreamHeaders(w) {
		return
	}
	controller := http.NewResponseController(w)
	last := ""
	for {
		if err := writeObservationSnapshot(w, controller, result, &last); err != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(time.Second):
		}
		result, err = h.query.List(r.Context(), filter, actorID, r.URL.Query().Get("scope_id"), r.URL.Query().Get("kind"), r.URL.Query().Get("status"), r.URL.Query().Get("q"), page, size)
		if err != nil {
			return
		}
	}
}

func (h observabilityHandler) get(w http.ResponseWriter, r *http.Request) {
	filter, ok := authorization.ScopeFilterFromContext(r.Context())
	if !ok {
		writeError(w, r, http.StatusForbidden, "forbidden", "Execution visibility is unavailable")
		return
	}
	kind := strings.TrimSpace(chi.URLParam(r, "kind"))
	if kind != "diagnosis" && kind != "inspection" && kind != "workflow" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "kind is invalid")
		return
	}
	record, steps, err := h.query.Get(r.Context(), filter, currentUser(r).ID, kind, kind+":"+strings.TrimSpace(chi.URLParam(r, "id")))
	if errors.Is(err, authorization.ErrForbidden) {
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for this execution")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusNotFound, "not_found", "Execution not found")
		return
	}
	if err != nil {
		writeInternalError(w, r, "observability execution detail lookup", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": record, "steps": steps})
}

func (h observabilityHandler) streamDetail(w http.ResponseWriter, r *http.Request) {
	filter, ok := authorization.ScopeFilterFromContext(r.Context())
	if !ok {
		writeError(w, r, http.StatusForbidden, "forbidden", "Execution visibility is unavailable")
		return
	}
	kind := strings.TrimSpace(chi.URLParam(r, "kind"))
	if kind != "diagnosis" && kind != "inspection" && kind != "workflow" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "kind is invalid")
		return
	}
	id := kind + ":" + strings.TrimSpace(chi.URLParam(r, "id"))
	record, steps, err := h.query.Get(r.Context(), filter, currentUser(r).ID, kind, id)
	if errors.Is(err, authorization.ErrForbidden) {
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for this execution")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusNotFound, "not_found", "Execution not found")
		return
	}
	if err != nil {
		writeInternalError(w, r, "observability execution stream lookup", err)
		return
	}
	if !writeObservationStreamHeaders(w) {
		return
	}
	controller := http.NewResponseController(w)
	last := ""
	for {
		if err := writeObservationSnapshot(w, controller, map[string]any{"record": record, "steps": steps}, &last); err != nil {
			return
		}
		if terminalObservationStatus(record.Status) {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
		record, steps, err = h.query.Get(r.Context(), filter, currentUser(r).ID, kind, id)
		if err != nil {
			return
		}
	}
}

func observabilityPage(r *http.Request) (int, int, error) {
	page, size := 1, 30
	if value := r.URL.Query().Get("page"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			return 0, 0, errors.New("page is invalid")
		}
		page = parsed
	}
	if value := r.URL.Query().Get("page_size"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 100 {
			return 0, 0, errors.New("page_size is invalid")
		}
		size = parsed
	}
	return page, size, nil
}

func writeObservationStreamHeaders(w http.ResponseWriter) bool {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	return true
}

func writeObservationSnapshot(w http.ResponseWriter, controller *http.ResponseController, value any, last *string) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	encoded := string(payload)
	if encoded == *last {
		if _, err := w.Write([]byte(": keep-alive\n\n")); err != nil {
			return err
		}
		return controller.Flush()
	}
	if _, err := w.Write([]byte("event: snapshot\ndata: " + encoded + "\n\n")); err != nil {
		return err
	}
	if err := controller.Flush(); err != nil {
		return err
	}
	*last = encoded
	return nil
}

func terminalObservationStatus(status string) bool {
	switch status {
	case "succeeded", "failed", "cancelled":
		return true
	default:
		return false
	}
}
