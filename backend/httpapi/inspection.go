package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/application"
	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/inspection"
	"opsseek/backend/pagination"
)

type inspectionService interface {
	notificationAdminService
	DeleteTask(context.Context, string, string) error
	UpdateTask(context.Context, string, inspection.TaskPatch, string) (inspection.Task, error)
	DebugProgress(context.Context, string, string, string, string) (inspection.DebugProgress, error)
	DebugTask(context.Context, inspection.Task, bool, string, time.Time) (string, error)
	CreateTask(context.Context, inspection.Task, string) (inspection.Task, error)
	ListTasksPage(context.Context, string, inspection.TaskFilter, int, int) (inspection.Page[inspection.Task], error)
	StartManualRun(context.Context, string, string, time.Time) (string, error)

	ListRunsPage(context.Context, string, inspection.RunFilter, int, *inspection.RunCursor) ([]inspection.Run, bool, error)

	EventNotifications(context.Context, string, string, int, int) (inspection.EventNotifications, error)
	ListEventsPage(context.Context, string, inspection.EventFilter, int, *pagination.Position) ([]inspection.Event, bool, error)
	Summary(context.Context, string, []string) (inspection.Summary, error)
	ListChannelsPage(context.Context, string, string, int, int) (inspection.Page[inspection.NotificationChannel], error)
	SetTaskStatus(context.Context, string, string, string) error
	ListApplications(context.Context, string) ([]application.Application, error)
}

type inspectionHandler struct {
	service       inspectionService
	auditor       audit.Logger
	authorization authorizationService
}

type taskRequest struct {
	Status               string            `json:"status"`
	ScopeID              string            `json:"scope_id"`
	Name                 string            `json:"name"`
	Description          string            `json:"description"`
	Cron                 string            `json:"cron"`
	ProviderID           string            `json:"provider_id"`
	ModelName            string            `json:"model_name"`
	TargetScopeIDs       []string          `json:"target_scope_ids"`
	TargetResourceIDs    []string          `json:"target_resource_ids"`
	TargetApplicationIDs []string          `json:"target_application_ids"`
	ExpertID             string            `json:"expert_id"`
	ExpertGroupID        string            `json:"expert_group_id"`
	SkillID              string            `json:"skill_id"`
	Labels               map[string]string `json:"labels"`
	TimeoutSeconds       int               `json:"timeout_seconds"`
	Retries              int               `json:"retries"`
	Collaboration        int               `json:"collaboration"`
	MaxToolCalls         int               `json:"max_tool_calls"`
	MaxTokens            int64             `json:"max_tokens"`
}

func registerInspectionRoutes(router chi.Router, service inspectionService, auditor audit.Logger, guard func(authorization.Permission) func(http.Handler) http.Handler, access authorizationService) {
	if service == nil {
		return
	}
	h := inspectionHandler{service: service, auditor: auditor, authorization: access}
	router.With(guard(authorization.InspectionManage)).Delete("/inspection-tasks/{taskID}", func(w http.ResponseWriter, r *http.Request) {
		if err := h.service.DeleteTask(r.Context(), r.URL.Query().Get("scope_id"), chi.URLParam(r, "taskID")); err != nil {
			writeInspectionError(w, r, err)
			return
		}
		if h.auditor != nil {
			_ = h.auditor.Record(r.Context(), audit.Event{ActorUserID: currentUser(r).ID, Action: "inspection.task.delete", TargetType: "inspection_task", TargetID: chi.URLParam(r, "taskID"), ScopeID: r.URL.Query().Get("scope_id"), Result: "success"})
		}
		w.WriteHeader(http.StatusNoContent)
	})
	router.With(guard(authorization.InspectionManage)).Post("/inspection-tasks", h.createTask)
	router.With(guard(authorization.InspectionManage)).Post("/inspection-tasks/schedule-preview", previewInspectionSchedule)
	router.With(guard(authorization.InspectionManage)).Patch("/inspection-tasks/{taskID}", h.updateTask)
	router.With(guard(authorization.InspectionManage), guard(authorization.InspectionExecute)).Post("/inspection-tasks/debug", h.debugTask)
	router.With(guard(authorization.InspectionManage), guard(authorization.InspectionExecute)).Get("/inspection-runs/{runID}/debug", h.debugProgress)
	router.With(guard(authorization.InspectionManage)).Get("/inspection-tasks", h.listTasks)
	router.With(guard(authorization.InspectionManage)).Get("/inspection-summary", h.summary)
	router.With(guard(authorization.InspectionManage)).Get("/inspection-events", h.listEvents)
	router.With(guard(authorization.InspectionManage), h.notificationCapabilities(authorization.NotificationDeliveryRead, authorization.NotificationRetry)).Get("/inspection-events/{eventID}/notifications", h.eventNotifications)
	router.With(guard(authorization.InspectionManage)).Get("/inspection-applications", h.listApplications)
	router.With(guard(authorization.InspectionExecute)).Post("/inspection-tasks/{taskID}/runs", h.manualRun)
	router.With(guard(authorization.InspectionManage)).Patch("/inspection-tasks/{taskID}/status", h.setTaskStatus)
	router.With(guard(authorization.InspectionManage)).Get("/inspection-runs", h.listRuns)
	router.With(guard(authorization.InspectionManage), h.notificationCapabilities(authorization.NotificationDeliveryRead, authorization.NotificationRetry)).Post("/inspection-events/{eventID}/redispatch", h.redispatchNotification)
	router.Get("/notification-access", h.notificationAccess)
	router.With(guard(authorization.NotificationRead), h.notificationCapabilities(authorization.NotificationDeliveryRead)).Get("/notification-summary", h.notificationSummary)
	router.With(guard(authorization.NotificationRetry), h.notificationCapabilities(authorization.NotificationDeliveryRead)).Post("/notification-deliveries/{deliveryID}/retry", h.retryNotification)
	router.With(guard(authorization.NotificationRead)).Get("/notification-providers", h.listNotificationProviders)
	router.With(guard(authorization.NotificationChannelManage)).Post("/notification-channels", h.createConfiguredChannel)
	router.With(guard(authorization.NotificationRead), h.notificationCapabilities(authorization.NotificationChannelManage)).Get("/notification-channels", h.listChannels)
	router.With(guard(authorization.NotificationChannelManage)).Patch("/notification-channels/{channelID}", h.updateConfiguredChannel)
	router.With(guard(authorization.NotificationChannelManage)).Delete("/notification-channels/{channelID}", h.deleteConfiguredChannel)
	router.With(guard(authorization.NotificationTest), h.notificationCapabilities(authorization.NotificationChannelManage)).Post("/notification-channels/test", h.testChannelDraft)
	router.With(guard(authorization.NotificationTest)).Post("/notification-channels/{channelID}/test", h.testConfiguredChannel)
	router.With(guard(authorization.NotificationRead), h.notificationCapabilities(authorization.NotificationRuleManage)).Get("/inspection-notification-rules", h.listNotificationRules)
	router.With(guard(authorization.NotificationDeliveryRead), h.notificationCapabilities(authorization.InspectionManage, authorization.NotificationRetry)).Get("/inspection-notification-rules/{ruleID}/notifications", h.listNotificationRecords)
	router.With(guard(authorization.NotificationRuleManage), h.notificationCapabilities(authorization.NotificationChannelUse)).Post("/inspection-notification-rules", h.createNotificationRule)
	router.With(guard(authorization.NotificationRuleManage), h.notificationCapabilities(authorization.NotificationChannelUse)).Patch("/inspection-notification-rules/{ruleID}", h.updateNotificationRule)
	router.With(guard(authorization.NotificationRuleManage)).Delete("/inspection-notification-rules/{ruleID}", h.deleteNotificationRule)
}
func (h inspectionHandler) createTask(w http.ResponseWriter, r *http.Request) {
	input, ok := h.decodeTaskInput(w, r)
	if !ok {
		return
	}
	item, err := h.service.CreateTask(r.Context(), input, currentUser(r).ID)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h inspectionHandler) updateTask(w http.ResponseWriter, r *http.Request) {
	var input inspection.TaskPatch
	if !decodeRequest(w, r, &input) {
		return
	}
	if ((input.ProviderID != nil && *input.ProviderID != "" || input.ModelName != nil && *input.ModelName != "") && !requireScopedUse(w, r, h.authorization, input.ScopeID, authorization.ProviderUse)) ||
		(input.SkillID != nil && *input.SkillID != "" && !requireScopedUse(w, r, h.authorization, input.ScopeID, authorization.SkillExecute)) ||
		(input.ExpertID != nil && *input.ExpertID != "" && !requireScopedUse(w, r, h.authorization, input.ScopeID, authorization.ExpertUse)) ||
		(input.ExpertGroupID != nil && *input.ExpertGroupID != "" && !requireScopedUse(w, r, h.authorization, input.ScopeID, authorization.ExpertGroupUse)) {
		return
	}
	item, err := h.service.UpdateTask(r.Context(), chi.URLParam(r, "taskID"), input, currentUser(r).ID)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h inspectionHandler) debugProgress(w http.ResponseWriter, r *http.Request) {
	progress, err := h.service.DebugProgress(r.Context(), r.URL.Query().Get("scope_id"), chi.URLParam(r, "runID"), currentUser(r).ID, r.URL.Query().Get("cursor"))
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, progress)
}

func previewInspectionSchedule(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Cron string `json:"cron"`
	}
	if !decodeRequest(w, r, &input) {
		return
	}
	times, err := inspection.PreviewSchedule(input.Cron, time.Now())
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"times": times})
}

func (h inspectionHandler) debugTask(w http.ResponseWriter, r *http.Request) {
	body := struct {
		taskRequest
		TaskID          string `json:"task_id"`
		Revision        int64  `json:"revision"`
		RefreshVersions bool   `json:"refresh_versions"`
	}{taskRequest: defaultTaskRequest()}
	if !decodeRequest(w, r, &body) {
		return
	}
	input, ok := h.taskInput(w, r, body.taskRequest)
	if !ok {
		return
	}
	input.ID, input.Revision = body.TaskID, body.Revision
	id, err := h.service.DebugTask(r.Context(), input, body.RefreshVersions, currentUser(r).ID, time.Now())
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"run_id": id})
}

func (h inspectionHandler) decodeTaskInput(w http.ResponseWriter, r *http.Request) (inspection.Task, bool) {
	body := defaultTaskRequest()
	if !decodeRequest(w, r, &body) {
		return inspection.Task{}, false
	}
	return h.taskInput(w, r, body)
}

func defaultTaskRequest() taskRequest {
	return taskRequest{TimeoutSeconds: 300, MaxToolCalls: 64, Collaboration: 2}
}

func (h inspectionHandler) taskInput(w http.ResponseWriter, r *http.Request, body taskRequest) (inspection.Task, bool) {
	if ((body.ProviderID != "" || body.ModelName != "") && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.ProviderUse)) ||
		(body.SkillID != "" && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.SkillExecute)) ||
		(body.ExpertID != "" && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.ExpertUse)) ||
		(body.ExpertGroupID != "" && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.ExpertGroupUse)) {
		return inspection.Task{}, false
	}
	if body.Collaboration < 1 || body.Collaboration > 5 {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "协同倾向必须为 1 至 5 档")
		return inspection.Task{}, false
	}
	input := inspection.Task{ScopeID: body.ScopeID, Name: body.Name, Description: body.Description, Cron: body.Cron, Status: body.Status, TargetScopeIDs: body.TargetScopeIDs, TargetResourceIDs: body.TargetResourceIDs, TargetApplicationIDs: body.TargetApplicationIDs, Labels: body.Labels, SkillID: body.SkillID, ExpertID: body.ExpertID, ExpertGroupID: body.ExpertGroupID, TimeoutSeconds: body.TimeoutSeconds, Retries: body.Retries, Collaboration: body.Collaboration, MaxToolCalls: body.MaxToolCalls, MaxTokens: body.MaxTokens}
	input.ProviderID, input.ModelName = body.ProviderID, body.ModelName
	return input, true
}
func (h inspectionHandler) listApplications(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.ListApplications(r.Context(), r.URL.Query().Get("scope_id"))
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, collection(items))
}
func (h inspectionHandler) listTasks(w http.ResponseWriter, r *http.Request) {
	listRequest, ok := parsePageRequest(w, r)
	if !ok {
		return
	}
	params := r.URL.Query()
	items, err := h.service.ListTasksPage(r.Context(), params.Get("scope_id"), inspection.TaskFilter{TaskID: params.Get("task_id"), Query: params.Get("q"), Name: params.Get("name"), Schedule: params.Get("schedule"), Status: params.Get("status"), Target: params.Get("target")}, listRequest.Page, listRequest.PageSize)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items.Items, items.Total, listRequest))
}
func (h inspectionHandler) manualRun(w http.ResponseWriter, r *http.Request) {
	scopeID := r.URL.Query().Get("scope_id")
	id, err := h.service.StartManualRun(r.Context(), scopeID, chi.URLParam(r, "taskID"), time.Now())
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"run_id": id})
}
func (h inspectionHandler) setTaskStatus(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ScopeID string `json:"scope_id"`
		Status  string `json:"status"`
	}
	if !decodeRequest(w, r, &body) {
		return
	}
	if err := h.service.SetTaskStatus(r.Context(), body.ScopeID, chi.URLParam(r, "taskID"), body.Status); err != nil {
		writeInspectionError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (h inspectionHandler) listRuns(w http.ResponseWriter, r *http.Request) {
	listRequest, ok := parseCursorRequest(w, r)
	if !ok {
		return
	}
	scopeID := r.URL.Query().Get("scope_id")
	var cursorPtr *inspection.RunCursor
	if listRequest.Cursor != "" {
		cursor, err := pagination.DecodeCursor[inspection.RunCursor](listRequest.Cursor)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "cursor is invalid")
			return
		}
		cursorPtr = &cursor
	}
	params := r.URL.Query()
	filter := inspection.RunFilter{Summary: params.Get("view") == "summary", TaskID: params.Get("task_id"), IDs: params["run_id"]}
	items, more, err := h.service.ListRunsPage(r.Context(), scopeID, filter, listRequest.Limit, cursorPtr)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeCursorPage(w, r, items, more, func(last inspection.Run) inspection.RunCursor {
		return inspection.RunCursor{WindowStart: last.WindowStart, ID: last.ID}
	})
}

func (h inspectionHandler) eventNotifications(w http.ResponseWriter, r *http.Request) {
	req, ok := parsePageRequest(w, r)
	if !ok {
		return
	}
	records, err := h.service.EventNotifications(r.Context(), r.URL.Query().Get("scope_id"), chi.URLParam(r, "eventID"), req.Page, req.PageSize)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, records)
}

func (h inspectionHandler) listEvents(w http.ResponseWriter, r *http.Request) {
	limit, cursor, ok := historyRequest(w, r)
	if !ok {
		return
	}
	params := r.URL.Query()
	period, err := parseTimeRange(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if period.Recent > 0 {
		now := time.Now()
		from := now.Add(-period.Recent)
		period.From, period.To = &from, &now
	}
	filter := inspection.EventFilter{
		Query: params.Get("q"), Content: params.Get("content"), Task: params.Get("task"), Levels: params["level"],
		TaskID: params.Get("task_id"), EventID: params.Get("event_id"), From: period.From, To: period.To,
	}
	items, more, err := h.service.ListEventsPage(r.Context(), params.Get("scope_id"), filter, limit, cursor)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeCursorPage(w, r, items, more, func(last inspection.Event) pagination.Position {
		return pagination.Position{CreatedAt: last.CreatedAt, ID: last.ID}
	})
}

func (h inspectionHandler) summary(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.Summary(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query()["task_id"])
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}
func writeInspectionError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, inspection.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", "Inspection item not found")
	case errors.Is(err, inspection.ErrChannelLimit):
		writeError(w, r, http.StatusTooManyRequests, "rate_limited", err.Error())
	case errors.Is(err, inspection.ErrConflict):
		writeError(w, r, http.StatusConflict, "conflict", "Inspection item is not available for this operation")
	case errors.Is(err, authorization.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for this inspection")
	case inspection.IsInvalid(err):
		writeError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeInternalError(w, r, "inspection operation", err)
	}
}
