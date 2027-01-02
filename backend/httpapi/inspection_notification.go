package httpapi

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/inspection"
	"opsseek/backend/pagination"
)

type notificationAdminService interface {
	NotificationSummary(context.Context, string) (inspection.NotificationSummary, error)
	RetryNotification(context.Context, string, string, int) error
	RedispatchNotification(context.Context, string, string) error
	ListNotificationProviders(context.Context, string) ([]inspection.NotificationProvider, error)
	CreateConfiguredChannel(context.Context, inspection.NotificationChannel, map[string]string) (inspection.NotificationChannel, error)
	UpdateConfiguredChannel(context.Context, string, inspection.NotificationChannelPatch) (inspection.NotificationChannel, error)
	DeleteConfiguredChannel(context.Context, string, string) error
	TestChannelDraft(context.Context, inspection.NotificationChannelDraft) error
	TestConfiguredChannel(context.Context, string, string) error
	CreateNotificationRule(context.Context, inspection.NotificationRule) (inspection.NotificationRule, error)
	UpdateNotificationRule(context.Context, string, inspection.NotificationRulePatch) (inspection.NotificationRule, error)
	ListNotificationRulesPage(context.Context, string, string, int, int) (inspection.Page[inspection.NotificationRule], error)

	ListNotificationRecordsPage(context.Context, string, string, int, *pagination.Position) ([]inspection.NotificationRecord, bool, error)
	DeleteNotificationRule(context.Context, string, string) error
}

type channelRequest struct {
	RateLimitPerMinute *int              `json:"rate_limit_per_minute"`
	ScopeID            string            `json:"scope_id"`
	Name               string            `json:"name"`
	Kind               string            `json:"kind"`
	Config             map[string]string `json:"config"`
	Status             string            `json:"status"`
	Labels             map[string]string `json:"labels"`
}
type notificationRuleRequest struct {
	ValidFrom         string                             `json:"valid_from"`
	ValidUntil        string                             `json:"valid_until"`
	Labels            map[string]string                  `json:"labels"`
	ActiveDayNumbers  []int                              `json:"active_day_numbers"`
	ExceptionSchedule inspection.NotificationSchedule    `json:"exception_schedule"`
	ScopeID           string                             `json:"scope_id"`
	Name              string                             `json:"name"`
	Status            string                             `json:"status"`
	Conditions        []inspection.RuleCondition         `json:"conditions"`
	ActiveDays        []string                           `json:"active_days"`
	ActiveDates       []string                           `json:"active_dates"`
	ActiveRanges      []inspection.NotificationTimeRange `json:"active_ranges"`

	Targets []inspection.NotificationTarget `json:"targets"`
}

func (h inspectionHandler) notificationSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := h.service.NotificationSummary(r.Context(), r.URL.Query().Get("scope_id"))
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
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
	items, err := h.service.ListNotificationProviders(r.Context(), r.URL.Query().Get("scope_id"))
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
	limit := inspection.DefaultChannelRateLimit
	if body.RateLimitPerMinute != nil {
		limit = *body.RateLimitPerMinute
		if limit <= 0 {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "每分钟上限必须为正整数")
			return
		}
	}
	item, err := h.service.CreateConfiguredChannel(r.Context(), inspection.NotificationChannel{RateLimitPerMinute: limit, ScopeID: body.ScopeID, Name: body.Name, Kind: body.Kind, Status: body.Status, Labels: body.Labels}, body.Config)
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
	item, err := h.service.UpdateConfiguredChannel(r.Context(), chi.URLParam(r, "channelID"), body)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	h.recordNotificationAudit(r, "notification.channel.update", "notification_channel", item.ID, item.ScopeID)
	writeJSON(w, http.StatusOK, item)
}

func (h inspectionHandler) deleteConfiguredChannel(w http.ResponseWriter, r *http.Request) {
	scopeID, id := r.URL.Query().Get("scope_id"), chi.URLParam(r, "channelID")
	if err := h.service.DeleteConfiguredChannel(r.Context(), scopeID, id); err != nil {
		writeInspectionError(w, r, err)
		return
	}
	h.recordNotificationAudit(r, "notification.channel.delete", "notification_channel", id, scopeID)
	w.WriteHeader(http.StatusNoContent)
}

func (h inspectionHandler) testChannelDraft(w http.ResponseWriter, r *http.Request) {
	var body inspection.NotificationChannelDraft
	if !decodeRequest(w, r, &body) {
		return
	}
	if err := h.service.TestChannelDraft(r.Context(), body); err != nil {
		writeInspectionError(w, r, err)
		return
	}
	if body.ChannelID != "" {
		h.recordNotificationAudit(r, "notification.channel.test_draft", "notification_channel", body.ChannelID, body.ScopeID)
	} else {
		h.recordNotificationAudit(r, "notification.channel.test_draft", "notification_provider", body.Kind, body.ScopeID)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

func (h inspectionHandler) testConfiguredChannel(w http.ResponseWriter, r *http.Request) {
	scopeID := r.URL.Query().Get("scope_id")
	if err := h.service.TestConfiguredChannel(r.Context(), scopeID, chi.URLParam(r, "channelID")); err != nil {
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
	items, err := h.service.ListNotificationRulesPage(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("q"), listRequest.Page, listRequest.PageSize)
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
	items, more, err := h.service.ListNotificationRecordsPage(r.Context(), scopeID, ruleID, limit, cursor)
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
	item, err := h.service.CreateNotificationRule(r.Context(), inspection.NotificationRule{
		ScopeID: body.ScopeID, Name: body.Name, Labels: body.Labels, Status: body.Status, Conditions: body.Conditions,
		ValidFrom: body.ValidFrom, ValidUntil: body.ValidUntil,
		ActiveDays: body.ActiveDays, ActiveDates: body.ActiveDates, ActiveDayNumbers: body.ActiveDayNumbers,
		ActiveRanges:      body.ActiveRanges,
		ExceptionSchedule: body.ExceptionSchedule, Targets: body.Targets,
	})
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
	item, err := h.service.UpdateNotificationRule(r.Context(), chi.URLParam(r, "ruleID"), body)
	if err != nil {
		writeInspectionError(w, r, err)
		return
	}
	h.recordNotificationAudit(r, "notification.rule.update", "inspection_notification_rule", item.ID, item.ScopeID)
	writeJSON(w, http.StatusOK, item)
}

func (h inspectionHandler) deleteNotificationRule(w http.ResponseWriter, r *http.Request) {
	scopeID, id := r.URL.Query().Get("scope_id"), chi.URLParam(r, "ruleID")
	if err := h.service.DeleteNotificationRule(r.Context(), scopeID, id); err != nil {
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

// Keep the primary grant intact when a response or write needs multiple permissions.
func (h inspectionHandler) notificationCapabilities(permissions ...authorization.Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			for _, permission := range permissions {
				filter, err := h.authorization.ScopeFilter(ctx, authorization.Subject{UserID: currentUser(r).ID}, permission)
				if err != nil {
					writeInternalError(w, r, "notification permissions", err)
					return
				}
				ctx = authorization.WithCapabilityFilter(ctx, filter)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func (h inspectionHandler) notificationAccess(w http.ResponseWriter, r *http.Request) {
	access := map[authorization.Permission][]string{}
	for _, permission := range []authorization.Permission{
		authorization.NotificationRead, authorization.NotificationChannelManage, authorization.NotificationChannelUse,
		authorization.NotificationRuleManage, authorization.NotificationTest, authorization.NotificationDeliveryRead, authorization.NotificationRetry,
	} {
		f, err := h.authorization.ScopeFilter(r.Context(), authorization.Subject{UserID: currentUser(r).ID}, permission)
		if err != nil {
			writeInternalError(w, r, "notification permissions", err)
			return
		}
		access[permission] = append([]string{}, f.ScopeIDs...)
	}
	writeJSON(w, http.StatusOK, access)
}

func (h inspectionHandler) retryNotification(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ScopeID string `json:"scope_id"`
		Attempt int    `json:"attempt"`
	}
	if !decodeRequest(w, r, &input) {
		return
	}
	id := chi.URLParam(r, "deliveryID")
	if err := h.service.RetryNotification(r.Context(), input.ScopeID, id, input.Attempt); err != nil {
		writeInspectionError(w, r, err)
		return
	}
	h.recordNotificationAudit(r, "notification.delivery.retry", "inspection_run_notification", id, input.ScopeID)
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}

func (h inspectionHandler) redispatchNotification(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ScopeID string `json:"scope_id"`
	}
	if !decodeRequest(w, r, &input) {
		return
	}
	id := chi.URLParam(r, "eventID")
	if err := h.service.RedispatchNotification(r.Context(), input.ScopeID, id); err != nil {
		writeInspectionError(w, r, err)
		return
	}
	h.recordNotificationAudit(r, "notification.dispatch.retry", "inspection_run", id, input.ScopeID)
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}
