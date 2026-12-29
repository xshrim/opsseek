package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/observability"
	"opsseek/backend/pagination"
)

func registerObservabilityRoutes(router chi.Router, query *observability.Query, requirePermission func(authorization.Permission) func(http.Handler) http.Handler, access authorizationService) {
	if query == nil || access == nil {
		return
	}
	guard := func(next http.Handler) http.Handler { return next }
	if requirePermission != nil {
		guard = requirePermission(authorization.DiagnosisRead)
	}
	h := observabilityHandler{query: query}
	router = router.With(guard)
	guard = withInspectionVisibility(access)
	router.With(guard).Get("/observability/executions", h.list(false))
	router.With(guard).Get("/observability/executions/stream", h.list(true))
	router.With(guard).Get("/observability/executions/{kind}/{id}", h.detail(false))
	router.With(guard).Get("/observability/executions/{kind}/{id}/stream", h.detail(true))
}

func withInspectionVisibility(access authorizationService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if access == nil {
				writeError(w, r, http.StatusForbidden, "forbidden", "Execution access is unavailable")
				return
			}
			filter, err := access.ResourceFilter(r.Context(), authorization.Subject{UserID: currentUser(r).ID}, authorization.InspectionManage)
			if err != nil {
				writeInternalError(w, r, "inspection visibility", err)
				return
			}
			ctx := authorization.WithCapabilityFilter(r.Context(), authorization.ScopeFilter{Permission: authorization.InspectionManage, ScopeIDs: filter.ScopeIDs})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

type observabilityHandler struct{ query *observability.Query }

func (h observabilityHandler) workspace(w http.ResponseWriter, r *http.Request) (authorization.ScopeFilter, bool) {
	filter, ok := authorization.ScopeFilterFromContext(r.Context())
	if ok {
		var err error
		filter, err = h.query.Workspace(r.Context(), filter, r.URL.Query().Get("scope_id"))
		if err == nil {
			return filter, true
		}
		if !errors.Is(err, authorization.ErrForbidden) {
			writeInternalError(w, r, "observability workspace lookup", err)
			return authorization.ScopeFilter{}, false
		}
	}
	writeError(w, r, http.StatusForbidden, "forbidden", "Execution visibility is unavailable")
	return authorization.ScopeFilter{}, false
}

func (h observabilityHandler) list(stream bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		filter, ok := h.workspace(w, r)
		if !ok {
			return
		}
		limit, after, ok := historyRequest(w, r)
		if !ok {
			return
		}
		actorID := currentUser(r).ID
		listFilter, err := observabilityListFilter(r)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		if through := r.URL.Query().Get("through"); through != "" {
			pos, err := pagination.DecodeCursor[pagination.Position](through)
			if !stream || err != nil || pos.CreatedAt.IsZero() || pos.ID == "" {
				writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid live window")
				return
			}
			listFilter.Through = &pos
		}
		var previous *observability.TracePage
		interval := 15 * time.Second
		if listFilter.Recent > 0 {
			interval = time.Second
		}
		h.serve(w, r, stream, filter.ScopeIDs, false, interval, func() (any, bool, error) {
			result, err := h.query.List(r.Context(), filter, actorID, listFilter, after, limit)
			if err != nil {
				return nil, false, err
			}
			delta := listDelta(previous, result)
			previous = &result
			return delta, false, nil
		})
	}
}

func listDelta(prev *observability.TracePage, page observability.TracePage) any {
	if prev == nil {
		return page
	}
	if reflect.DeepEqual(*prev, page) {
		return nil
	}
	old := make(map[string]observability.TraceRecord, len(prev.Items))
	for _, row := range prev.Items {
		old[row.ID] = row
	}
	changed := make([]observability.TraceRecord, 0)
	order := make([]string, 0, len(page.Items))
	for _, row := range page.Items {
		order = append(order, row.ID)
		if !reflect.DeepEqual(old[row.ID], row) {
			changed = append(changed, row)
		}
	}
	page.Items = changed
	return struct {
		observability.TracePage
		Order []string `json:"order"`
	}{page, order}
}

func observabilityListFilter(r *http.Request) (observability.ListFilter, error) {
	query := r.URL.Query()
	filter := observability.ListFilter{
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
	period, err := parseTimeRange(r)
	if err != nil {
		return observability.ListFilter{}, err
	}
	filter.From, filter.To, filter.Recent = period.From, period.To, period.Recent
	return filter, nil
}

type requestTimeRange struct {
	From, To *time.Time
	Recent   time.Duration
}

func parseTimeRange(r *http.Request) (requestTimeRange, error) {
	query := r.URL.Query()
	var filter requestTimeRange
	if query.Has("recent_seconds") {
		seconds, err := strconv.ParseUint(query.Get("recent_seconds"), 10, 32)
		if err != nil || seconds == 0 || query.Has("from") || query.Has("to") {
			return requestTimeRange{}, errors.New("recent_seconds must be a positive 32-bit integer and cannot be combined with from or to")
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
			return requestTimeRange{}, errors.New(item.name + " must be an RFC3339 timestamp or YYYY-MM-DD date")
		}
		date = date.Truncate(time.Second)
		if item.name == "to" {
			date = date.Add(precision)
		}
		*item.target = &date
	}
	if filter.From != nil && filter.To != nil && !filter.From.Before(*filter.To) {
		return requestTimeRange{}, errors.New("from must not be after to")
	}
	return filter, nil
}

func (h observabilityHandler) detail(stream bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		filter, ok := h.workspace(w, r)
		if !ok {
			return
		}
		kind := strings.TrimSpace(chi.URLParam(r, "kind"))
		if kind != "diagnosis" && kind != "inspection" && kind != "workflow" {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "kind is invalid")
			return
		}
		id := kind + ":" + strings.TrimSpace(chi.URLParam(r, "id"))
		actorID := currentUser(r).ID
		after := make(map[string]int64)
		var previous *observability.TraceRecord
		detailScope := make([]string, 1)
		h.serve(w, r, stream, detailScope, true, 15*time.Second, func() (any, bool, error) {
			record, steps, err := h.query.Get(r.Context(), filter, actorID, kind, id, after)
			if err != nil {
				return nil, false, err
			}
			detailScope[0] = record.ScopeID
			done := terminalObservationStatus(record.Status)
			if previous != nil && len(steps) == 0 && reflect.DeepEqual(record, *previous) {
				return nil, done, nil
			}
			previous = &record
			return map[string]any{"record": record, "steps": steps}, done, nil
		})
	}
}

func (h observabilityHandler) serve(w http.ResponseWriter, r *http.Request, stream bool, scopes []string, detail bool, interval time.Duration, read func() (any, bool, error)) {
	var changes <-chan struct{}
	if stream && !detail {
		ch, closeSubscription := h.query.Subscribe(scopes, detail)
		defer closeSubscription()
		changes = ch
	}
	value, done, err := read()
	switch {
	case errors.Is(err, authorization.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "forbidden", "Execution is unavailable")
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
	if detail && !done {
		ch, closeSubscription := h.query.Subscribe(scopes, true)
		defer closeSubscription()
		changes = ch
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	timer := time.NewTicker(interval)
	defer timer.Stop()
	event := "snapshot"
	for {
		if value != nil {
			payload, err := json.Marshal(value)
			if err != nil {
				return
			}
			if _, err = w.Write([]byte("event: " + event + "\ndata: " + string(payload) + "\n\n")); err != nil {
				return
			}
			if controller.Flush() != nil {
				return
			}
			event = "delta"
		}
		if done {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-timer.C:
			if _, err = w.Write([]byte(": keep-alive\n\n")); err != nil || controller.Flush() != nil {
				return
			}
		case <-changes:
			// Coalesce bursts from parallel agents and streamed text fragments.
			select {
			case <-r.Context().Done():
				return
			case <-time.After(150 * time.Millisecond):
			}
			select {
			case <-changes:
			default:
			}
		}
		value, done, err = read()
		if err != nil {
			return
		}
	}
}

func terminalObservationStatus(status string) bool {
	switch status {
	case "succeeded", "failed", "cancelled":
		return true
	default:
		return false
	}
}
