package httpapi

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"opsseek/backend/audit"
	"opsseek/backend/inspection"
	"opsseek/backend/pagination"
)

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
	item, err := h.service.CreateConfiguredChannel(r.Context(), inspection.NotificationChannel{ScopeID: body.ScopeID, Name: body.Name, Kind: body.Kind, Status: body.Status, RateLimitPerMinute: body.RateLimitPerMinute}, body.Config)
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
	item, err := h.service.CreateNotificationRule(r.Context(), inspection.NotificationRule{ScopeID: body.ScopeID, Name: body.Name, Status: body.Status, Conditions: body.Conditions, ConditionMatch: body.ConditionMatch, ActiveDays: body.ActiveDays, ActiveDates: body.ActiveDates, ActiveStart: body.ActiveStart, ActiveEnd: body.ActiveEnd, Priority: body.Priority, SubjectTemplate: body.SubjectTemplate, BodyTemplate: body.BodyTemplate, ChannelIDs: body.ChannelIDs, ChannelTemplates: body.ChannelTemplates})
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
