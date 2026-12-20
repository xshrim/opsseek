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
	"opsseek/backend/pagination"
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
	router.With(guard).Get("/observability/executions", h.list(false))
	router.With(guard).Get("/observability/executions/stream", h.list(true))
	router.With(guard).Get("/observability/executions/{kind}/{id}", h.detail(false))
	router.With(guard).Get("/observability/executions/{kind}/{id}/stream", h.detail(true))
}

type observabilityHandler struct{ query *observability.Query }

func (h observabilityHandler) list(stream bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		listFilter, err := observabilityListFilter(r)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		serveObservation(w, r, stream, time.Second, func() (any, bool, error) {
			result, err := h.query.List(r.Context(), filter, actorID, listFilter, page, size)
			return result, false, err
		})
	}
}

func observabilityListFilter(r *http.Request) (observability.ListFilter, error) {
	query := r.URL.Query()
	filter := observability.ListFilter{
		ScopeID: query.Get("scope_id"),
		Status:  query.Get("status"),
		Search:  query.Get("q"),
		Channel: query.Get("channel"),
		Model:   query.Get("model"),
		Engine:  query.Get("engine"),
	}
	for _, kind := range query["kind"] {
		kind = strings.TrimSpace(kind)
		if kind != "diagnosis" && kind != "inspection" && kind != "workflow" {
			return observability.ListFilter{}, errors.New("kind must be diagnosis, inspection, or workflow")
		}
		filter.Kinds = append(filter.Kinds, kind)
	}
	if query.Has("recent_seconds") {
		seconds, err := strconv.ParseUint(query.Get("recent_seconds"), 10, 32)
		if err != nil || seconds == 0 || query.Has("from") || query.Has("to") {
			return observability.ListFilter{}, errors.New("recent_seconds must be a positive 32-bit integer and cannot be combined with from or to")
		}
		filter.Recent = time.Duration(seconds) * time.Second
		return filter, nil
	}
	for _, item := range []struct {
		name   string
		value  string
		target **time.Time
	}{{"from", query.Get("from"), &filter.From}, {"to", query.Get("to"), &filter.To}} {
		if item.value == "" {
			continue
		}
		layout, precision := time.RFC3339, time.Second
		if len(item.value) == len(time.DateOnly) {
			layout, precision = time.DateOnly, 24*time.Hour
		}
		date, err := time.Parse(layout, item.value)
		if err != nil {
			return observability.ListFilter{}, errors.New(item.name + " must be an RFC3339 timestamp or YYYY-MM-DD date")
		}
		date = date.Truncate(time.Second)
		if item.name == "to" {
			date = date.Add(precision)
		}
		*item.target = &date
	}
	if filter.From != nil && filter.To != nil && !filter.From.Before(*filter.To) {
		return observability.ListFilter{}, errors.New("from must not be after to")
	}
	return filter, nil
}

func (h observabilityHandler) detail(stream bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		actorID := currentUser(r).ID
		serveObservation(w, r, stream, 500*time.Millisecond, func() (any, bool, error) {
			record, steps, err := h.query.Get(r.Context(), filter, actorID, kind, id)
			return map[string]any{"record": record, "steps": steps}, terminalObservationStatus(record.Status), err
		})
	}
}

func observabilityPage(r *http.Request) (int, int, error) {
	values := r.URL.Query()
	if !values.Has("page") {
		values.Set("page", "1")
	}
	if !values.Has("page_size") {
		values.Set("page_size", "30")
	}
	req, err := pagination.Parse(values)
	if err != nil {
		return 0, 0, err
	}
	if req.PageSize > 100 {
		return 0, 0, errors.New("page_size must not exceed 100")
	}
	return req.Page, req.PageSize, nil
}

func serveObservation(w http.ResponseWriter, r *http.Request, stream bool, interval time.Duration, read func() (any, bool, error)) {
	value, done, err := read()
	switch {
	case errors.Is(err, authorization.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for these executions")
		return
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "not_found", "Execution not found")
		return
	case err != nil:
		writeInternalError(w, r, "observability execution lookup", err)
		return
	case !stream:
		writeJSON(w, http.StatusOK, value)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	controller := http.NewResponseController(w)
	last := ""
	for {
		if err := writeObservationSnapshot(w, controller, value, &last); err != nil || done {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(interval):
		}
		value, done, err = read()
		if err != nil {
			return
		}
	}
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
