package observability

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/authorization"
	"opsseek/backend/pagination"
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
	ExecutionID string         `json:"execution_id,omitempty"`
	CallID      string         `json:"call_id,omitempty"`
	EvidenceID  string         `json:"evidence_id,omitempty"`
	Sequence    int64          `json:"sequence,omitempty"`
	Parallel    bool           `json:"parallel,omitempty"`
	Kind        string         `json:"kind"`
	Name        string         `json:"name"`
	Status      string         `json:"status,omitempty"`
	StartedAt   *time.Time     `json:"started_at,omitempty"`
	CompletedAt *time.Time     `json:"completed_at,omitempty"`
	DurationMS  *int64         `json:"duration_ms,omitempty"`
	Input       any            `json:"input,omitempty"`
	Output      any            `json:"output,omitempty"`
	Error       string         `json:"error,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

type TracePage struct {
	pagination.Result[TraceRecord]
	Summary  TraceSummary `json:"summary"`
	Boundary string       `json:"boundary,omitempty"`
}

type TraceSummary struct {
	KindCounts        map[string]int64 `json:"kind_counts"`
	Total             int64            `json:"total"`
	Succeeded         int64            `json:"succeeded"`
	Failed            int64            `json:"failed"`
	Active            int64            `json:"active"`
	AverageDurationMS int64            `json:"average_duration_ms"`
}

type ListFilter struct {
	Kinds   []string
	Status  string
	Search  string
	Channel string
	Model   string
	Engine  string
	From    *time.Time
	To      *time.Time
	Recent  time.Duration
	Through *pagination.Position
}

func (f ListFilter) bounds(now time.Time) (*time.Time, *time.Time) {
	if f.Recent > 0 {
		start := now.Add(-f.Recent)
		return &start, &now
	}
	return f.From, f.To
}

type Query struct {
	pool    *pgxpool.Pool
	changes changeFeed
}

func NewQuery(pool *pgxpool.Pool) *Query { return &Query{pool: pool} }

// Workspace intersects the selected subtree with the actor's grants. The
// selected team may be a navigation parent without a grant of its own.
func (q *Query) Workspace(ctx context.Context, filter authorization.ScopeFilter, root string) (authorization.ScopeFilter, error) {
	if len(filter.ScopeIDs) == 0 {
		return authorization.ScopeFilter{}, authorization.ErrForbidden
	}
	if root == "" {
		return filter, nil
	}
	var ids []string
	err := q.pool.QueryRow(ctx, `WITH RECURSIVE workspace(id) AS (
		SELECT id FROM scopes WHERE id=$1 AND status='active' AND deleted_at IS NULL
		UNION ALL
		SELECT s.id FROM scopes s JOIN workspace w ON s.parent_scope_id=w.id
		WHERE s.status='active' AND s.deleted_at IS NULL
	)
	SELECT ARRAY(SELECT id FROM workspace WHERE id=ANY($2::text[]))`, root, filter.ScopeIDs).Scan(&ids)
	if err != nil {
		return authorization.ScopeFilter{}, err
	}
	if len(ids) == 0 {
		return authorization.ScopeFilter{}, authorization.ErrForbidden
	}
	filter.ScopeIDs = ids
	return filter, nil
}

// Running batches are registered before CompleteRun publishes the final IDs.
const inspectionExecutionIDs = `CASE WHEN r.status='running' THEN ARRAY(
 SELECT x.execution_id FROM engine_executions x WHERE x.purpose='inspection'
 AND x.scope_id=r.scope_id AND split_part(x.execution_id,':',1)='inspection'
 AND split_part(x.execution_id,':',2)=r.id ORDER BY x.created_at,x.execution_id
 ) ELSE r.execution_ids END`

func (q *Query) List(ctx context.Context, filter authorization.ScopeFilter, actorID string, query ListFilter, after *pagination.Position, limit int) (TracePage, error) {
	if q == nil || q.pool == nil {
		return TracePage{}, errors.New("observability query is unavailable")
	}
	if limit < 1 || limit > pagination.MaxLimit {
		return TracePage{}, errors.New("invalid observation limit")
	}
	scopeArg := filter.ScopeIDs
	if len(scopeArg) == 0 {
		return TracePage{}, authorization.ErrForbidden
	}
	where := []string{"scope_id = ANY($1::text[])"}
	inspectionScopes, _ := authorization.CapabilityFilterFromContext(ctx, authorization.InspectionManage)
	args := []any{scopeArg, actorID, inspectionScopes.ScopeIDs}
	// Type counts include the other options even when a type is selected.
	selected := "TRUE"
	if len(query.Kinds) > 0 {
		args = append(args, query.Kinds)
		selected = fmt.Sprintf("kind = ANY($%d::text[])", len(args))
	}
	if strings.TrimSpace(query.Status) != "" {
		args = append(args, strings.TrimSpace(query.Status))
		where = append(where, fmt.Sprintf("status = $%d", len(args)))
	}
	if search := strings.TrimSpace(query.Search); search != "" {
		args = append(args, "%"+search+"%")
		where = append(where, fmt.Sprintf("(title ILIKE $%d OR id ILIKE $%d OR status ILIKE $%d)", len(args), len(args), len(args)))
	}
	// All fields must describe the same execution and model selection.
	var match []string
	for _, field := range []struct{ value, condition string }{
		{query.Channel, "(m.provider_id ILIKE $%[1]d OR m.provider_name ILIKE $%[1]d)"},
		{query.Model, "m.model_name ILIKE $%d"},
		{query.Engine, "(x.engine_id ILIKE $%[1]d OR x.engine_name ILIKE $%[1]d)"},
	} {
		if term := strings.TrimSpace(field.value); term != "" {
			args = append(args, "%"+term+"%")
			match = append(match, fmt.Sprintf(field.condition, len(args)))
		}
	}
	if len(match) > 0 {
		where = append(where, `EXISTS(SELECT 1 FROM engine_executions x LEFT JOIN engine_execution_models m USING(execution_id)
 WHERE x.scope_id=records.scope_id AND x.execution_id=ANY(records.execution_ids) AND `+strings.Join(match, " AND ")+")")
	}
	from, to := query.bounds(time.Now())
	if from != nil {
		args = append(args, *from)
		where = append(where, fmt.Sprintf("created_at >= $%d", len(args)))
	}
	if to != nil {
		args = append(args, *to)
		where = append(where, fmt.Sprintf("created_at < $%d", len(args)))
	}
	base := `WITH records AS (
		SELECT 'diagnosis'::text kind, 'diagnosis:'||s.id id, s.scope_id, s.title,
			s.status, s.created_at, s.started_at, s.completed_at,
			COALESCE((SELECT e.execution_id FROM engine_executions e JOIN diagnosis_runs r ON split_part(e.execution_id,':',1)='diagnosis' AND split_part(e.execution_id,':',2)=r.id AND e.scope_id=s.scope_id WHERE r.session_id=s.id AND ` + visibleDiagnosisExecution + ` ORDER BY r.sequence DESC,e.created_at DESC,e.execution_id DESC LIMIT 1),'') execution_id,
			COALESCE((SELECT array_agg(DISTINCT e.execution_id) FROM engine_executions e JOIN diagnosis_runs r ON split_part(e.execution_id,':',1)='diagnosis' AND split_part(e.execution_id,':',2)=r.id AND e.scope_id=s.scope_id WHERE r.session_id=s.id AND ` + visibleDiagnosisExecution + `), ARRAY[]::text[]) execution_ids
		FROM diagnosis_sessions s
		WHERE s.scope_id=ANY($1::text[]) AND (s.scope_shared OR s.actor_user_id=$2::text)
		UNION ALL
		SELECT 'inspection', 'inspection:'||r.id, r.scope_id,
			COALESCE(r.task_snapshot->>'name','巡检运行'), r.status, r.created_at, r.started_at, r.completed_at,
			COALESCE(live.ids[1],''), live.ids
 FROM inspection_runs r CROSS JOIN LATERAL (SELECT ` + inspectionExecutionIDs + ` AS ids) live
 WHERE r.trigger<>'debug' AND r.scope_id=ANY($1::text[]) AND r.scope_id=ANY($3::text[])
		UNION ALL
		SELECT 'workflow', 'workflow:'||r.id, r.scope_id,
			COALESCE(res.name,'工作流运行'), r.status, r.created_at,
			CASE WHEN r.status='pending' OR r.status='queued' THEN NULL ELSE r.created_at END,
			r.completed_at, r.execution_id,
			COALESCE((SELECT array_agg(DISTINCT e.execution_id) FROM engine_executions e WHERE e.execution_id=r.execution_id OR (split_part(e.execution_id,':',1)='workflow' AND split_part(e.execution_id,':',2)=r.id)), ARRAY[]::text[])
		FROM ai_workflow_runs r LEFT JOIN resources res ON res.id=r.workflow_resource_id AND res.deleted_at IS NULL
		WHERE r.scope_id=ANY($1::text[])
	), visible AS MATERIALIZED (SELECT kind,id,scope_id,title,status,created_at,started_at,completed_at,execution_id, ` + selected + ` AS selected FROM records WHERE ` + strings.Join(where, " AND ")
	at, id := after.Values()
	throughAt, throughID := query.Through.Values()
	n := len(args)
	args = append(args, at, id, limit, throughAt, throughID, pagination.MaxLimit)
	stmt := base + fmt.Sprintf(`), bounds AS (
 SELECT least($%[6]d::int,greatest($%[3]d::int,count(*) FILTER(WHERE selected AND $%[4]d::timestamptz IS NOT NULL
 AND (created_at,id)>=($%[4]d,$%[5]d::text) AND ($%[1]d::timestamptz IS NULL OR (created_at,id)<($%[1]d,$%[2]d::text))))) AS size,
 jsonb_build_object('diagnosis',count(*) FILTER(WHERE kind='diagnosis'),
                    'inspection',count(*) FILTER(WHERE kind='inspection'),
                    'workflow',count(*) FILTER(WHERE kind='workflow')) AS kind_counts,
 count(*) FILTER(WHERE selected) AS total,
 count(*) FILTER(WHERE selected AND status='succeeded') AS succeeded,
 count(*) FILTER(WHERE selected AND status='failed') AS failed,
 count(*) FILTER(WHERE selected AND status IN ('queued','pending','running','planning','collecting','analyzing','waiting_approval')) AS active,
 COALESCE(AVG(EXTRACT(EPOCH FROM (completed_at-started_at))*1000) FILTER(WHERE selected),0)::bigint AS duration
 FROM visible
 ), batch AS (
 SELECT kind,id,scope_id,title,status,created_at,started_at,completed_at,execution_id
 FROM visible WHERE selected AND ($%[1]d::timestamptz IS NULL OR (created_at,id)<($%[1]d,$%[2]d::text))
 ORDER BY created_at DESC,id DESC LIMIT (SELECT size+1 FROM bounds)
 )
 SELECT kind_counts,total,succeeded,failed,active,duration,size,
 COALESCE((SELECT jsonb_agg(batch ORDER BY created_at DESC,id DESC) FROM batch),'[]'::jsonb) FROM bounds`, n+1, n+2, n+3, n+4, n+5, n+6)
	var summary TraceSummary
	var items []TraceRecord
	var size int
	if err := q.pool.QueryRow(ctx, stmt, args...).Scan(&summary.KindCounts, &summary.Total, &summary.Succeeded, &summary.Failed, &summary.Active, &summary.AverageDurationMS, &size, &items); err != nil {
		return TracePage{}, err
	}
	var next *string
	var boundary string
	more := len(items) > size
	if more {
		items = items[:size]
	}
	if len(items) > 0 {
		last := items[len(items)-1]
		var err error
		boundary, err = pagination.EncodeCursor(pagination.Position{CreatedAt: last.CreatedAt, ID: last.ID})
		if err != nil {
			return TracePage{}, err
		}
		if more {
			next = &boundary
		}
	}
	return TracePage{Result: pagination.NewResult(items, &summary.Total, more, next), Summary: summary, Boundary: boundary}, nil
}

// Only the committed causal analysis belongs in the public trace. Its earlier
// attempts and all of their child events remain in the engine audit log.
const visibleDiagnosisExecution = `(split_part(e.execution_id,':',4)<>'chain' OR
 (r.causal_chain_status IN ('succeeded','failed') AND e.execution_id =
 'diagnosis:'||r.id||':'||r.attempt||':chain:'||r.causal_chain_attempt))`

func (q *Query) Get(ctx context.Context, filter authorization.ScopeFilter, actorID, kind, id string, after map[string]int64) (TraceRecord, []TraceStep, error) {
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
			COALESCE((SELECT e.execution_id FROM engine_executions e JOIN diagnosis_runs r ON split_part(e.execution_id,':',1)='diagnosis' AND split_part(e.execution_id,':',2)=r.id AND e.scope_id=s.scope_id WHERE r.session_id=s.id AND `+visibleDiagnosisExecution+` ORDER BY r.sequence DESC,e.created_at DESC,e.execution_id DESC LIMIT 1),'')
			FROM diagnosis_sessions s
			WHERE s.id=$1 AND s.scope_id=ANY($2::text[]) AND (s.scope_shared OR s.actor_user_id=$3::text)`, rawID, filter.ScopeIDs, actorID).
			Scan(&item.Kind, &item.ID, &item.ScopeID, &item.Title, &item.Status, &item.CreatedAt, &item.StartedAt, &item.CompletedAt, &item.ExecutionID)
	case "inspection":
		manage, _ := authorization.CapabilityFilterFromContext(ctx, authorization.InspectionManage)
		err = q.pool.QueryRow(ctx, `SELECT 'inspection', 'inspection:'||r.id, r.scope_id,
			COALESCE(r.task_snapshot->>'name','巡检运行'), r.status, r.created_at, r.started_at, r.completed_at,
			COALESCE((`+inspectionExecutionIDs+`)[1],'')
 FROM inspection_runs r WHERE r.id=$1 AND r.scope_id=ANY($2::text[]) AND r.scope_id=ANY($3::text[]) AND r.trigger<>'debug'`, rawID, filter.ScopeIDs, manage.ScopeIDs).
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
	steps, err := q.steps(ctx, filter, actorID, item, rawID, after)
	return item, steps, err
}

func (q *Query) steps(ctx context.Context, filter authorization.ScopeFilter, actorID string, record TraceRecord, runID string, after map[string]int64) ([]TraceStep, error) {
	var source, inputs string
	args := []any{runID, record.ScopeID}
	switch record.Kind {
	case "diagnosis":
		if !filter.Allows(record.ScopeID) {
			return nil, authorization.ErrForbidden
		}
		source = `SELECT e.* FROM diagnosis_sessions s JOIN diagnosis_runs r ON r.session_id=s.id
 JOIN engine_executions e ON e.scope_id=s.scope_id AND split_part(e.execution_id,':',1)='diagnosis' AND split_part(e.execution_id,':',2)=r.id
 WHERE s.id=$1 AND s.scope_id=$2 AND (s.scope_shared OR s.actor_user_id=$3) AND ` + visibleDiagnosisExecution
		args = append(args, actorID)
		inputs = `SELECT 'input:diagnosis:'||r.id, 1, 'user.input', 'succeeded', m.created_at,
 jsonb_build_object('source','diagnosis','content',m.content,'turn',r.sequence)
 FROM diagnosis_sessions s JOIN diagnosis_runs r ON r.session_id=s.id
 JOIN diagnosis_messages m ON m.session_id=s.id AND m.id=r.question_message_id AND m.role='user'
 WHERE s.id=$1 AND s.scope_id=$2 AND (s.scope_shared OR s.actor_user_id=$3)
 AND NOT r.superseded AND r.status<>'queued'`
	case "inspection":
		source = `SELECT x.* FROM inspection_runs r JOIN engine_executions x ON x.execution_id=ANY(` + inspectionExecutionIDs + `) AND x.scope_id=r.scope_id WHERE r.id=$1 AND r.scope_id=$2 AND r.trigger<>'debug'`
		inputs = `SELECT 'input:inspection:'||r.id, 1, 'user.input', 'succeeded', r.created_at,
 jsonb_build_object('source','inspection','trigger',r.trigger,'content',
 concat_ws(E'\n','执行巡检任务：'||COALESCE(r.task_snapshot->>'name','巡检运行'),NULLIF(r.task_snapshot->>'description','')))
 FROM inspection_runs r WHERE r.id=$1 AND r.scope_id=$2 AND r.trigger<>'debug'`
	case "workflow":
		source = `SELECT x.* FROM ai_workflow_runs r JOIN engine_executions x ON x.scope_id=r.scope_id AND (x.execution_id=r.execution_id OR (split_part(x.execution_id,':',1)='workflow' AND split_part(x.execution_id,':',2)=r.id)) WHERE r.id=$1 AND r.scope_id=$2`
		inputs = `SELECT 'input:workflow:'||r.id, 1, 'user.input', 'succeeded', r.created_at,
 jsonb_build_object('source','workflow','content',r.input,'resource_id',r.workflow_resource_id,'scope_id',r.scope_id)
 FROM ai_workflow_runs r WHERE r.id=$1 AND r.scope_id=$2`
	default:
		return nil, pgx.ErrNoRows
	}
	rows, err := q.pool.Query(ctx, `WITH runs AS (`+source+`)
 SELECT e.execution_id,e.sequence,e.type,COALESCE(e.status,''),e.occurred_at,
 CASE WHEN e.type IN ('model.started','execution.started') THEN COALESCE(NULLIF(e.payload,'null'::jsonb),'{}'::jsonb) ||
 jsonb_strip_nulls(jsonb_build_object('engine_id',x.engine_id,'engine_name',x.engine_name,'engine_revision',x.engine_revision,'build_version',x.build_version,'build_commit',x.build_commit))
 ELSE e.payload END
	 FROM runs x JOIN engine_execution_events e ON e.execution_id=x.execution_id
 UNION ALL `+inputs+`
 ORDER BY occurred_at,execution_id,sequence`, args...)
	return scanEventSteps(ctx, rows, err, after)
}

func scanEventSteps(ctx context.Context, rows pgx.Rows, err error, after map[string]int64) ([]TraceStep, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	steps := make([]TraceStep, 0)
	previous := make(map[string]int64, len(after))
	for executionID, sequence := range after {
		previous[executionID] = sequence
	}
	states := make(map[string]*traceStepState)
	outputs := make(map[string]*traceStepState)
	terminalByExecution := make(map[string]struct {
		status string
		seq    int64
		at     time.Time
	})
	for rows.Next() {
		var executionID, typ, status string
		var sequence int64
		var occurred time.Time
		var raw []byte
		if err := rows.Scan(&executionID, &sequence, &typ, &status, &occurred, &raw); err != nil {
			return nil, err
		}
		if after != nil {
			after[executionID] = max(after[executionID], sequence)
		}
		// A business input has its own stable cursor, independent of retries and child executions.
		if typ == "user.input" && previous[executionID] >= sequence {
			continue
		}
		var payload map[string]any
		if json.Unmarshal(raw, &payload) != nil {
			payload = map[string]any{}
		}
		if typ == "user.input" {
			steps = append(steps, inputStep(ctx, executionID, occurred, payload))
			continue
		}
		if terminalStatus := eventTerminalStatus(typ, status); terminalStatus != "" && isExecutionBoundary(typ) {
			terminalByExecution[executionID] = struct {
				status string
				seq    int64
				at     time.Time
			}{terminalStatus, sequence, occurred}
		}
		if typ == "model.resumed" {
			continue
		}
		key, parentID := traceStepKey(executionID, typ, payload)
		if key != "" && (eventKind(typ) == "skill" || eventKind(typ) == "expert" || typ == "evidence.failed") {
			key += fmt.Sprintf(":%d", sequence)
		}
		if key == "" {
			continue
		}
		target := states
		kind := stepKind(typ, payload)
		if kind == "assistant" {
			target = outputs
			kind = "model"
		}
		state := target[key]
		if state == nil {
			state = &traceStepState{step: TraceStep{ID: key, ExecutionID: executionID, ParentID: parentID, Kind: kind, Status: "running", Metadata: map[string]any{}}}
			if state.step.Kind == "execution" && strings.HasPrefix(executionID, "diagnosis:") && strings.Contains(executionID, ":chain:") {
				state.step.Kind = "causal_chain"
			}
			target[key] = state
		}
		updateTraceStep(state, typ, status, occurred, sequence, payload)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	mergeModelOutputs(states, outputs)
	addInvestigationGroup(states, after)
	for _, state := range states {
		if state.step.Kind != "evidence" || state.step.CallID == "" {
			continue
		}
		knowledgeParent := state.step.ExecutionID + ":knowledge:" + state.step.CallID
		if _, ok := states[knowledgeParent]; ok {
			state.step.ParentID = knowledgeParent
		}
	}
	parallelGroups := make(map[string][]*traceStepState)
	for _, state := range states {
		if strings.HasPrefix(state.step.ParentID, state.step.ExecutionID+":model:") && (state.step.Kind == "tool" || state.step.Kind == "knowledge") {
			parallelGroups[state.step.ParentID] = append(parallelGroups[state.step.ParentID], state)
		}
	}
	for _, siblings := range parallelGroups {
		if len(siblings) < 2 {
			continue
		}
		var changed int64
		for _, state := range siblings {
			changed = max(changed, state.lastSequence)
		}
		for _, state := range siblings {
			state.step.Parallel = true
			state.lastSequence = changed
		}
	}
	for _, state := range states {
		if terminal, ok := terminalByExecution[state.step.ExecutionID]; ok && state.step.Status == "running" {
			state.step.Status = terminal.status
			state.step.CompletedAt = timePtr(terminal.at)
			state.lastSequence = terminal.seq
		}
		if state.step.DurationMS == nil && state.step.StartedAt != nil && state.step.CompletedAt != nil {
			duration := max(0, state.step.CompletedAt.Sub(*state.step.StartedAt).Milliseconds())
			state.step.DurationMS = &duration
		}
		if after == nil || state.lastSequence > previous[state.step.ExecutionID] {
			steps = append(steps, state.step)
		}
	}
	slices.SortStableFunc(steps, func(a, b TraceStep) int {
		if a.StartedAt == nil || b.StartedAt == nil {
			return 0
		}
		if a.StartedAt.Before(*b.StartedAt) {
			return -1
		}
		if a.StartedAt.After(*b.StartedAt) {
			return 1
		}
		return int(a.Sequence - b.Sequence)
	})
	return steps, nil
}

// Assistant text may arrive after the model call ends. Only the call determines
// its status and duration, but late text must still advance the stream cursor.
func mergeModelOutputs(states, outputs map[string]*traceStepState) {
	for id, output := range outputs {
		model := states[id]
		if model == nil {
			states[id] = output
			continue
		}
		if output.step.Output != nil {
			model.step.Output = output.step.Output
		}
		if payloadString(model.step.Metadata, "model_name") == "" && payloadString(output.step.Metadata, "model_name") != "" {
			model.step.Name = output.step.Name
		}
		for key, value := range output.step.Metadata {
			if _, exists := model.step.Metadata[key]; !exists && key != "duration_ms" && key != "duration_us" {
				model.step.Metadata[key] = value
			}
		}
		model.lastSequence = max(model.lastSequence, output.lastSequence)
		model.step.Sequence = max(model.step.Sequence, output.step.Sequence)
	}
}

func addInvestigationGroup(states map[string]*traceStepState, after map[string]int64) {
	groups := make(map[string][]*traceStepState)
	for _, state := range states {
		if state.step.Kind != "execution" {
			continue
		}
		if group := investigationGroup(state.step.ExecutionID); group != "" {
			groups[group] = append(groups[group], state)
		}
	}
	for groupID, branches := range groups {
		if len(branches) == 0 {
			continue
		}
		group := &traceStepState{step: TraceStep{
			ID: groupID, ExecutionID: groupID, Kind: "execution", Name: "并行调查",
			Status: "succeeded", Metadata: map[string]any{"parallel": true, "branch_count": len(branches)},
		}}
		allTerminal := true
		hasFailed := false
		hasCancelled := false
		for _, branch := range branches {
			branch.step.ParentID = groupID
			branch.step.Parallel = true
			if branch.step.StartedAt != nil && (group.step.StartedAt == nil || branch.step.StartedAt.Before(*group.step.StartedAt)) {
				group.step.StartedAt = branch.step.StartedAt
			}
			if branch.step.CompletedAt != nil && (group.step.CompletedAt == nil || branch.step.CompletedAt.After(*group.step.CompletedAt)) {
				group.step.CompletedAt = branch.step.CompletedAt
			}
			group.lastSequence += branch.lastSequence
			switch branch.step.Status {
			case "failed":
				hasFailed = true
			case "running":
				allTerminal = false
			case "cancelled":
				hasCancelled = true
			}
		}
		if !allTerminal {
			group.step.CompletedAt = nil
		}
		if !allTerminal {
			group.step.Status = "running"
		} else if hasFailed {
			group.step.Status = "failed"
		} else if hasCancelled {
			group.step.Status = "cancelled"
		}
		if group.step.StartedAt != nil && group.step.CompletedAt != nil {
			duration := max(0, group.step.CompletedAt.Sub(*group.step.StartedAt).Milliseconds())
			group.step.DurationMS = &duration
		}
		states[groupID] = group
		if after != nil {
			after[groupID] = group.lastSequence
		}
	}
}

func investigationGroup(executionID string) string {
	parts := strings.Split(executionID, ":")
	if len(parts) < 5 {
		return ""
	}
	node, err := url.QueryUnescape(parts[3])
	if err != nil || !strings.HasPrefix(node, "investigation_") {
		return ""
	}
	return strings.Join(parts[:3], ":") + ":investigations"
}

type traceStepState struct {
	step         TraceStep
	lastSequence int64
	deltas       strings.Builder
}

func traceStepKey(executionID, typ string, payload map[string]any) (string, string) {
	kind := eventKind(typ)
	iteration := payloadInt(payload, "iteration")
	callID := payloadString(payload, "call_id")
	if typ == "execution.started" || typ == "execution.completed" || typ == "execution.failed" || typ == "execution.cancelled" {
		return executionID + ":execution", ""
	}
	if kind == "skill" || kind == "expert" || typ == "knowledge.unavailable" {
		parent := executionID + ":execution"
		if iteration > 0 {
			parent = fmt.Sprintf("%s:model:%d", executionID, iteration)
		}
		return executionID + ":" + kind + ":" + typ, parent
	}
	if kind == "tool" || kind == "knowledge" {
		callID = eventCallID(payload)
		return executionID + ":" + kind + ":" + callID, executionID + ":model:" + fmt.Sprint(iteration)
	}
	if kind == "evidence" {
		evidenceID := payloadString(payload, "evidence_id")
		if evidenceID == "" && typ != "evidence.failed" {
			return "", ""
		}
		parentID := executionID + ":execution"
		if callID != "" || payloadInt(payload, "call_sequence") > 0 {
			callID = eventCallID(payload)
			parentID = executionID + ":tool:" + callID
		}
		return executionID + ":evidence:" + evidenceID, parentID
	}
	if kind == "model" || kind == "assistant" {
		if iteration > 0 {
			kind = "model"
		}
		return fmt.Sprintf("%s:%s:%d", executionID, kind, iteration), executionID + ":execution"
	}
	if strings.HasPrefix(typ, "workflow.node.") {
		nodeID := payloadString(payload, "node_id")
		if nodeID == "" {
			return "", ""
		}
		return executionID + ":workflow-node:" + nodeID, executionID + ":workflow"
	}
	if typ == "workflow.started" || typ == "workflow.waiting_approval" || kind == "workflow" && isExecutionBoundary(typ) {
		return executionID + ":workflow", ""
	}
	return "", ""
}

func updateTraceStep(state *traceStepState, typ, status string, occurred time.Time, sequence int64, payload map[string]any) {
	step := &state.step
	if step.StartedAt == nil {
		started := occurred.Add(-eventDuration(payload))
		step.StartedAt = &started
	}
	state.lastSequence = max(state.lastSequence, sequence)
	step.Sequence = max(step.Sequence, sequence)
	if typ == "workflow.started" {
		step.CompletedAt = nil
		step.DurationMS = nil
	}
	if status != "" && step.CompletedAt == nil {
		step.Status = string(status)
	}
	if terminal := eventTerminalStatus(typ, status); terminal != "" {
		step.Status = terminal
		completed := occurred
		step.CompletedAt = &completed
	}
	if value, ok := payload["arguments"]; ok {
		step.Input = value
	}
	if value, ok := payload["content"]; ok && step.Input == nil {
		step.Input = value
	}
	if value, ok := payload["output"]; ok {
		step.Output = value
	}
	if text, ok := payload["text"].(string); typ == "assistant.delta" && ok {
		state.deltas.WriteString(text)
		step.Output = state.deltas.String()
	} else if value, ok := payload["text"]; ok && (step.Output == nil || typ == "assistant.completed" || typ == "assistant.progress") {
		step.Output = value
	}
	if value, ok := payload["error"]; ok {
		step.Error = fmt.Sprint(value)
	}
	if value, ok := payload["duration_ms"].(float64); ok {
		duration := int64(value)
		step.DurationMS = &duration
	}
	if step.Kind == "model" {
		if name := payloadString(payload, "model_name"); name != "" {
			step.Name = name
		} else if step.Name == "" {
			step.Name = "模型决策"
		}
	} else if step.Kind == "causal_chain" {
		step.Name = "因果分析"
	} else if name := firstPayloadString(payload, "name", "node_name", "model_name", "tool", "detail", "id"); name != "" {
		step.Name = name
	} else if step.Name == "" {
		step.Name = map[string]string{
			"execution": "任务编排", "skill": "技能加载", "expert": "专家调查", "evidence": "证据处理", "knowledge": "知识库不可用", "tool": "工具调用",
			"workflow": "工作流",
		}[step.Kind]
		if step.Name == "" {
			step.Name = typ
		}
	}
	if callID := payloadString(payload, "call_id"); callID != "" {
		step.CallID = callID
	} else if step.Kind == "evidence" && payloadInt(payload, "call_sequence") > 0 {
		step.CallID = eventCallID(payload)
	}
	if evidenceID := payloadString(payload, "evidence_id"); evidenceID != "" {
		step.EvidenceID = evidenceID
	}
	if payloadBool(payload, "parallel") && step.Kind != "model" {
		step.Parallel = true
	}
	for key, value := range payload {
		step.Metadata[key] = value
	}
	if step.StartedAt != nil && step.CompletedAt != nil && step.DurationMS == nil {
		duration := max(0, step.CompletedAt.Sub(*step.StartedAt).Milliseconds())
		step.DurationMS = &duration
	}
}

func eventTerminalStatus(typ, status string) string {
	switch {
	case typ == "workflow.waiting_approval":
		return "waiting_approval"
	case typ == "execution.skill.skipped":
		return "skipped"
	case typ == "knowledge.unavailable":
		return "unavailable"
	case typ == "execution.skill.activated" || typ == "evidence.recorded" || typ == "execution.plan.resolved" || strings.HasSuffix(typ, ".completed"):
		return "succeeded"
	case typ == "execution.failed" || typ == "workflow.failed" || strings.HasSuffix(typ, ".failed"):
		return "failed"
	case typ == "execution.cancelled" || typ == "workflow.cancelled" || strings.HasSuffix(typ, ".cancelled"):
		return "cancelled"
	case status == "succeeded" || status == "failed" || status == "cancelled":
		return status
	default:
		return ""
	}
}

func payloadString(payload map[string]any, key string) string {
	value, _ := payload[key].(string)
	return strings.TrimSpace(value)
}

func firstPayloadString(payload map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := payloadString(payload, key); value != "" {
			return value
		}
	}
	return ""
}

func payloadInt(payload map[string]any, key string) int64 {
	switch value := payload[key].(type) {
	case float64:
		return int64(value)
	case int:
		return int64(value)
	case int64:
		return value
	case json.Number:
		parsed, _ := value.Int64()
		return parsed
	default:
		return 0
	}
}

func payloadBool(payload map[string]any, key string) bool {
	value, _ := payload[key].(bool)
	return value
}

func timePtr(value time.Time) *time.Time { return &value }

func eventDuration(payload map[string]any) time.Duration {
	return time.Duration(max(0, payloadInt(payload, "duration_us"))) * time.Microsecond
}

func isExecutionBoundary(typ string) bool {
	switch typ {
	case "execution.completed", "execution.failed", "execution.cancelled", "workflow.completed", "workflow.failed", "workflow.cancelled":
		return true
	}
	return false
}

func eventCallID(payload map[string]any) string {
	if id := payloadString(payload, "call_id"); id != "" {
		return id
	}
	if seq := payloadInt(payload, "call_sequence"); seq > 0 {
		return fmt.Sprintf("sequence-%d", seq)
	}
	return fmt.Sprintf("action-%d", payloadInt(payload, "action_index"))
}

func stepKind(typ string, payload map[string]any) string {
	if strings.HasPrefix(typ, "workflow.node.") {
		switch fmt.Sprint(payload["node_type"]) {
		case "tool":
			return "tool"
		case "retrieval":
			return "knowledge"
		}
	}
	return eventKind(typ)
}

func eventKind(typ string) string {
	switch {
	case strings.HasPrefix(typ, "assistant."):
		return "assistant"
	case strings.HasPrefix(typ, "execution.skill.") || typ == "execution.plan.resolved":
		return "skill"
	case strings.HasPrefix(typ, "expert.") || strings.HasPrefix(typ, "expert_group."):
		return "expert"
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
