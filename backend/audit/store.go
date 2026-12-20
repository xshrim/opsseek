package audit

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/pagination"
)

type store struct {
	pool *pgxpool.Pool
}

var _ Store = (*store)(nil)

func NewStore(pool *pgxpool.Pool) Store {
	return &store{pool: pool}
}

func (s *store) Record(ctx context.Context, event Event) error {
	details, err := json.Marshal(event.Details)
	if err != nil {
		return fmt.Errorf("encode audit details: %w", err)
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO audit_events
			(actor_user_id, action, target_type, target_id, scope_id, result, request_id, client_ip, details, created_at)
		VALUES (NULLIF($1, '')::text, $2, $3, $4, NULLIF($5, '')::text, $6, $7, $8, $9, COALESCE(NULLIF($10::timestamptz, '0001-01-01 00:00:00+00'::timestamptz), now()))`,
		event.ActorUserID, event.Action, event.TargetType, event.TargetID, event.ScopeID,
		event.Result, event.RequestID, event.ClientIP, details, event.CreatedAt)
	if err != nil {
		return fmt.Errorf("record audit event: %w", err)
	}
	return nil
}

func (s *store) List(ctx context.Context, scopeIDs []string, limit int, before *pagination.Position) ([]Event, error) {
	at, id := before.Values()
	rows, err := s.pool.Query(ctx, `SELECT id,COALESCE(actor_user_id::text, ''), action, target_type, target_id,
		       COALESCE(scope_id::text, ''), result, request_id, client_ip, details, created_at
		  FROM audit_events
		 WHERE (scope_id = ANY($1::text[]) OR scope_id IS NULL)
 AND ($2::timestamptz IS NULL OR (created_at,id)<($2,$3))
 ORDER BY created_at DESC,id DESC LIMIT $4`, scopeIDs, at, id, limit)
	if err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}
	defer rows.Close()
	items := make([]Event, 0)
	for rows.Next() {
		var event Event
		var details []byte
		if err := rows.Scan(&event.ID, &event.ActorUserID, &event.Action, &event.TargetType, &event.TargetID, &event.ScopeID, &event.Result, &event.RequestID, &event.ClientIP, &details, &event.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan audit event: %w", err)
		}
		if err := json.Unmarshal(details, &event.Details); err != nil {
			return nil, fmt.Errorf("decode audit event: %w", err)
		}
		items = append(items, event)
	}
	return items, rows.Err()
}
