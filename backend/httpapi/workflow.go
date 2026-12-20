package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/pagination"
	"opsseek/backend/resource"
)

type workflowRunHandler struct {
	resources resourceService
	runs      engine.WorkflowRunStore
	executor  workflowExecutionService
	events    engine.EventStore
}

type workflowExecutionService interface {
	SubmitRun(context.Context, engine.Workflow, engine.WorkflowRun) (engine.WorkflowRun, error)
}

type createWorkflowRunRequest struct {
	ExecutionID string         `json:"execution_id,omitempty"`
	Input       map[string]any `json:"input,omitempty"`
}

func registerWorkflowRoutes(router chi.Router, resources resourceService, runs engine.WorkflowRunStore, executor workflowExecutionService, events engine.EventStore, requirePermission func(authorization.Permission) func(http.Handler) http.Handler) {
	if resources == nil || runs == nil {
		return
	}
	guard := func(permission authorization.Permission) func(http.Handler) http.Handler {
		if requirePermission == nil {
			return func(next http.Handler) http.Handler { return next }
		}
		return requirePermission(permission)
	}
	h := workflowRunHandler{resources: resources, runs: runs, executor: executor, events: events}
	router.With(guard(authorization.DiagnosisStart)).Post("/workflows/{workflowID}/runs", h.create)
	router.With(guard(authorization.DiagnosisRead)).Get("/workflows/{workflowID}/runs", h.list)
	router.With(guard(authorization.DiagnosisRead)).Get("/workflow-runs/{runID}", h.get)
	router.With(guard(authorization.DiagnosisRead)).Get("/workflow-runs/{runID}/events", h.eventsForRun)
	router.With(guard(authorization.DiagnosisStart)).Post("/workflow-runs/{runID}/start", h.start)
	router.With(guard(authorization.DiagnosisStart)).Post("/workflow-runs/{runID}/resume", h.resume)
	router.With(guard(authorization.DiagnosisStart)).Post("/workflow-runs/{runID}/cancel", h.cancel)
}

func (h workflowRunHandler) eventsForRun(w http.ResponseWriter, r *http.Request) {
	if h.events == nil {
		writeError(w, r, http.StatusNotImplemented, "not_configured", "workflow event store is not configured")
		return
	}
	run, err := h.runs.GetWorkflowRun(r.Context(), chi.URLParam(r, "runID"))
	if err != nil {
		writeWorkflowError(w, r, err)
		return
	}
	if _, err := h.workflow(r.Context(), run.WorkflowID); err != nil {
		writeWorkflowError(w, r, err)
		return
	}
	// Use the common AI execution SSE implementation so cursor parsing,
	// flushing, terminal events and Last-Event-ID remain identical.
	ctx := chi.NewRouteContext()
	ctx.URLParams.Add("executionID", run.ExecutionID)
	request := r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, ctx))
	engineEventHandler{store: h.events}.events(w, request)
}

func (h workflowRunHandler) workflow(ctx context.Context, id string) (engine.Workflow, error) {
	item, err := h.resources.Get(ctx, strings.TrimSpace(id))
	if err != nil {
		return engine.Workflow{}, err
	}
	if item.Kind != "Workflow" || !resourceAllowed(ctx, item) {
		return engine.Workflow{}, authorization.ErrForbidden
	}
	return engine.WorkflowFromResource(item.ID, item.ScopeID, item.Name, item.Config)
}

func resourceAllowed(ctx context.Context, item resource.Resource) bool {
	if filter, restricted := authorization.ResourceFilterFromContext(ctx); restricted {
		return filter.Allows(item.ScopeID, item.ID)
	}
	if filter, restricted := authorization.ScopeFilterFromContext(ctx); restricted {
		return filter.Allows(item.ScopeID)
	}
	return true
}

func (h workflowRunHandler) create(w http.ResponseWriter, r *http.Request) {
	wf, err := h.workflow(r.Context(), chi.URLParam(r, "workflowID"))
	if err != nil {
		writeWorkflowError(w, r, err)
		return
	}
	if !wf.Enabled {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "workflow is disabled")
		return
	}
	var body createWorkflowRunRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	executionID := strings.TrimSpace(body.ExecutionID)
	if executionID == "" {
		executionID = "workflow-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	run, err := h.runs.CreateWorkflowRun(r.Context(), engine.WorkflowRunInput{WorkflowID: wf.ID, WorkflowVersion: wf.Version, ExecutionID: executionID, ScopeID: wf.ScopeID, CreatedBy: currentUser(r).ID, Input: body.Input})
	if err != nil {
		writeWorkflowError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (h workflowRunHandler) list(w http.ResponseWriter, r *http.Request) {
	if _, err := h.workflow(r.Context(), chi.URLParam(r, "workflowID")); err != nil {
		writeWorkflowError(w, r, err)
		return
	}
	limit, before, ok := historyRequest(w, r)
	if !ok {
		return
	}
	items, err := h.runs.ListWorkflowRuns(r.Context(), chi.URLParam(r, "workflowID"), limit+1, before)
	if err != nil {
		writeWorkflowError(w, r, err)
		return
	}
	writeHistory(w, r, items, limit, func(item engine.WorkflowRun) pagination.Position {
		return pagination.Position{CreatedAt: item.CreatedAt, ID: item.ID}
	})
}

func (h workflowRunHandler) get(w http.ResponseWriter, r *http.Request) {
	run, err := h.runs.GetWorkflowRun(r.Context(), chi.URLParam(r, "runID"))
	if err != nil {
		writeWorkflowError(w, r, err)
		return
	}
	if _, err := h.workflow(r.Context(), run.WorkflowID); err != nil {
		writeWorkflowError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h workflowRunHandler) start(w http.ResponseWriter, r *http.Request)  { h.execute(w, r, false) }
func (h workflowRunHandler) resume(w http.ResponseWriter, r *http.Request) { h.execute(w, r, true) }
func (h workflowRunHandler) execute(w http.ResponseWriter, r *http.Request, resume bool) {
	run, err := h.runs.GetWorkflowRun(r.Context(), chi.URLParam(r, "runID"))
	if err != nil {
		writeWorkflowError(w, r, err)
		return
	}
	wf, err := h.workflow(r.Context(), run.WorkflowID)
	if err != nil {
		writeWorkflowError(w, r, err)
		return
	}
	if resume != (run.Status == engine.WorkflowRunWaitingApproval) {
		writeWorkflowError(w, r, engine.ErrWorkflowRunConflict)
		return
	}
	if h.executor == nil {
		writeError(w, r, http.StatusNotImplemented, "not_configured", "workflow executor is not configured")
		return
	}
	updated, err := h.executor.SubmitRun(r.Context(), wf, run)
	if err != nil {
		writeWorkflowError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, updated)
}
func (h workflowRunHandler) cancel(w http.ResponseWriter, r *http.Request) {
	run, err := h.runs.GetWorkflowRun(r.Context(), chi.URLParam(r, "runID"))
	if err == nil {
		_, err = h.workflow(r.Context(), run.WorkflowID)
	}
	if err == nil {
		run, err = h.runs.CancelWorkflowRun(r.Context(), run.ID)
		if err == nil {
			if canceler, ok := h.executor.(interface {
				CancelRun(context.Context, string) error
			}); ok {
				_ = canceler.CancelRun(r.Context(), run.ID)
			}
		}
	}
	if err != nil {
		writeWorkflowError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func writeWorkflowError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, engine.ErrWorkflowRunNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", "Workflow run not found")
	case errors.Is(err, engine.ErrWorkflowRunConflict):
		writeError(w, r, http.StatusConflict, "conflict", "Workflow run conflicts with existing data")
	case errors.Is(err, engine.ErrWorkflowInvalid):
		writeError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, engine.ErrWorkflowCycle):
		writeError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, authorization.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for this workflow")
	default:
		writeEngineError(w, r, err)
	}
}
