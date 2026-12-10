package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/authorization"
)

type EventStore interface {
	AppendEvent(context.Context, Event) error
	ListEvents(context.Context, string, int64, int) ([]Event, error)
}

// ExecutionAccessStore keeps the owner and scope of an execution separate
// from its append-only event stream so reads and cancellation can be checked
// before exposing or changing execution state.
type ExecutionAccessStore interface {
	EnsureExecution(context.Context, Request) error
	CanAccessExecution(context.Context, string, authorization.ScopeFilter) (bool, error)
}

type ExecutionCancellationStore interface {
	RequestExecutionCancel(context.Context, string) error
	ExecutionCancelRequested(context.Context, string) (bool, error)
}

type ToolCallRecord struct {
	ExecutionID string         `json:"execution_id"`
	ScopeID     string         `json:"-"`
	ActorID     string         `json:"-"`
	Sequence    int            `json:"sequence"`
	ProviderID  string         `json:"provider_id,omitempty"`
	ModelName   string         `json:"model_name,omitempty"`
	ResourceID  string         `json:"resource_id,omitempty"`
	ToolName    string         `json:"tool_name"`
	Arguments   map[string]any `json:"arguments,omitempty"`
	Output      any            `json:"output,omitempty"`
	Status      Status         `json:"status"`
	ErrorCode   string         `json:"error_code,omitempty"`
	Error       string         `json:"error,omitempty"`
	StartedAt   time.Time      `json:"started_at,omitempty"`
	CompletedAt time.Time      `json:"completed_at,omitempty"`
	DurationMS  int64          `json:"duration_ms,omitempty"`
}

type ToolCallStore interface {
	RecordToolCall(context.Context, ToolCallRecord) error
	ListToolCalls(context.Context, string, int) ([]ToolCallRecord, error)
}

type PostgresStore struct{ pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

func (s *PostgresStore) EnsureExecution(ctx context.Context, request Request) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("Engine execution store is unavailable")
	}
	tag, err := s.pool.Exec(ctx, `INSERT INTO engine_executions (execution_id, scope_id, actor_id, purpose, status)
		VALUES ($1, $2, $3, $4, 'running') ON CONFLICT (execution_id) DO NOTHING`, request.ExecutionID, request.ScopeID, request.ActorID, request.Purpose)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	var scopeID, actorID string
	if err := s.pool.QueryRow(ctx, `SELECT scope_id, actor_id FROM engine_executions WHERE execution_id=$1`, request.ExecutionID).Scan(&scopeID, &actorID); err != nil {
		return err
	}
	if scopeID != request.ScopeID || actorID != request.ActorID {
		return fmt.Errorf("execution ID is already owned by another request")
	}
	return fmt.Errorf("execution ID has already been used")
}

func (s *PostgresStore) CanAccessExecution(ctx context.Context, executionID string, filter authorization.ScopeFilter) (bool, error) {
	if s == nil || s.pool == nil || len(filter.ScopeIDs) == 0 {
		return false, nil
	}
	var scopeID string
	err := s.pool.QueryRow(ctx, `SELECT scope_id FROM engine_executions WHERE execution_id=$1`, executionID).Scan(&scopeID)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return filter.Allows(scopeID), nil
}

func (s *PostgresStore) RequestExecutionCancel(ctx context.Context, executionID string) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("Engine execution store is unavailable")
	}
	tag, err := s.pool.Exec(ctx, `UPDATE engine_executions SET cancel_requested=true, updated_at=now() WHERE execution_id=$1 AND status='running'`, executionID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("execution %q is not running", executionID)
	}
	return nil
}

func (s *PostgresStore) ExecutionCancelRequested(ctx context.Context, executionID string) (bool, error) {
	if s == nil || s.pool == nil {
		return false, fmt.Errorf("Engine execution store is unavailable")
	}
	var requested bool
	err := s.pool.QueryRow(ctx, `SELECT cancel_requested FROM engine_executions WHERE execution_id=$1 AND status='running'`, executionID).Scan(&requested)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return requested, err
}

func (s *PostgresStore) AppendEvent(ctx context.Context, event Event) error {
	if s == nil || s.pool == nil || strings.TrimSpace(event.ExecutionID) == "" {
		return fmt.Errorf("Engine event store is unavailable")
	}
	payload, err := json.Marshal(event.Payload)
	if err != nil {
		return fmt.Errorf("encode Engine event payload: %w", err)
	}
	executionStatus := event.Status
	if executionStatus == "" {
		executionStatus = StatusRunning
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	// Workflow adapters emit events directly, so register their execution before
	// the first event as well as normal Runtime.Execute calls.
	_, err = tx.Exec(ctx, `INSERT INTO engine_executions (execution_id, scope_id, actor_id, purpose, status)
		VALUES ($1, $2, $3, 'event', $4) ON CONFLICT (execution_id) DO NOTHING`, event.ExecutionID, event.ScopeID, event.ActorID, executionStatus)
	if err != nil {
		return err
	}
	var ownerScope, ownerActor string
	if err = tx.QueryRow(ctx, `SELECT scope_id, actor_id FROM engine_executions WHERE execution_id=$1 FOR UPDATE`, event.ExecutionID).Scan(&ownerScope, &ownerActor); err != nil {
		return err
	}
	if (event.ScopeID != "" && ownerScope != "" && event.ScopeID != ownerScope) ||
		(event.ActorID != "" && ownerActor != "" && event.ActorID != ownerActor) {
		return fmt.Errorf("execution event owner does not match execution")
	}
	if err = recordCapabilityUse(ctx, tx, event); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE engine_executions SET status=$2, updated_at=$3 WHERE execution_id=$1`, event.ExecutionID, executionStatus, event.Timestamp)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO engine_execution_events (execution_id, scope_id, actor_id, sequence, type, status, occurred_at, payload)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (execution_id, sequence) DO UPDATE SET type = EXCLUDED.type, status = EXCLUDED.status, occurred_at = EXCLUDED.occurred_at, payload = EXCLUDED.payload`,
		event.ExecutionID, event.ScopeID, event.ActorID, event.Sequence, event.Type, event.Status, event.Timestamp, payload)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) ListEvents(ctx context.Context, executionID string, after int64, limit int) ([]Event, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("Engine event store is unavailable")
	}
	if limit < 1 || limit > 500 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `SELECT execution_id, sequence, type, status, occurred_at, payload FROM engine_execution_events WHERE execution_id = $1 AND sequence > $2 ORDER BY sequence LIMIT $3`, executionID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Event, 0)
	for rows.Next() {
		var item Event
		var payload []byte
		if err := rows.Scan(&item.ExecutionID, &item.Sequence, &item.Type, &item.Status, &item.Timestamp, &payload); err != nil {
			return nil, err
		}
		if len(payload) > 0 && string(payload) != "null" {
			if err := json.Unmarshal(payload, &item.Payload); err != nil {
				return nil, err
			}
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *PostgresStore) RecordToolCall(ctx context.Context, record ToolCallRecord) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("Engine tool call store is unavailable")
	}
	args, err := json.Marshal(redactValue(record.Arguments))
	if err != nil {
		return err
	}
	output, err := json.Marshal(redactValue(record.Output))
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO engine_execution_tool_calls (execution_id, scope_id, actor_id, sequence, provider_id, model_name, resource_id, tool_name, arguments, output, status, error_code, error_message, started_at, completed_at, duration_ms)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), NULLIF($7, '')::text, $8, $9, $10, $11, NULLIF($12, ''), NULLIF($13, ''), COALESCE(NULLIF($14, '')::timestamptz, now()), NULLIF($15, '')::timestamptz, $16)
		ON CONFLICT (execution_id, sequence) DO UPDATE SET provider_id = EXCLUDED.provider_id, model_name = EXCLUDED.model_name, resource_id = EXCLUDED.resource_id, arguments = EXCLUDED.arguments, output = EXCLUDED.output, status = EXCLUDED.status, error_code = EXCLUDED.error_code, error_message = EXCLUDED.error_message, started_at = EXCLUDED.started_at, completed_at = EXCLUDED.completed_at, duration_ms = EXCLUDED.duration_ms`,
		record.ExecutionID, record.ScopeID, record.ActorID, record.Sequence, record.ProviderID, record.ModelName, record.ResourceID, record.ToolName, args, output, record.Status, record.ErrorCode, record.Error, nullableTime(record.StartedAt), nullableTime(record.CompletedAt), record.DurationMS)
	return err
}

func (s *PostgresStore) ListToolCalls(ctx context.Context, executionID string, limit int) ([]ToolCallRecord, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("Engine tool call store is unavailable")
	}
	if limit < 1 || limit > 500 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `SELECT execution_id, sequence, COALESCE(provider_id::text, ''), COALESCE(model_name, ''), COALESCE(resource_id::text, ''), tool_name, arguments, output, status, COALESCE(error_code, ''), COALESCE(error_message, ''), started_at, completed_at, duration_ms FROM engine_execution_tool_calls WHERE execution_id = $1 ORDER BY sequence LIMIT $2`, executionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ToolCallRecord, 0)
	for rows.Next() {
		var item ToolCallRecord
		var arguments, output []byte
		if err := rows.Scan(&item.ExecutionID, &item.Sequence, &item.ProviderID, &item.ModelName, &item.ResourceID, &item.ToolName, &arguments, &output, &item.Status, &item.ErrorCode, &item.Error, &item.StartedAt, &item.CompletedAt, &item.DurationMS); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(arguments, &item.Arguments)
		if len(output) > 0 && string(output) != "null" {
			_ = json.Unmarshal(output, &item.Output)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func nullableTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func redactValue(value any) any {
	switch item := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(item))
		for key, nested := range item {
			if sensitiveValueKey(key) {
				result[key] = "[REDACTED]"
				continue
			}
			result[key] = redactValue(nested)
		}
		return result
	case []any:
		result := make([]any, len(item))
		for index, nested := range item {
			result[index] = redactValue(nested)
		}
		return result
	default:
		// Tool adapters commonly return typed structs, slices or maps rather
		// than map[string]any. Normalize those JSON-shaped values before the
		// recursive key pass so audit payloads receive the same protection as
		// model observations and UI events.
		rv := reflect.ValueOf(value)
		if !rv.IsValid() {
			return nil
		}
		switch rv.Kind() {
		case reflect.Pointer, reflect.Interface, reflect.Struct, reflect.Array, reflect.Slice, reflect.Map:
			encoded, err := json.Marshal(value)
			if err != nil {
				return "[UNSERIALIZABLE]"
			}
			var normalized any
			if err := json.Unmarshal(encoded, &normalized); err != nil {
				return "[UNSERIALIZABLE]"
			}
			return redactValue(normalized)
		default:
			return value
		}
	}
}

func sensitiveValueKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	normalizedKey := strings.NewReplacer("_", "", "-", "", " ", "").Replace(lower)
	return strings.Contains(lower, "token") ||
		strings.Contains(lower, "secret") ||
		strings.Contains(lower, "password") ||
		strings.Contains(lower, "credential") ||
		strings.Contains(lower, "authorization") ||
		strings.Contains(normalizedKey, "apikey") ||
		strings.Contains(normalizedKey, "privatekey") ||
		strings.Contains(normalizedKey, "accesskey") ||
		strings.Contains(normalizedKey, "clientsecret") ||
		lower == "key"
}

var _ EventStore = (*PostgresStore)(nil)
var _ ToolCallStore = (*PostgresStore)(nil)
