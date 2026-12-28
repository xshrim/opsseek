package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"opsseek/backend/application"
	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/inspection"
	"opsseek/backend/pagination"
)

type inspectionService interface {
	CreateTask(context.Context, inspection.Task, string) (inspection.Task, error)
	ListTasksPage(context.Context, string, string, int, int) (inspection.Page[inspection.Task], error)
	StartManualRun(context.Context, string, string, time.Time) (string, error)

	ListRunsPage(context.Context, string, inspection.RunFilter, int, *inspection.RunCursor) ([]inspection.Run, bool, error)

	ListEventsPage(context.Context, string, string, int, *pagination.Position) ([]inspection.Event, bool, error)
	Summary(context.Context, string) (inspection.Summary, error)
	ListChannelsPage(context.Context, string, string, int, int) (inspection.Page[inspection.NotificationChannel], error)
	SetTaskStatus(context.Context, string, string, string) error
}

type inspectionApplicationService interface {
	ListApplications(context.Context, string) ([]application.Application, error)
}

type notificationAdminService interface {
	ListNotificationProviders(context.Context, string) ([]inspection.NotificationProvider, error)
	CreateConfiguredChannel(context.Context, inspection.NotificationChannel, map[string]string) (inspection.NotificationChannel, error)
	UpdateConfiguredChannel(context.Context, string, inspection.NotificationChannelPatch) (inspection.NotificationChannel, error)
	DeleteConfiguredChannel(context.Context, string, string) error
	TestConfiguredChannel(context.Context, string, string) error
	CreateNotificationRule(context.Context, inspection.NotificationRule) (inspection.NotificationRule, error)
	UpdateNotificationRule(context.Context, string, inspection.NotificationRulePatch) (inspection.NotificationRule, error)
	ListNotificationRulesPage(context.Context, string, string, int, int) (inspection.Page[inspection.NotificationRule], error)

	ListNotificationRecordsPage(context.Context, string, string, int, *pagination.Position) ([]inspection.NotificationRecord, bool, error)
	DeleteNotificationRule(context.Context, string, string) error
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
	ExpertVersionID      string            `json:"expert_version_id"`
	ExpertGroupID        string            `json:"expert_group_id"`
	ExpertGroupVersionID string            `json:"expert_group_version_id"`
	SkillID              string            `json:"skill_id"`
	SkillVersionID       string            `json:"skill_version_id"`
	TargetLabels         map[string]string `json:"target_labels"`
	Labels               map[string]string `json:"labels"`
	TimeoutSeconds       int               `json:"timeout_seconds"`
	Retries              int               `json:"retries"`
	MaxToolCalls         int               `json:"max_tool_calls"`
	MaxTokens            int64             `json:"max_tokens"`
}
type channelRequest struct {
	ScopeID            string            `json:"scope_id"`
	Name               string            `json:"name"`
	Kind               string            `json:"kind"`
	Config             map[string]string `json:"config"`
	Status             string            `json:"status"`
	RateLimitPerMinute int               `json:"rate_limit_per_minute"`
}
type notificationRuleRequest struct {
	ScopeID          string                           `json:"scope_id"`
	Name             string                           `json:"name"`
	Status           string                           `json:"status"`
	Conditions       []inspection.RuleCondition       `json:"conditions"`
	ConditionMatch   string                           `json:"condition_match"`
	ActiveDays       []string                         `json:"active_days"`
	ActiveDates      []string                         `json:"active_dates"`
	ActiveStart      string                           `json:"active_start"`
	ActiveEnd        string                           `json:"active_end"`
	Priority         int                              `json:"priority"`
	SubjectTemplate  string                           `json:"subject_template"`
	BodyTemplate     string                           `json:"body_template"`
	ChannelIDs       []string                         `json:"channel_ids"`
	ChannelTemplates []inspection.RuleChannelTemplate `json:"channel_templates"`
}

func registerInspectionRoutes(router chi.Router, service inspectionService, auditor audit.Logger, requirePermission func(authorization.Permission) func(http.Handler) http.Handler, authorizationServices ...authorizationService) {
	if service == nil {
		return
	}
	guard := func(p authorization.Permission) func(http.Handler) http.Handler {
		if requirePermission == nil {
			return func(next http.Handler) http.Handler { return next }
		}
		return requirePermission(p)
	}
	var access authorizationService
	if len(authorizationServices) > 0 {
		access = authorizationServices[0]
	}
	h := inspectionHandler{service: service, auditor: auditor, authorization: access}
	if deleter, ok := service.(interface {
		DeleteTask(context.Context, string, string) error
	}); ok {
		router.With(guard(authorization.InspectionManage)).Delete("/inspection-tasks/{taskID}", func(w http.ResponseWriter, r *http.Request) {
			if err := deleter.DeleteTask(r.Context(), r.URL.Query().Get("scope_id"), chi.URLParam(r, "taskID")); err != nil {
				writeInspectionError(w, r, err)
				return
			}
			if h.auditor != nil {
				_ = h.auditor.Record(r.Context(), audit.Event{ActorUserID: currentUser(r).ID, Action: "inspection.task.delete", TargetType: "inspection_task", TargetID: chi.URLParam(r, "taskID"), ScopeID: r.URL.Query().Get("scope_id"), Result: "success"})
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}
	router.With(guard(authorization.InspectionManage)).Post("/inspection-tasks", h.createTask)
	router.With(guard(authorization.InspectionManage)).Post("/inspection-tasks/preview", h.previewTargets)
	router.With(guard(authorization.InspectionManage)).Patch("/inspection-tasks/{taskID}", h.updateTask)
	router.With(guard(authorization.InspectionManage), guard(authorization.InspectionExecute)).Post("/inspection-tasks/debug", h.debugTask)
	router.With(guard(authorization.InspectionManage), guard(authorization.InspectionExecute)).Get("/inspection-runs/{runID}/debug", h.debugProgress)
	router.With(guard(authorization.InspectionManage)).Get("/inspection-tasks", h.listTasks)
	router.With(guard(authorization.InspectionManage)).Get("/inspection-summary", h.summary)
	router.With(guard(authorization.InspectionManage)).Get("/inspection-events", h.listEvents)
	if _, ok := service.(inspectionApplicationService); ok {
		router.With(guard(authorization.InspectionManage)).Get("/inspection-applications", h.listApplications)
	}
	router.With(guard(authorization.InspectionExecute)).Post("/inspection-tasks/{taskID}/runs", h.manualRun)
	router.With(guard(authorization.InspectionManage)).Patch("/inspection-tasks/{taskID}/status", h.setTaskStatus)
	router.With(guard(authorization.InspectionManage)).Get("/inspection-runs", h.listRuns)
	if _, ok := service.(notificationAdminService); ok {
		router.With(guard(authorization.NotificationRead)).Get("/notification-providers", h.listNotificationProviders)
		router.With(guard(authorization.NotificationManage)).Post("/notification-channels", h.createConfiguredChannel)
		router.With(guard(authorization.NotificationRead)).Get("/notification-channels", h.listChannels)
		router.With(guard(authorization.NotificationManage)).Patch("/notification-channels/{channelID}", h.updateConfiguredChannel)
		router.With(guard(authorization.NotificationManage)).Delete("/notification-channels/{channelID}", h.deleteConfiguredChannel)
		router.With(guard(authorization.NotificationTest)).Post("/notification-channels/{channelID}/test", h.testConfiguredChannel)
		router.With(guard(authorization.NotificationRead)).Get("/inspection-notification-rules", h.listNotificationRules)
		router.With(guard(authorization.NotificationRead)).Get("/inspection-notification-rules/{ruleID}/notifications", h.listNotificationRecords)
		router.With(guard(authorization.NotificationManage)).Post("/inspection-notification-rules", h.createNotificationRule)
		router.With(guard(authorization.NotificationManage)).Patch("/inspection-notification-rules/{ruleID}", h.updateNotificationRule)
		router.With(guard(authorization.NotificationManage)).Delete("/inspection-notification-rules/{ruleID}", h.deleteNotificationRule)
	}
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
	service, ok := h.service.(interface {
		UpdateTask(context.Context, string, inspection.TaskPatch, string) (inspection.Task, error)
	})
	if !ok {
		writeInspectionError(w, r, inspection.ErrNotFound)
		return
	}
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
	item, err := service.UpdateTask(r.Context(), chi.URLParam(r, "taskID"), input, currentUser(r).ID)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h inspectionHandler) debugProgress(w http.ResponseWriter, r *http.Request) {
	service, ok := h.service.(interface {
		DebugProgress(context.Context, string, string, string) (inspection.DebugProgress, error)
	})
	if !ok {
		writeInspectionError(w, r, inspection.ErrNotFound)
		return
	}
	progress, err := service.DebugProgress(r.Context(), r.URL.Query().Get("scope_id"), chi.URLParam(r, "runID"), currentUser(r).ID)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, progress)
}

func (h inspectionHandler) previewTargets(w http.ResponseWriter, r *http.Request) {
	service, ok := h.service.(interface {
		PreviewTargets(context.Context, inspection.Task) (inspection.TargetPreview, error)
	})
	if !ok {
		writeInspectionError(w, r, inspection.ErrNotFound)
		return
	}
	var body struct {
		ScopeID      string   `json:"scope_id"`
		Scopes       []string `json:"target_scope_ids"`
		Resources    []string `json:"target_resource_ids"`
		Applications []string `json:"target_application_ids"`
	}
	if !decodeRequest(w, r, &body) {
		return
	}
	preview, err := service.PreviewTargets(r.Context(), inspection.Task{ScopeID: body.ScopeID, TargetScopeIDs: body.Scopes, TargetResourceIDs: body.Resources, TargetApplicationIDs: body.Applications})
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h inspectionHandler) debugTask(w http.ResponseWriter, r *http.Request) {
	service, ok := h.service.(interface {
		DebugTask(context.Context, inspection.Task, string, time.Time) (string, error)
	})
	if !ok {
		writeInspectionError(w, r, inspection.ErrNotFound)
		return
	}
	input, ok := h.decodeTaskInput(w, r)
	if !ok {
		return
	}
	id, err := service.DebugTask(r.Context(), input, currentUser(r).ID, time.Now())
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"run_id": id})
}

func (h inspectionHandler) decodeTaskInput(w http.ResponseWriter, r *http.Request) (inspection.Task, bool) {
	body := taskRequest{TimeoutSeconds: 300, MaxToolCalls: 24}
	if !decodeRequest(w, r, &body) {
		return inspection.Task{}, false
	}
	if ((body.ProviderID != "" || body.ModelName != "") && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.ProviderUse)) ||
		(body.SkillID != "" && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.SkillExecute)) ||
		(body.ExpertID != "" && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.ExpertUse)) ||
		(body.ExpertGroupID != "" && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.ExpertGroupUse)) {
		return inspection.Task{}, false
	}
	input := inspection.Task{ID: chi.URLParam(r, "taskID"), ScopeID: body.ScopeID, Name: body.Name, Description: body.Description, Cron: body.Cron, Status: body.Status, TargetScopeIDs: body.TargetScopeIDs, TargetResourceIDs: body.TargetResourceIDs, TargetApplicationIDs: body.TargetApplicationIDs, TargetLabels: body.TargetLabels, Labels: body.Labels, SkillID: body.SkillID, SkillVersionID: body.SkillVersionID, ExpertID: body.ExpertID, ExpertVersionID: body.ExpertVersionID, ExpertGroupID: body.ExpertGroupID, ExpertGroupVersionID: body.ExpertGroupVersionID, Timeout: time.Duration(body.TimeoutSeconds) * time.Second, Retries: body.Retries, MaxToolCalls: body.MaxToolCalls, MaxTokens: body.MaxTokens}
	input.ProviderID, input.ModelName = body.ProviderID, body.ModelName
	return input, true
}
func (h inspectionHandler) listApplications(w http.ResponseWriter, r *http.Request) {
	service, ok := h.service.(inspectionApplicationService)
	if !ok {
		writeInspectionError(w, r, inspection.ErrNotFound)
		return
	}
	items, err := service.ListApplications(r.Context(), r.URL.Query().Get("scope_id"))
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, collection(items))
}
func inspectionListContext(r *http.Request) context.Context {
	ctx := r.Context()
	if r.URL.Query().Get("current_only") != "true" {
		return ctx
	}
	scope := r.URL.Query().Get("scope_id")
	filter, restricted := authorization.ScopeFilterFromContext(ctx)
	if restricted && !filter.Allows(scope) {
		return ctx
	}
	filter.ScopeIDs = []string{scope}
	return authorization.WithScopeFilter(ctx, filter)
}

func (h inspectionHandler) listTasks(w http.ResponseWriter, r *http.Request) {
	listRequest, ok := parsePageRequest(w, r)
	if !ok {
		return
	}
	items, err := h.service.ListTasksPage(inspectionListContext(r), r.URL.Query().Get("scope_id"), r.URL.Query().Get("q"), listRequest.Page, listRequest.PageSize)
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
	filter := inspection.RunFilter{TaskID: params.Get("task_id"), IDs: params["run_id"]}
	items, more, err := h.service.ListRunsPage(inspectionListContext(r), scopeID, filter, listRequest.Limit, cursorPtr)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeCursorPage(w, r, items, more, func(last inspection.Run) inspection.RunCursor {
		return inspection.RunCursor{WindowStart: last.WindowStart, ID: last.ID}
	})
}

func (h inspectionHandler) listEvents(w http.ResponseWriter, r *http.Request) {
	limit, cursor, ok := historyRequest(w, r)
	if !ok {
		return
	}
	items, more, err := h.service.ListEventsPage(inspectionListContext(r), r.URL.Query().Get("scope_id"), r.URL.Query().Get("level"), limit, cursor)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeCursorPage(w, r, items, more, func(last inspection.Event) pagination.Position {
		return pagination.Position{CreatedAt: last.CreatedAt, ID: last.ID}
	})
}

func (h inspectionHandler) summary(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.Summary(inspectionListContext(r), r.URL.Query().Get("scope_id"))
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}
func (h inspectionHandler) listChannels(w http.ResponseWriter, r *http.Request) {
	listRequest, ok := parseListRequest(w, r)
	if !ok {
		return
	}
	if listRequest.Mode != pagination.All && listRequest.Mode != pagination.Page {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "this list supports page and page_size parameters")
		return
	}
	items, err := h.service.ListChannelsPage(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("q"), listRequest.Page, listRequest.PageSize)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items.Items, items.Total, listRequest))
}

func (h inspectionHandler) listNotificationProviders(w http.ResponseWriter, r *http.Request) {
	service := h.service.(notificationAdminService)
	items, err := service.ListNotificationProviders(r.Context(), r.URL.Query().Get("scope_id"))
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, collection(items))
}

func (h inspectionHandler) createConfiguredChannel(w http.ResponseWriter, r *http.Request) {
	var body channelRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.service.(notificationAdminService).CreateConfiguredChannel(r.Context(), inspection.NotificationChannel{ScopeID: body.ScopeID, Name: body.Name, Kind: body.Kind, Status: body.Status, RateLimitPerMinute: body.RateLimitPerMinute}, body.Config)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	h.recordNotificationAudit(r, "notification.channel.create", "notification_channel", item.ID, item.ScopeID)
	writeJSON(w, http.StatusCreated, item)
}

func (h inspectionHandler) updateConfiguredChannel(w http.ResponseWriter, r *http.Request) {
	var body inspection.NotificationChannelPatch
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.service.(notificationAdminService).UpdateConfiguredChannel(r.Context(), chi.URLParam(r, "channelID"), body)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	h.recordNotificationAudit(r, "notification.channel.update", "notification_channel", item.ID, item.ScopeID)
	writeJSON(w, http.StatusOK, item)
}

func (h inspectionHandler) deleteConfiguredChannel(w http.ResponseWriter, r *http.Request) {
	scopeID, id := r.URL.Query().Get("scope_id"), chi.URLParam(r, "channelID")
	if err := h.service.(notificationAdminService).DeleteConfiguredChannel(r.Context(), scopeID, id); err != nil {
		writeInspectionError(w, r, err)
		return
	}
	h.recordNotificationAudit(r, "notification.channel.delete", "notification_channel", id, scopeID)
	w.WriteHeader(http.StatusNoContent)
}

func (h inspectionHandler) testConfiguredChannel(w http.ResponseWriter, r *http.Request) {
	scopeID := r.URL.Query().Get("scope_id")
	if err := h.service.(notificationAdminService).TestConfiguredChannel(r.Context(), scopeID, chi.URLParam(r, "channelID")); err != nil {
		writeInspectionError(w, r, err)
		return
	}
	h.recordNotificationAudit(r, "notification.channel.test", "notification_channel", chi.URLParam(r, "channelID"), scopeID)
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

func (h inspectionHandler) listNotificationRules(w http.ResponseWriter, r *http.Request) {
	listRequest, ok := parsePageRequest(w, r)
	if !ok {
		return
	}
	service := h.service.(notificationAdminService)
	items, err := service.ListNotificationRulesPage(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("q"), listRequest.Page, listRequest.PageSize)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items.Items, items.Total, listRequest))
}

func (h inspectionHandler) listNotificationRecords(w http.ResponseWriter, r *http.Request) {
	scopeID, ruleID := r.URL.Query().Get("scope_id"), chi.URLParam(r, "ruleID")
	limit, cursor, ok := historyRequest(w, r)
	if !ok {
		return
	}
	service := h.service.(notificationAdminService)
	items, more, err := service.ListNotificationRecordsPage(r.Context(), scopeID, ruleID, limit, cursor)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeCursorPage(w, r, items, more, func(last inspection.NotificationRecord) pagination.Position {
		return pagination.Position{CreatedAt: last.CreatedAt, ID: last.ID}
	})
}

func (h inspectionHandler) createNotificationRule(w http.ResponseWriter, r *http.Request) {
	var body notificationRuleRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.service.(notificationAdminService).CreateNotificationRule(r.Context(), inspection.NotificationRule{ScopeID: body.ScopeID, Name: body.Name, Status: body.Status, Conditions: body.Conditions, ConditionMatch: body.ConditionMatch, ActiveDays: body.ActiveDays, ActiveDates: body.ActiveDates, ActiveStart: body.ActiveStart, ActiveEnd: body.ActiveEnd, Priority: body.Priority, SubjectTemplate: body.SubjectTemplate, BodyTemplate: body.BodyTemplate, ChannelIDs: body.ChannelIDs, ChannelTemplates: body.ChannelTemplates})
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	h.recordNotificationAudit(r, "notification.rule.create", "inspection_notification_rule", item.ID, item.ScopeID)
	writeJSON(w, http.StatusCreated, item)
}

func (h inspectionHandler) updateNotificationRule(w http.ResponseWriter, r *http.Request) {
	var body inspection.NotificationRulePatch
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.service.(notificationAdminService).UpdateNotificationRule(r.Context(), chi.URLParam(r, "ruleID"), body)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	h.recordNotificationAudit(r, "notification.rule.update", "inspection_notification_rule", item.ID, item.ScopeID)
	writeJSON(w, http.StatusOK, item)
}

func (h inspectionHandler) deleteNotificationRule(w http.ResponseWriter, r *http.Request) {
	scopeID, id := r.URL.Query().Get("scope_id"), chi.URLParam(r, "ruleID")
	if err := h.service.(notificationAdminService).DeleteNotificationRule(r.Context(), scopeID, id); err != nil {
		writeInspectionError(w, r, err)
		return
	}
	h.recordNotificationAudit(r, "notification.rule.delete", "inspection_notification_rule", id, scopeID)
	w.WriteHeader(http.StatusNoContent)
}

func (h inspectionHandler) recordNotificationAudit(r *http.Request, action, targetType, targetID, scopeID string) {
	if h.auditor == nil {
		return
	}
	_ = h.auditor.Record(r.Context(), audit.Event{ActorUserID: currentUser(r).ID, Action: action, TargetType: targetType, TargetID: targetID, ScopeID: scopeID, Result: "success", RequestID: middleware.GetReqID(r.Context()), ClientIP: requestClientIP(r)})
}

func writeInspectionError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, inspection.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", "Inspection item not found")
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
