package inspection

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/pagination"
)

// Never derive a recipient from a webhook URL, token or device key.
func maskedTargets(kind string, config map[string]string) []string {
	values := splitReceivers(config[recipientKey(kind)])
	masked := []string{}
	for _, v := range values {
		text := strings.TrimSpace(v)
		if text == "" {
			continue
		}
		runes := []rune(text)
		switch {
		case strings.Contains(text, "@"):
			_, domain, _ := strings.Cut(text, "@")
			masked = append(masked, string(runes[0])+"***@"+domain)
		case len(runes) > 5:
			masked = append(masked, string(runes[:2])+"***"+string(runes[len(runes)-2:]))
		default:
			masked = append(masked, "***")
		}
	}
	return masked
}

func deliveryError(err error) string {
	if err == nil {
		return ""
	}
	var webhook *WebhookError
	switch {
	case errors.As(err, &webhook):
		return fmt.Sprintf("通道返回 HTTP %d", webhook.Status)
	case errors.Is(err, context.DeadlineExceeded):
		return "发送超时"
	case errors.Is(err, context.Canceled):
		return "发送被取消"
	case errors.Is(err, errChannelChanged):
		return errChannelChanged.Error()
	case errors.Is(err, ErrNotFound):
		return "通知通道不可用"
	default:
		return "发送失败，请检查通道配置与连接。"
	}
}

type DeliveryAttempt struct {
	Number      int        `json:"number"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	ChannelName string     `json:"channel_name,omitempty"`
	ChannelKind string     `json:"channel_kind,omitempty"`
	Targets     []string   `json:"targets,omitempty"`
	Error       string     `json:"error,omitempty"`
}
type EventDelivery struct {
	ConfigVersion  int `json:"config_version"`
	TargetPosition int `json:"target_position"`
	Interruptions  int `json:"interruptions"`
	NotificationRecord
	RuleID      string            `json:"rule_id"`
	RuleName    string            `json:"rule_name"`
	Conditions  []RuleCondition   `json:"conditions"`
	ChannelKind string            `json:"channel_kind"`
	Attempts    []DeliveryAttempt `json:"attempts"`
}
type EventNotifications struct {
	CanRedispatch bool            `json:"can_redispatch,omitempty"`
	Status        string          `json:"notification_status"`
	SkipReason    string          `json:"skip_reason"`
	Total         int             `json:"total"`
	Failed        int             `json:"failed"`
	Items         []EventDelivery `json:"items"`
}

func (s *Service) EventNotifications(ctx context.Context, scope, id string, page, size int) (EventNotifications, error) {
	primary, ok := authorization.ScopeFilterFromContext(ctx)
	if !ok || primary.Permission != authorization.InspectionManage || !primary.Allows(scope) || !hasNotificationGrant(ctx, authorization.NotificationDeliveryRead, scope) {
		return EventNotifications{}, authorization.ErrForbidden
	}
	if id == "" || page < 1 || size < 1 || size > pagination.MaxLimit {
		return EventNotifications{}, invalid("无效的通知记录查询")
	}
	allowed := []string{}
	for _, id := range primary.ScopeIDs {
		if hasNotificationGrant(ctx, authorization.NotificationDeliveryRead, id) {
			allowed = append(allowed, id)
		}
	}
	primary.ScopeIDs = allowed
	return s.store.EventNotifications(authorization.WithScopeFilter(ctx, primary), scope, id, page, size)
}

func (s *store) EventNotifications(ctx context.Context, scope, id string, page, size int) (EventNotifications, error) {
	var result EventNotifications
	cte, allowed := visibleInspectionScopes(ctx, 2)
	var eventScope string
	err := s.pool.QueryRow(ctx, cte+`SELECT e.notification_status,r.notification_dispatch_failed,r.scope_id,CASE WHEN r.trigger='manual' THEN '手动巡检不执行通知投递。' ELSE r.notification_skip_reason END,
 (SELECT count(*) FROM inspection_run_notifications WHERE run_id=r.id),
 (SELECT count(*) FROM inspection_run_notifications WHERE run_id=r.id AND status IN ('failed','skipped'))
 FROM inspection_runs r JOIN inspection_events e ON e.id=r.id WHERE r.id=$3 AND r.scope_id IN (SELECT id FROM visible_scopes)
 AND r.status='succeeded' AND r.trigger IN ('manual','schedule')`, scope, allowed, id).Scan(&result.Status, &result.CanRedispatch, &eventScope, &result.SkipReason, &result.Total, &result.Failed)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrNotFound
	}
	if err != nil {
		return result, mapError(err)
	}
	result.CanRedispatch = result.CanRedispatch && result.Total == 0 && hasNotificationGrant(ctx, authorization.NotificationRetry, eventScope)
	result.Items = []EventDelivery{}
	if result.Total == 0 {
		return result, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT id,scope_id,coalesce(rule_id,''),rule_name,rule_conditions,channel_id,channel_name,channel_kind,status,config_version,target_position,interruptions,error_message,created_at,completed_at,delivery_attempts
 FROM inspection_run_notifications WHERE run_id=$1 ORDER BY created_at DESC,id DESC LIMIT $2 OFFSET $3`, id, size, (page-1)*size)
	if err != nil {
		return result, mapError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var d EventDelivery
		d.RunID = id
		if err = rows.Scan(&d.ID, &d.ScopeID, &d.RuleID, &d.RuleName, &d.Conditions, &d.ChannelID, &d.ChannelName, &d.ChannelKind, &d.Status, &d.ConfigVersion, &d.TargetPosition, &d.Interruptions, &d.ErrorMessage, &d.CreatedAt, &d.CompletedAt, &d.Attempts); err != nil {
			return result, err
		}
		result.Items = append(result.Items, d)
	}
	return result, rows.Err()
}

func (s *notificationService) RedispatchNotification(ctx context.Context, scope, id string) error {
	if validateNotificationScope(ctx, scope, authorization.InspectionManage) != nil ||
		!hasNotificationGrant(ctx, authorization.NotificationDeliveryRead, scope) ||
		!hasNotificationGrant(ctx, authorization.NotificationRetry, scope) {
		return authorization.ErrForbidden
	}
	if id == "" {
		return invalid("无效的巡检事件")
	}
	return s.store.RedispatchNotification(ctx, scope, id)
}
