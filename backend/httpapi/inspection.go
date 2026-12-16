package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"opsseek/backend/application"
	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/inspection"
)

type inspectionService interface {
	CreateTask(context.Context, inspection.Task, string) (inspection.Task, error)
	ListTasks(context.Context, string) ([]inspection.Task, error)
	ListTasksPage(context.Context, string, string, int, int) (inspection.Page[inspection.Task], error)
	StartManualRun(context.Context, string, string, time.Time) (string, error)
	ListRuns(context.Context, string, int) ([]inspection.Run, error)
	ListRunsPage(context.Context, string, int, *inspection.RunCursor) ([]inspection.Run, bool, error)
	ListTaskRunsPage(context.Context, string, string, int, *inspection.RunCursor) ([]inspection.Run, bool, error)
	ListEventsPage(context.Context, string, string, int, *inspection.Cursor) ([]inspection.Event, bool, error)
	Summary(context.Context, string) (inspection.Summary, error)
	ListChannels(context.Context, string) ([]inspection.NotificationChannel, error)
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
	ListNotificationRules(context.Context, string) ([]inspection.NotificationRule, error)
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
	page, pageSize, paged, err := optionalInspectionPage(w, r)
	if err != nil {
		return
	}
	var items any
	if paged || strings.TrimSpace(r.URL.Query().Get("q")) != "" {
		result, listErr := h.service.ListTasksPage(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("q"), page, pageSize)
		err = listErr
		if paged {
			items = result
		} else {
			items = result.Items
		}
	} else {
		result, listErr := h.service.ListTasks(r.Context(), r.URL.Query().Get("scope_id"))
		err = listErr
		items = result
	}
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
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
	scopeID := r.URL.Query().Get("scope_id")
	_, hasLimit := r.URL.Query()["limit"]
	_, hasWindowStart := r.URL.Query()["before_window_start"]
	_, hasID := r.URL.Query()["before_id"]
	if !hasLimit && !hasWindowStart && !hasID {
		items, err := h.service.ListRuns(r.Context(), scopeID, 0)
		if err != nil {
			writeInspectionError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, items)
		return
	}
	limit, err := parseEventPageInt(r, "limit", 50, 200)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "limit must be between 1 and 200")
		return
	}
	cursor, err := parseInspectionRunCursor(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "run cursor is invalid")
		return
	}
	var items []inspection.Run
	var more bool
	if taskID := r.URL.Query().Get("task_id"); taskID != "" {
		items, more, err = h.service.ListTaskRunsPage(r.Context(), scopeID, taskID, limit, cursor)
	} else {
		items, more, err = h.service.ListRunsPage(r.Context(), scopeID, limit, cursor)
	}
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	page := inspection.RunPage{Items: items, Limit: limit, HasMore: more}
	if more && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCursor = &inspection.RunCursor{WindowStart: last.WindowStart, ID: last.ID}
	}
	writeJSON(w, http.StatusOK, page)
}
func (h inspectionHandler) listEvents(w http.ResponseWriter, r *http.Request) {
	limit, err := parseEventPageInt(r, "limit", 50, 200)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "limit must be between 1 and 200")
		return
	}
	cursor, err := parseInspectionEventCursor(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "event cursor is invalid")
		return
	}
	items, more, err := h.service.ListEventsPage(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("level"), limit, cursor)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	page := inspection.EventPage{Items: items, Limit: limit, HasMore: more}
	if more && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCursor = &inspection.Cursor{CreatedAt: last.CreatedAt, ID: last.ID}
	}
	writeJSON(w, http.StatusOK, page)
}

func parseInspectionEventCursor(r *http.Request) (*inspection.Cursor, error) {
	createdAt := r.URL.Query().Get("before_created_at")
	id := strings.TrimSpace(r.URL.Query().Get("before_id"))
	if createdAt == "" && id == "" {
		return nil, nil
	}
	if createdAt == "" || id == "" {
		return nil, errors.New("incomplete cursor")
	}
	parsed, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return nil, err
	}
	return &inspection.Cursor{CreatedAt: parsed, ID: id}, nil
}

func parseInspectionRunCursor(r *http.Request) (*inspection.RunCursor, error) {
	windowStart := r.URL.Query().Get("before_window_start")
	id := strings.TrimSpace(r.URL.Query().Get("before_id"))
	if windowStart == "" && id == "" {
		return nil, nil
	}
	if windowStart == "" || id == "" {
		return nil, errors.New("incomplete cursor")
	}
	parsed, err := time.Parse(time.RFC3339Nano, windowStart)
	if err != nil {
		return nil, err
	}
	return &inspection.RunCursor{WindowStart: parsed, ID: id}, nil
}

func parseEventPageInt(r *http.Request, key string, fallback, maximum int) (int, error) {
	value := r.URL.Query().Get(key)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 || parsed > maximum {
		return 0, errors.New("invalid pagination value")
	}
	if key == "limit" && parsed == 0 {
		return 0, errors.New("invalid pagination value")
	}
	return parsed, nil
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
	page, pageSize, paged, err := optionalInspectionPage(w, r)
	if err != nil {
		return
	}
	var items any
	if paged || strings.TrimSpace(r.URL.Query().Get("q")) != "" {
		result, listErr := h.service.ListChannelsPage(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("q"), page, pageSize)
		err = listErr
		if paged {
			items = result
		} else {
			items = result.Items
		}
	} else {
		result, listErr := h.service.ListChannels(r.Context(), r.URL.Query().Get("scope_id"))
		err = listErr
		items = result
	}
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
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
	page, pageSize, paged, err := optionalInspectionPage(w, r)
	if err != nil {
		return
	}
	service := h.service.(notificationAdminService)
	var items any
	if paged || strings.TrimSpace(r.URL.Query().Get("q")) != "" {
		result, listErr := service.ListNotificationRulesPage(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("q"), page, pageSize)
		err = listErr
		if paged {
			items = result
		} else {
			items = result.Items
		}
	} else {
		result, listErr := service.ListNotificationRules(r.Context(), r.URL.Query().Get("scope_id"))
		err = listErr
		items = result
	}
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func optionalInspectionPage(w http.ResponseWriter, r *http.Request) (int, int, bool, error) {
	query := r.URL.Query()
	_, hasPage := query["page"]
	_, hasPageSize := query["page_size"]
	if !hasPage && !hasPageSize {
		return 0, 0, false, nil
	}
	if !hasPage || !hasPageSize {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "page and page_size must be provided together")
		return 0, 0, true, errors.New("incomplete pagination")
	}
	page, err := parseOptionalPositiveInt(query.Get("page"))
	if err != nil || page == 0 {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "page must be a positive integer")
		return 0, 0, true, errors.New("invalid page")
	}
	pageSize, err := parseOptionalPositiveInt(query.Get("page_size"))
	if err != nil || pageSize == 0 || pageSize > 200 {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "page_size must be between 1 and 200")
		return 0, 0, true, errors.New("invalid page_size")
	}
	return page, pageSize, true, nil
}

func (h inspectionHandler) listNotificationRecords(w http.ResponseWriter, r *http.Request) {
	scopeID, ruleID := r.URL.Query().Get("scope_id"), chi.URLParam(r, "ruleID")
	_, hasLimit := r.URL.Query()["limit"]
	_, hasCreated := r.URL.Query()["before_created_at"]
	_, hasID := r.URL.Query()["before_id"]
	if !hasLimit && !hasCreated && !hasID {
		items, err := h.service.(notificationAdminService).ListNotificationRecords(r.Context(), scopeID, ruleID)
		if err != nil {
			writeInspectionError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, items)
		return
	}
	limit, err := parseEventPageInt(r, "limit", 50, 200)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "limit must be between 1 and 200")
		return
	}
	cursor, err := parseInspectionEventCursor(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "notification cursor is invalid")
		return
	}
	var items []inspection.NotificationRecord
	var more bool
	items, more, err = h.service.(notificationAdminService).ListNotificationRecordsPage(r.Context(), scopeID, ruleID, limit, cursor)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	page := inspection.NotificationRecordPage{Items: items, Limit: limit, HasMore: more}
	if more && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCursor = &inspection.Cursor{CreatedAt: last.CreatedAt, ID: last.ID}
	}
	writeJSON(w, http.StatusOK, page)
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
