package process

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/observability"
)

type queueState struct {
	Name          string  `json:"name"`
	Queued        int64   `json:"queued"`
	Leased        int64   `json:"leased"`
	Failed        int64   `json:"failed"`
	OldestSeconds float64 `json:"oldest_seconds"`
}

func recordBackground(ctx context.Context, pool *pgxpool.Pool, loops *background) error {
	for name, state := range loops.snapshot() {
		last := state.LastSuccess.Unix()
		if state.LastSuccess.IsZero() {
			last = 0
		}
		observability.RecordBackground(ctx, name, state.Running, state.Failed, last)
	}
	rows, err := pool.Query(ctx, `SELECT 'inspection', count(*) FILTER (WHERE status='queued'), count(*) FILTER (WHERE status='leased'), count(*) FILTER (WHERE status='failed'), COALESCE(EXTRACT(EPOCH FROM now()-min(available_at) FILTER (WHERE status='queued' AND available_at<=now())),0)::float8 FROM inspection_jobs WHERE status IN ('queued','leased','failed') UNION ALL SELECT 'notification', count(*) FILTER (WHERE status='queued'), count(*) FILTER (WHERE status='leased'), count(*) FILTER (WHERE status='failed'), COALESCE(EXTRACT(EPOCH FROM now()-min(available_at) FILTER (WHERE status='queued' AND available_at<=now())),0)::float8 FROM inspection_run_notifications WHERE status IN ('queued','leased','failed')
 UNION ALL SELECT 'notification-dispatch',count(*),0::bigint,
 (SELECT count(*) FROM inspection_runs WHERE notification_dispatch_failed),
 COALESCE(EXTRACT(EPOCH FROM now()-min(available_at) FILTER (WHERE available_at<=now())),0)::float8
 FROM inspection_notification_outbox`)
	if err != nil {
		return err
	}
	defer rows.Close()
	queues := []queueState{}
	for rows.Next() {
		var state queueState
		if err := rows.Scan(&state.Name, &state.Queued, &state.Leased, &state.Failed, &state.OldestSeconds); err != nil {
			return err
		}
		queues = append(queues, state)
		observability.RecordBackgroundQueue(ctx, state.Name, state.Queued, state.Leased, state.Failed, state.OldestSeconds)
		if state.Name == "notification" {
			observability.RecordNotificationQueue(ctx, state.Queued, state.Leased, state.Failed, time.Duration(state.OldestSeconds*float64(time.Second)))
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	loops.mu.Lock()
	loops.queues = queues
	loops.mu.Unlock()
	return nil
}
