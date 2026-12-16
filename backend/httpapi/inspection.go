package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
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
	ListRuns(context.Context, string, int) ([]inspection.Run, error)
	ListTaskRuns(context.Context, string, string) ([]inspection.Run, error)
	ListRunsPage(context.Context, string, int, *inspection.RunCursor) ([]inspection.Run, bool, error)
	ListTaskRunsPage(context.Context, string, string, int, *inspection.RunCursor) ([]inspection.Run, bool, error)
	ListEvents(context.Context, string, string) ([]inspection.Event, error)
	ListEventsPage(context.Context, string, string, int, *inspection.Cursor) ([]inspection.Event, bool, error)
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
	UpdateConfiguredChannel(context.Context, string, string, inspection.NotificationChannel, map[string]string) (inspection.NotificationChannel, error)
	DeleteConfiguredChannel(context.Context, string, string) error
	TestConfiguredChannel(context.Context, string, string) error
	CreateNotificationRule(context.Context, inspection.NotificationRule) (inspection.NotificationRule, error)
	UpdateNotificationRule(context.Context, inspection.NotificationRule) (inspection.NotificationRule, error)
	ListNotificationRulesPage(context.Context, string, string, int, int) (inspection.Page[inspection.NotificationRule], error)
	ListNotificationRecords(context.Context, string, string) ([]inspection.NotificationRecord, error)
	ListNotificationRecordsPage(context.Context, string, string, int, *inspection.Cursor) ([]inspection.NotificationRecord, bool, error)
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
	WebhookURL         string            `json:"webhook_url"`
	Status             string            `json:"status"`
	RateLimitPerMinute int               `json:"rate_limit_per_minute"`
	ShareWithChildren  *bool             `json:"share_with_children,omitempty"`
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
	router.With(guard(authorization.InspectionManage)).Put("/inspection-tasks/{taskID}", h.createTask)
	router.With(guard(authorization.InspectionManage), guard(authorization.InspectionExecute)).Post("/inspection-tasks/debug", h.createTask)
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
		router.With(guard(authorization.NotificationManage)).Put("/inspection-notification-rules/{ruleID}", h.updateNotificationRule)
		router.With(guard(authorization.NotificationManage)).Delete("/inspection-notification-rules/{ruleID}", h.deleteNotificationRule)
	}
}
func (h inspectionHandler) createTask(w http.ResponseWriter, r *http.Request) {
	var body taskRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	if (body.SkillID != "" && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.SkillExecute)) ||
		(body.ExpertID != "" && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.ExpertUse)) ||
		(body.ExpertGroupID != "" && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.ExpertGroupUse)) {
		return
	}
	input := inspection.Task{ID: chi.URLParam(r, "taskID"), ScopeID: body.ScopeID, Name: body.Name, Description: body.Description, Cron: body.Cron, Status: body.Status, TargetScopeIDs: body.TargetScopeIDs, TargetResourceIDs: body.TargetResourceIDs, TargetApplicationIDs: body.TargetApplicationIDs, TargetLabels: body.TargetLabels, Labels: body.Labels, SkillID: body.SkillID, SkillVersionID: body.SkillVersionID, ExpertID: body.ExpertID, ExpertVersionID: body.ExpertVersionID, ExpertGroupID: body.ExpertGroupID, ExpertGroupVersionID: body.ExpertGroupVersionID, Timeout: time.Duration(body.TimeoutSeconds) * time.Second, Retries: body.Retries, MaxToolCalls: body.MaxToolCalls, MaxTokens: body.MaxTokens}
	if r.URL.Path == "/api/v1/inspection-tasks/debug" || strings.HasSuffix(r.URL.Path, "/inspection-tasks/debug") {
		service, ok := h.service.(interface {
			DebugTask(context.Context, inspection.Task, string, time.Time) (string, error)
		})
		if !ok {
			writeInspectionError(w, r, inspection.ErrNotFound)
			return
		}
		id, err := service.DebugTask(r.Context(), input, currentUser(r).ID, time.Now())
		if err != nil {
			writeInspectionError(w, r, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"run_id": id})
		return
	}
	var item inspection.Task
	var err error
	if r.Method == http.MethodPut {
		service, ok := h.service.(interface {
			UpdateTask(context.Context, inspection.Task, string) (inspection.Task, error)
		})
		if !ok {
			writeInspectionError(w, r, inspection.ErrNotFound)
			return
		}
		item, err = service.UpdateTask(r.Context(), input, currentUser(r).ID)
	} else {
		item, err = h.service.CreateTask(r.Context(), input, currentUser(r).ID)
	}
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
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
	writeJSON(w, http.StatusOK, items)
}
func (h inspectionHandler) listTasks(w http.ResponseWriter, r *http.Request) {
	listRequest, ok := parsePageRequest(w, r)
	if !ok {
		return
	}
	items, err := h.service.ListTasksPage(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("q"), listRequest.Page, listRequest.PageSize)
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
	listRequest, ok := parseListRequest(w, r)
	if !ok || listRequest.Mode != pagination.All && listRequest.Mode != pagination.Cursor {
		if ok {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "this list supports limit and cursor parameters")
		}
		return
	}
	scopeID := r.URL.Query().Get("scope_id")
	if listRequest.Mode == pagination.All {
		items, err := h.service.ListRuns(r.Context(), scopeID, 0)
		if taskID := r.URL.Query().Get("task_id"); taskID != "" {
			items, err = h.service.ListTaskRuns(r.Context(), scopeID, taskID)
		}
		if err != nil {
			writeInspectionError(w, r, err)
			return
		}
		total := int64(len(items))
		writeJSON(w, http.StatusOK, pagination.NewResult(items, &total, false, nil))
		return
	}
	var cursorPtr *inspection.RunCursor
	if listRequest.Cursor != "" {
		cursor, err := pagination.DecodeCursor[inspection.RunCursor](listRequest.Cursor)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "cursor is invalid")
			return
		}
		cursorPtr = &cursor
	}
	var items []inspection.Run
	var more bool
	var err error
	if taskID := r.URL.Query().Get("task_id"); taskID != "" {
		items, more, err = h.service.ListTaskRunsPage(r.Context(), scopeID, taskID, listRequest.Limit, cursorPtr)
	} else {
		items, more, err = h.service.ListRunsPage(r.Context(), scopeID, listRequest.Limit, cursorPtr)
	}
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	var next *string
	if more && len(items) > 0 {
		last := items[len(items)-1]
		value, err := pagination.EncodeCursor(inspection.RunCursor{WindowStart: last.WindowStart, ID: last.ID})
		if err != nil {
			writeInternalError(w, r, "encode inspection cursor", err)
			return
		}
		next = &value
	}
	writeJSON(w, http.StatusOK, cursorResponse(items, more, next))
}
func (h inspectionHandler) listEvents(w http.ResponseWriter, r *http.Request) {
	listRequest, ok := parseListRequest(w, r)
	if !ok || listRequest.Mode != pagination.All && listRequest.Mode != pagination.Cursor {
		if ok {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "this list supports limit and cursor parameters")
		}
		return
	}
	if listRequest.Mode == pagination.All {
		items, err := h.service.ListEvents(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("level"))
		if err != nil {
			writeInspectionError(w, r, err)
			return
		}
		total := int64(len(items))
		writeJSON(w, http.StatusOK, pagination.NewResult(items, &total, false, nil))
		return
	}
	var cursorPtr *inspection.Cursor
	if listRequest.Cursor != "" {
		cursor, err := pagination.DecodeCursor[inspection.Cursor](listRequest.Cursor)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "cursor is invalid")
			return
		}
		cursorPtr = &cursor
	}
	items, more, err := h.service.ListEventsPage(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("level"), listRequest.Limit, cursorPtr)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	var next *string
	if more && len(items) > 0 {
		last := items[len(items)-1]
		value, err := pagination.EncodeCursor(inspection.Cursor{CreatedAt: last.CreatedAt, ID: last.ID})
		if err != nil {
			writeInternalError(w, r, "encode inspection event cursor", err)
			return
		}
		next = &value
	}
	writeJSON(w, http.StatusOK, cursorResponse(items, more, next))
}
func (h inspectionHandler) summary(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.Summary(r.Context(), r.URL.Query().Get("scope_id"))
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}
func (h inspectionHandler) listChannels(w http.ResponseWriter, r *http.Request) {
	listRequest, ok := parsePageRequest(w, r)
	if !ok {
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
	writeJSON(w, http.StatusOK, items)
}

func (h inspectionHandler) createConfiguredChannel(w http.ResponseWriter, r *http.Request) {
	var body channelRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	if body.Kind == "" && body.WebhookURL != "" {
		body.Kind = "webhook"
		body.Config = map[string]string{"url": body.WebhookURL}
	}
	share := body.ShareWithChildren != nil && *body.ShareWithChildren
	item, err := h.service.(notificationAdminService).CreateConfiguredChannel(r.Context(), inspection.NotificationChannel{ScopeID: body.ScopeID, Name: body.Name, Kind: body.Kind, Status: body.Status, RateLimitPerMinute: body.RateLimitPerMinute, ShareWithChildren: share}, body.Config)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	h.recordNotificationAudit(r, "notification.channel.create", "notification_channel", item.ID, item.ScopeID)
	writeJSON(w, http.StatusCreated, item)
}

func (h inspectionHandler) updateConfiguredChannel(w http.ResponseWriter, r *http.Request) {
	var body channelRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	share := body.ShareWithChildren != nil && *body.ShareWithChildren
	item, err := h.service.(notificationAdminService).UpdateConfiguredChannel(r.Context(), body.ScopeID, chi.URLParam(r, "channelID"), inspection.NotificationChannel{Name: body.Name, Status: body.Status, RateLimitPerMinute: body.RateLimitPerMinute, ShareWithChildren: share, ShareWithChildrenSet: body.ShareWithChildren != nil}, body.Config)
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
	listRequest, ok := parseListRequest(w, r)
	if !ok || listRequest.Mode != pagination.All && listRequest.Mode != pagination.Cursor {
		if ok {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "this list supports limit and cursor parameters")
		}
		return
	}
	service := h.service.(notificationAdminService)
	if listRequest.Mode == pagination.All {
		items, err := service.ListNotificationRecords(r.Context(), scopeID, ruleID)
		if err != nil {
			writeInspectionError(w, r, err)
			return
		}
		total := int64(len(items))
		writeJSON(w, http.StatusOK, pagination.NewResult(items, &total, false, nil))
		return
	}
	var cursorPtr *inspection.Cursor
	if listRequest.Cursor != "" {
		cursor, err := pagination.DecodeCursor[inspection.Cursor](listRequest.Cursor)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "cursor is invalid")
			return
		}
		cursorPtr = &cursor
	}
	var items []inspection.NotificationRecord
	var more bool
	var err error
	items, more, err = service.ListNotificationRecordsPage(r.Context(), scopeID, ruleID, listRequest.Limit, cursorPtr)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	var next *string
	if more && len(items) > 0 {
		last := items[len(items)-1]
		value, err := pagination.EncodeCursor(inspection.Cursor{CreatedAt: last.CreatedAt, ID: last.ID})
		if err != nil {
			writeInternalError(w, r, "encode notification cursor", err)
			return
		}
		next = &value
	}
	writeJSON(w, http.StatusOK, cursorResponse(items, more, next))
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
	var body notificationRuleRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.service.(notificationAdminService).UpdateNotificationRule(r.Context(), inspection.NotificationRule{ID: chi.URLParam(r, "ruleID"), ScopeID: body.ScopeID, Name: body.Name, Status: body.Status, Conditions: body.Conditions, ConditionMatch: body.ConditionMatch, ActiveDays: body.ActiveDays, ActiveDates: body.ActiveDates, ActiveStart: body.ActiveStart, ActiveEnd: body.ActiveEnd, Priority: body.Priority, SubjectTemplate: body.SubjectTemplate, BodyTemplate: body.BodyTemplate, ChannelIDs: body.ChannelIDs, ChannelTemplates: body.ChannelTemplates})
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
