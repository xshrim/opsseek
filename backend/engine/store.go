package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/authorization"
	"opsseek/backend/pagination"
	"opsseek/backend/version"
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
	ListToolCalls(context.Context, string, int, int) ([]ToolCallRecord, error)
}

// EvidenceStore persists and validates evidence against an execution.
type EvidenceStore interface {
	SaveExecutionEvidence(context.Context, string, string, ToolObservation) (string, error)
	ListExecutionEvidence(context.Context, string, string, *pagination.Position, int) ([]StoredEvidence, error)
	CanReadInspectionEvidence(context.Context, string, authorization.ScopeFilter) (bool, error)
}

type StoredEvidence struct {
	CreatedAt       time.Time       `json:"-"`
	ID              string          `json:"id"`
	ExecutionID     string          `json:"execution_id"`
	EvidenceType    string          `json:"evidence_type"`
	Source          string          `json:"source"`
	ResourceID      string          `json:"resource_id,omitempty"`
	ObservationID   string          `json:"observation_id,omitempty"`
	KnowledgeBaseID string          `json:"knowledge_base_id,omitempty"`
	DocumentID      string          `json:"document_id,omitempty"`
	DocumentTitle   string          `json:"document_title,omitempty"`
	ChunkID         string          `json:"chunk_id,omitempty"`
	SourceURI       string          `json:"source_uri,omitempty"`
	PositionStart   int             `json:"position_start,omitempty"`
	PositionEnd     int             `json:"position_end,omitempty"`
	Score           float64         `json:"score,omitempty"`
	Status          Status          `json:"status"`
	CollectedAt     time.Time       `json:"collected_at"`
	Summary         string          `json:"summary"`
	Content         json.RawMessage `json:"content,omitempty"`
	Untrusted       bool            `json:"untrusted"`
	Partial         bool            `json:"partial"`
	CallID          string          `json:"call_id,omitempty"`
	CallSequence    int             `json:"call_sequence,omitempty"`
	ErrorCode       string          `json:"error_code,omitempty"`
}

type PostgresStore struct{ pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

func (s *PostgresStore) SaveExecutionEvidence(ctx context.Context, executionID, scopeID string, observation ToolObservation) (string, error) {
	if s == nil || s.pool == nil || strings.TrimSpace(executionID) == "" || strings.TrimSpace(scopeID) == "" {
		return "", fmt.Errorf("Engine evidence store is unavailable")
	}
	payload, err := json.Marshal(scrubObservationText(redactValue(observation.Result.Output)))
	if err != nil {
		return "", fmt.Errorf("encode Engine evidence: %w", err)
	}
	summary := safeProgressText(fmt.Sprint(summarizeObservation(observation.Result.Output)), 800)
	var id string
	err = s.pool.QueryRow(ctx, `INSERT INTO engine_execution_evidence (execution_id,scope_id,evidence_type,source,resource_id,observation_id,knowledge_base_id,document_id,document_title,chunk_id,source_uri,position_start,position_end,score,status,collected_at,summary,content,untrusted,partial,call_id,call_sequence,error_code)
		SELECT e.execution_id,e.scope_id,$3,$4,NULLIF($5,''),NULLIF($6,''),NULLIF($7,''),NULLIF($8,''),$9,NULLIF($10,''),NULLIF($11,''),$12,$13,$14,$15,$16,$17,$18::jsonb,true,$19,$20,$21,$22
		FROM engine_executions e WHERE e.execution_id=$1 AND e.scope_id=$2
		RETURNING id`, executionID, scopeID, observation.Type, observation.ToolName, observation.ResourceID, observation.ObservationID, observation.KnowledgeBaseID, observation.DocumentID, observation.DocumentTitle, observation.ChunkID, observation.SourceURI, observation.PositionStart, observation.PositionEnd, observation.Score, observation.Status, observation.CollectedAt, summary, payload, observation.Result.Truncated, observation.CallID, observation.CallSequence, observation.ErrorCode).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("persist Engine evidence: %w", err)
	}
	return id, nil
}

func (s *PostgresStore) ListExecutionEvidence(ctx context.Context, executionID, evidenceID string, after *pagination.Position, limit int) ([]StoredEvidence, error) {
	if s == nil || s.pool == nil || strings.TrimSpace(executionID) == "" {
		return nil, fmt.Errorf("Engine evidence store is unavailable")
	}
	filter, authorized := authorization.ResourceReadFilterFromContext(ctx)
	if !authorized {
		return nil, authorization.ErrForbidden
	}
	at, id := after.Values()
	rows, err := s.pool.Query(ctx, `SELECT evidence.id,evidence.execution_id,evidence.evidence_type,evidence.source,
		COALESCE(evidence.resource_id,''),COALESCE(evidence.observation_id,''),COALESCE(evidence.knowledge_base_id,''),
		COALESCE(evidence.document_id,''),COALESCE(evidence.document_title,''),COALESCE(evidence.chunk_id,''),COALESCE(evidence.source_uri,''),
		COALESCE(evidence.position_start,0),COALESCE(evidence.position_end,0),COALESCE(evidence.score,0),
		evidence.status,evidence.collected_at,evidence.summary,CASE WHEN $2<>'' THEN evidence.content ELSE NULL END,
		evidence.untrusted,evidence.partial,evidence.call_id,evidence.call_sequence,evidence.error_code,evidence.created_at
		FROM engine_execution_evidence evidence
		LEFT JOIN resources source ON source.id=COALESCE(evidence.knowledge_base_id,evidence.resource_id) AND source.deleted_at IS NULL
		WHERE evidence.execution_id=$1 AND ($2='' OR evidence.id=$2)
		  AND (COALESCE(evidence.knowledge_base_id,evidence.resource_id) IS NULL OR source.scope_id=ANY($3::text[]) OR source.id=ANY($4::text[]))
		AND ($6::timestamptz IS NULL OR (evidence.created_at,evidence.id)>($6,$7)) ORDER BY evidence.created_at,evidence.id LIMIT $5`, executionID, evidenceID, filter.ScopeIDs, filter.ResourceIDs, limit, at, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]StoredEvidence, 0)
	for rows.Next() {
		var item StoredEvidence
		if err := rows.Scan(&item.ID, &item.ExecutionID, &item.EvidenceType, &item.Source, &item.ResourceID, &item.ObservationID, &item.KnowledgeBaseID, &item.DocumentID, &item.DocumentTitle, &item.ChunkID, &item.SourceURI, &item.PositionStart, &item.PositionEnd, &item.Score, &item.Status, &item.CollectedAt, &item.Summary, &item.Content, &item.Untrusted, &item.Partial, &item.CallID, &item.CallSequence, &item.ErrorCode, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *PostgresStore) CanReadInspectionEvidence(ctx context.Context, executionID string, filter authorization.ScopeFilter) (bool, error) {
	var scope string
	err := s.pool.QueryRow(ctx, `SELECT scope_id FROM engine_executions WHERE execution_id=$1 AND purpose='inspection'`, executionID).Scan(&scope)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil && filter.Allows(scope), err
}

func (s *PostgresStore) EnsureExecution(ctx context.Context, request Request) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("Engine execution store is unavailable")
	}
	tag, err := s.pool.Exec(ctx, `WITH RECURSIVE chain AS (
 SELECT id,parent_scope_id,0 AS depth FROM scopes WHERE id=$2 AND deleted_at IS NULL
 UNION ALL SELECT p.id,p.parent_scope_id,c.depth+1 FROM scopes p JOIN chain c ON p.id=c.parent_scope_id WHERE p.deleted_at IS NULL
 ), binding AS (
 SELECT e.id,e.name,e.updated_at FROM chain c JOIN engine_scope_bindings b ON b.scope_id=c.id
 JOIN engines e ON e.id=b.engine_id AND e.deleted_at IS NULL AND e.status='active'
 WHERE b.tag IN ($4,'general') ORDER BY (b.tag=$4) DESC,c.depth LIMIT 1
 )
 INSERT INTO engine_executions (execution_id,scope_id,actor_id,purpose,engine_id,engine_name,engine_revision,build_version,build_commit)
 SELECT $1,$2,$3,$4,b.id,b.name,b.updated_at,$5,$6 FROM (SELECT 1) seed LEFT JOIN binding b ON true
 ON CONFLICT (execution_id) DO NOTHING`, request.ExecutionID, request.ScopeID, request.ActorID, request.Purpose, version.Value, version.Commit)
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
	var terminal Status
	switch event.Type {
	case "execution.completed", "workflow.completed":
		terminal = StatusSucceeded
	case "execution.failed", "workflow.failed":
		terminal = StatusFailed
	case "execution.cancelled", "workflow.cancelled":
		terminal = StatusCancelled
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	// Workflow adapters emit events directly, so register their execution before
	// the first event as well as normal Runtime.Execute calls.
	_, err = tx.Exec(ctx, `INSERT INTO engine_executions (execution_id, scope_id, actor_id, purpose, status)
	VALUES ($1, $2, $3, 'event', 'running') ON CONFLICT (execution_id) DO NOTHING`, event.ExecutionID, event.ScopeID, event.ActorID)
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
	if event.Type == "model.started" {
		_, err = tx.Exec(ctx, `INSERT INTO engine_execution_models(execution_id,provider_id,provider_name,provider_revision,model_name)
 SELECT $1,p->>'provider_id',COALESCE(p->>'provider_name',''),NULLIF(p->>'provider_revision','0001-01-01T00:00:00Z')::timestamptz,p->>'model_name'
 FROM (SELECT $2::jsonb p) model
 WHERE p->>'provider_id'<>'' AND p->>'model_name'<>'' AND p->>'iteration'='1' ON CONFLICT DO NOTHING`, event.ExecutionID, payload)
		if err != nil {
			return err
		}
	}
	if terminal != "" {
		if _, err := tx.Exec(ctx, `UPDATE engine_executions SET status=$2, updated_at=$3 WHERE execution_id=$1 AND status='running'`, event.ExecutionID, terminal, event.Timestamp); err != nil {
			return err
		}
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

func (s *PostgresStore) ListToolCalls(ctx context.Context, executionID string, after, limit int) ([]ToolCallRecord, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("Engine tool call store is unavailable")
	}
	if limit < 1 || limit > 500 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `SELECT execution_id, sequence, COALESCE(provider_id::text, ''), COALESCE(model_name, ''), COALESCE(resource_id::text, ''), tool_name, arguments, output, status, COALESCE(error_code, ''), COALESCE(error_message, ''), started_at, completed_at, duration_ms FROM engine_execution_tool_calls WHERE execution_id = $1 AND sequence>$3 ORDER BY sequence LIMIT $2`, executionID, limit, after)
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

// InspectionEvidence loads only verified summaries for the original execution,
// resource and evidence triples recorded by finish_resource_check.
func (s *PostgresStore) InspectionEvidence(ctx context.Context, scope string, refs []EvidenceReference) ([]EvidenceReference, error) {
	filter, ok := authorization.ResourceUseFilterFromContext(ctx)
	if !ok || len(refs) == 0 {
		return nil, authorization.ErrForbidden
	}
	data, err := json.Marshal(refs)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT e.id,e.execution_id,coalesce(e.resource_id,''),coalesce(e.knowledge_base_id,''),e.evidence_type,e.source,e.status,e.collected_at,e.summary
 FROM jsonb_to_recordset($1::jsonb) ref(id text,execution_id text,resource_id text)
 JOIN engine_execution_evidence e ON e.id=ref.id AND e.execution_id=ref.execution_id
 AND (ref.resource_id IS NULL OR (ref.resource_id=e.resource_id AND e.knowledge_base_id IS NULL))
 JOIN engine_executions x ON x.execution_id=e.execution_id AND x.purpose='inspection'
 JOIN resources r ON r.id=coalesce(e.knowledge_base_id,e.resource_id) AND r.deleted_at IS NULL AND r.status<>'disabled'
 WHERE e.scope_id=$2 AND e.status='succeeded' AND NOT e.partial
 AND (r.scope_id=ANY($3::text[]) OR r.id=ANY($4::text[])) ORDER BY e.collected_at,e.id`, data, scope, filter.ScopeIDs, filter.ResourceIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []EvidenceReference
	for rows.Next() {
		var e EvidenceReference
		if err := rows.Scan(&e.ID, &e.ExecutionID, &e.ResourceID, &e.KnowledgeBaseID, &e.Type, &e.Source, &e.Status, &e.CollectedAt, &e.Summary); err != nil {
			return nil, err
		}
		items = append(items, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(items) != len(refs) {
		return nil, fmt.Errorf("inspection evidence missing or no longer authorized")
	}
	return items, nil
}
