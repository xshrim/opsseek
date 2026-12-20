package observability

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/authorization"
)

// TraceRecord is the platform's durable, user-visible execution index. OTLP
// remains the right place for vendor-specific analysis, while this index keeps
// the common debugging workflow available without an external dependency.
type TraceRecord struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	ScopeID     string     `json:"scope_id"`
	Title       string     `json:"title"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	ExecutionID string     `json:"execution_id,omitempty"`
}

type TraceStep struct {
	ID          string         `json:"id"`
	ParentID    string         `json:"parent_id,omitempty"`
	Kind        string         `json:"kind"`
	Name        string         `json:"name"`
	Status      string         `json:"status,omitempty"`
	StartedAt   *time.Time     `json:"started_at,omitempty"`
	CompletedAt *time.Time     `json:"completed_at,omitempty"`
	DurationMS  int64          `json:"duration_ms,omitempty"`
	Input       any            `json:"input,omitempty"`
	Output      any            `json:"output,omitempty"`
	Error       string         `json:"error,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

type TracePage struct {
	Items   []TraceRecord `json:"items"`
	Total   int64         `json:"total"`
	HasMore bool          `json:"has_more"`
	Next    int           `json:"next,omitempty"`
}

type Query struct{ pool *pgxpool.Pool }

func NewQuery(pool *pgxpool.Pool) *Query { return &Query{pool: pool} }

func (q *Query) List(ctx context.Context, filter authorization.ScopeFilter, actorID, scopeID, kind, status, search string, page, pageSize int) (TracePage, error) {
	if q == nil || q.pool == nil {
		return TracePage{}, errors.New("observability query is unavailable")
	}
	if page < 1 || pageSize < 1 || pageSize > 100 {
		return TracePage{}, errors.New("page must be positive and page_size must be between 1 and 100")
	}
	if strings.TrimSpace(scopeID) != "" && !filter.Allows(scopeID) {
		return TracePage{}, authorization.ErrForbidden
	}
	scopeArg := filter.ScopeIDs
	if len(scopeArg) == 0 {
		return TracePage{}, authorization.ErrForbidden
	}
	search = strings.TrimSpace(search)
	kind = strings.TrimSpace(kind)
	status = strings.TrimSpace(status)
	where := []string{"scope_id = ANY($1::text[])"}
	args := []any{scopeArg, actorID}
	if scopeID != "" {
		args = append(args, scopeID)
		where = append(where, fmt.Sprintf("scope_id = $%d", len(args)))
	}
	if kind != "" {
		args = append(args, kind)
		where = append(where, fmt.Sprintf("kind = $%d", len(args)))
	}
	if status != "" {
		args = append(args, status)
		where = append(where, fmt.Sprintf("status = $%d", len(args)))
	}
	if search != "" {
		args = append(args, "%"+search+"%")
		where = append(where, fmt.Sprintf("(title ILIKE $%d OR id ILIKE $%d OR status ILIKE $%d)", len(args), len(args), len(args)))
	}
	base := `WITH records AS (
		SELECT 'diagnosis'::text kind, 'diagnosis:'||s.id id, s.scope_id, s.title,
			s.status, s.created_at, s.started_at, s.completed_at,
			COALESCE((SELECT e.execution_id FROM engine_executions e JOIN diagnosis_runs r ON e.execution_id LIKE 'diagnosis:'||r.id||':%' WHERE r.session_id=s.id ORDER BY r.sequence DESC LIMIT 1),'') execution_id
		FROM diagnosis_sessions s
		WHERE s.scope_id=ANY($1::text[]) AND (s.scope_shared OR s.actor_user_id=$2::text)
		UNION ALL
		SELECT 'inspection', 'inspection:'||r.id, r.scope_id,
			COALESCE(r.task_snapshot->>'name','巡检运行'), r.status, r.created_at, r.started_at, r.completed_at,
			COALESCE(r.execution_ids[1],'')
		FROM inspection_runs r WHERE r.scope_id=ANY($1::text[])
		UNION ALL
		SELECT 'workflow', 'workflow:'||r.id, r.scope_id,
			COALESCE(res.name,'工作流运行'), r.status, r.created_at,
			CASE WHEN r.status='pending' OR r.status='queued' THEN NULL ELSE r.created_at END,
			r.completed_at, r.execution_id
		FROM ai_workflow_runs r LEFT JOIN resources res ON res.id=r.workflow_resource_id AND res.deleted_at IS NULL
		WHERE r.scope_id=ANY($1::text[])
	) SELECT kind,id,scope_id,title,status,created_at,started_at,completed_at,execution_id FROM records WHERE ` + strings.Join(where, " AND ")
	var total int64
	if err := q.pool.QueryRow(ctx, `SELECT count(*) FROM (`+base+`) visible`, args...).Scan(&total); err != nil {
		return TracePage{}, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := q.pool.Query(ctx, base+fmt.Sprintf(" ORDER BY created_at DESC,id DESC LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		return TracePage{}, err
	}
	defer rows.Close()
	items := make([]TraceRecord, 0, pageSize)
	for rows.Next() {
		var item TraceRecord
		if err := rows.Scan(&item.Kind, &item.ID, &item.ScopeID, &item.Title, &item.Status, &item.CreatedAt, &item.StartedAt, &item.CompletedAt, &item.ExecutionID); err != nil {
			return TracePage{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return TracePage{}, err
	}
	return TracePage{Items: items, Total: total, HasMore: int64((page-1)*pageSize+len(items)) < total, Next: page + 1}, nil
}

func (q *Query) Get(ctx context.Context, filter authorization.ScopeFilter, actorID, kind, id string) (TraceRecord, []TraceStep, error) {
	needle := strings.TrimSpace(id)
	prefix := kind + ":"
	if !strings.HasPrefix(needle, prefix) {
		return TraceRecord{}, nil, pgx.ErrNoRows
	}
	rawID := strings.TrimSpace(strings.TrimPrefix(needle, prefix))
	if rawID == "" || strings.Contains(rawID, ":") {
		return TraceRecord{}, nil, pgx.ErrNoRows
	}

	var item TraceRecord
	var err error
	switch kind {
	case "diagnosis":
		err = q.pool.QueryRow(ctx, `SELECT 'diagnosis', 'diagnosis:'||s.id, s.scope_id, s.title,
			s.status, s.created_at, s.started_at, s.completed_at,
			COALESCE((SELECT e.execution_id FROM engine_executions e JOIN diagnosis_runs r ON e.execution_id LIKE 'diagnosis:'||r.id||':%' WHERE r.session_id=s.id ORDER BY r.sequence DESC LIMIT 1),'')
			FROM diagnosis_sessions s
			WHERE s.id=$1 AND s.scope_id=ANY($2::text[]) AND (s.scope_shared OR s.actor_user_id=$3::text)`, rawID, filter.ScopeIDs, actorID).
			Scan(&item.Kind, &item.ID, &item.ScopeID, &item.Title, &item.Status, &item.CreatedAt, &item.StartedAt, &item.CompletedAt, &item.ExecutionID)
	case "inspection":
		err = q.pool.QueryRow(ctx, `SELECT 'inspection', 'inspection:'||r.id, r.scope_id,
			COALESCE(r.task_snapshot->>'name','巡检运行'), r.status, r.created_at, r.started_at, r.completed_at,
			COALESCE(r.execution_ids[1],'')
			FROM inspection_runs r
			WHERE r.id=$1 AND r.scope_id=ANY($2::text[])`, rawID, filter.ScopeIDs).
			Scan(&item.Kind, &item.ID, &item.ScopeID, &item.Title, &item.Status, &item.CreatedAt, &item.StartedAt, &item.CompletedAt, &item.ExecutionID)
	case "workflow":
		err = q.pool.QueryRow(ctx, `SELECT 'workflow', 'workflow:'||r.id, r.scope_id,
			COALESCE(res.name,'工作流运行'), r.status, r.created_at,
			CASE WHEN r.status='pending' OR r.status='queued' THEN NULL ELSE r.created_at END,
			r.completed_at, r.execution_id
			FROM ai_workflow_runs r
			LEFT JOIN resources res ON res.id=r.workflow_resource_id AND res.deleted_at IS NULL
			WHERE r.id=$1 AND r.scope_id=ANY($2::text[])`, rawID, filter.ScopeIDs).
			Scan(&item.Kind, &item.ID, &item.ScopeID, &item.Title, &item.Status, &item.CreatedAt, &item.StartedAt, &item.CompletedAt, &item.ExecutionID)
	default:
		return TraceRecord{}, nil, pgx.ErrNoRows
	}
	if err != nil {
		return TraceRecord{}, nil, err
	}
	steps, err := q.steps(ctx, filter, actorID, item)
	return item, steps, err
}

func (q *Query) steps(ctx context.Context, filter authorization.ScopeFilter, actorID string, record TraceRecord) ([]TraceStep, error) {
	if record.Kind == "diagnosis" {
		var sessionID string
		_, _ = fmt.Sscanf(record.ID, "diagnosis:%s", &sessionID)
		if sessionID == "" || !filter.Allows(record.ScopeID) {
			return nil, authorization.ErrForbidden
		}
		rows, err := q.pool.Query(ctx, `SELECT e.execution_id,e.sequence,e.type,COALESCE(e.status,''),e.occurred_at,e.payload
			FROM engine_execution_events e JOIN diagnosis_runs r ON e.execution_id LIKE 'diagnosis:'||r.id||':%'
			JOIN diagnosis_sessions s ON s.id=r.session_id
			WHERE s.id=$1 AND s.scope_id=ANY($2::text[]) AND (s.scope_shared OR s.actor_user_id=$3)
			ORDER BY e.occurred_at,e.sequence`, sessionID, filter.ScopeIDs, actorID)
		return scanEventSteps(rows, err)
	}
	if record.Kind == "inspection" {
		var runID string
		_, _ = fmt.Sscanf(record.ID, "inspection:%s", &runID)
		rows, err := q.pool.Query(ctx, `SELECT e.execution_id,e.sequence,e.type,COALESCE(e.status,''),e.occurred_at,e.payload
			FROM engine_execution_events e JOIN inspection_runs r ON e.execution_id=ANY(r.execution_ids)
			WHERE r.id=$1 AND r.scope_id=ANY($2::text[]) ORDER BY e.occurred_at,e.sequence`, runID, filter.ScopeIDs)
		return scanEventSteps(rows, err)
	}
	var runID string
	_, _ = fmt.Sscanf(record.ID, "workflow:%s", &runID)
	rows, err := q.pool.Query(ctx, `SELECT e.execution_id,e.sequence,e.type,COALESCE(e.status,''),e.occurred_at,e.payload
		FROM engine_execution_events e JOIN ai_workflow_runs r ON (e.execution_id=r.execution_id OR e.execution_id LIKE 'workflow:'||r.id||':%')
		WHERE r.id=$1 AND r.scope_id=ANY($2::text[]) ORDER BY e.occurred_at,e.sequence`, runID, filter.ScopeIDs)
	return scanEventSteps(rows, err)
}

func scanEventSteps(rows pgx.Rows, err error) ([]TraceStep, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	steps := make([]TraceStep, 0)
	for rows.Next() {
		var executionID, typ, status string
		var sequence int64
		var occurred time.Time
		var raw []byte
		if err := rows.Scan(&executionID, &sequence, &typ, &status, &occurred, &raw); err != nil {
			return nil, err
		}
		var payload map[string]any
		if json.Unmarshal(raw, &payload) != nil {
			payload = map[string]any{}
		}
		step := TraceStep{ID: fmt.Sprintf("%s:%d", executionID, sequence), Kind: eventKind(typ), Name: typ, Status: status, StartedAt: &occurred, Metadata: payload}
		if value, ok := payload["arguments"]; ok {
			step.Input = value
		}
		if value, ok := payload["content"]; ok && step.Input == nil {
			step.Input = value
		}
		if value, ok := payload["output"]; ok {
			step.Output = value
		}
		if value, ok := payload["text"]; ok && step.Output == nil {
			step.Output = value
		}
		if value, ok := payload["error"]; ok {
			step.Error = fmt.Sprint(value)
		}
		if value, ok := payload["duration_ms"].(float64); ok {
			step.DurationMS = int64(value)
		}
		steps = append(steps, step)
	}
	return steps, rows.Err()
}

func eventKind(typ string) string {
	switch {
	case strings.HasPrefix(typ, "model."):
		return "model"
	case strings.HasPrefix(typ, "tool."):
		return "tool"
	case strings.HasPrefix(typ, "knowledge."):
		return "knowledge"
	case strings.HasPrefix(typ, "workflow."):
		return "workflow"
	case strings.HasPrefix(typ, "evidence."):
		return "evidence"
	default:
		return "execution"
	}
}
