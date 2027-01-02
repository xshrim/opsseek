package inspection

import (
	"context"

	"opsseek/backend/authorization"
)

type NotificationSummary struct {
	Channels        int64            `json:"channels"`
	ActiveChannels  int64            `json:"active_channels"`
	TestedChannels  int64            `json:"tested_channels"`
	HealthyChannels int64            `json:"healthy_channels"`
	Rules           int64            `json:"rules"`
	ActiveRules     int64            `json:"active_rules"`
	Deliveries      *DeliverySummary `json:"deliveries"`
}

// DeliverySummary counts final outcomes in the last 24 hours, once per
// delivery regardless of how many attempts the worker made.
type DeliverySummary struct {
	Completed int64 `json:"completed"`
	Succeeded int64 `json:"succeeded"`
}

func (s *notificationService) NotificationSummary(ctx context.Context, scopeID string) (NotificationSummary, error) {
	if err := validateNotificationScope(ctx, scopeID, authorization.NotificationRead); err != nil {
		return NotificationSummary{}, err
	}
	return s.store.NotificationSummary(ctx, scopeID)
}

func (s *store) NotificationSummary(ctx context.Context, scopeID string) (NotificationSummary, error) {
	cte, allowed := visibleNotificationScopes(ctx)
	delivery, _ := authorization.CapabilityFilterFromContext(ctx, authorization.NotificationDeliveryRead)
	// Settings follow list visibility, including inherited entries. Delivery
	// outcomes belong to the event's scope, never the channel or rule owner.
	query := cte + `, delivery_scopes AS (
		SELECT id FROM visible_scopes WHERE id=ANY($3::text[])
	), channels AS (
		SELECT count(*) AS total, count(*) FILTER (WHERE status='active') AS active,
			count(*) FILTER (WHERE status='active' AND last_connection_test->>'status' IN ('succeeded','failed')) AS tested,
			count(*) FILTER (WHERE status='active' AND last_connection_test->>'status'='succeeded') AS healthy
		FROM notification_channels WHERE deleted_at IS NULL AND scope_id IN (SELECT id FROM notification_scopes)
	), rules AS (
		SELECT count(*) AS total, count(*) FILTER (WHERE status='active') AS active
		FROM inspection_notification_rules WHERE deleted_at IS NULL AND scope_id IN (SELECT id FROM notification_scopes)
	), deliveries AS (
		SELECT count(*) AS completed, count(*) FILTER (WHERE status='succeeded') AS succeeded
		FROM inspection_run_notifications WHERE scope_id IN (SELECT id FROM delivery_scopes)
			AND status IN ('succeeded','failed') AND completed_at >= now()-interval '24 hours' AND completed_at <= now()
	)
	SELECT channels.total,channels.active,channels.tested,channels.healthy,rules.total,rules.active,
		EXISTS (SELECT 1 FROM delivery_scopes),deliveries.completed,deliveries.succeeded
	FROM channels CROSS JOIN rules CROSS JOIN deliveries`
	var summary NotificationSummary
	var outcomes DeliverySummary
	var readable bool
	err := s.pool.QueryRow(ctx, query, scopeID, allowed, delivery.ScopeIDs).Scan(
		&summary.Channels, &summary.ActiveChannels, &summary.TestedChannels, &summary.HealthyChannels,
		&summary.Rules, &summary.ActiveRules, &readable, &outcomes.Completed, &outcomes.Succeeded)
	if err != nil {
		return NotificationSummary{}, mapError(err)
	}
	if readable {
		summary.Deliveries = &outcomes
	}
	return summary, nil
}
