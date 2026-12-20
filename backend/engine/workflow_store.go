package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/observability"
	"opsseek/backend/pagination"
)

var (
	ErrWorkflowRunNotFound = errors.New("workflow run was not found")
	ErrWorkflowRunConflict = errors.New("workflow run conflicts with existing data")
)

type WorkflowRunInput struct {
	WorkflowID      string
	WorkflowVersion int
	ExecutionID     string
	ScopeID         string
	CreatedBy       string
	Input           map[string]any
}

type WorkflowRunPatch struct {
	Status        WorkflowRunStatus
	CurrentNodeID string
	Attempt       int
	State         map[string]any
	ErrorCode     string
	ErrorMessage  string
}

type WorkflowRunStore interface {
	CreateWorkflowRun(context.Context, WorkflowRunInput) (WorkflowRun, error)
	GetWorkflowRun(context.Context, string) (WorkflowRun, error)
	ListWorkflowRuns(context.Context, string, int, *pagination.Position) ([]WorkflowRun, error)
	ClaimWorkflowRun(context.Context, WorkflowRun) (WorkflowRun, error)
	RenewWorkflowRun(context.Context, string, int) error
	CancelWorkflowRun(context.Context, string) (WorkflowRun, error)
	UpdateWorkflowRun(context.Context, string, WorkflowRunPatch) (WorkflowRun, error)
}

type PostgresWorkflowRunStore struct{ pool *pgxpool.Pool }

func NewPostgresWorkflowRunStore(pool *pgxpool.Pool) *PostgresWorkflowRunStore {
	return &PostgresWorkflowRunStore{pool: pool}
}

const workflowRunColumns = `id::text, workflow_resource_id::text, workflow_version, execution_id, scope_id::text, COALESCE(created_by::text,''), status, current_node_id, attempt, input, state, error_code, error_message, created_at, updated_at, completed_at`
const workflowRunSelect = `SELECT ` + workflowRunColumns + ` FROM ai_workflow_runs`

func (s *PostgresWorkflowRunStore) CreateWorkflowRun(ctx context.Context, input WorkflowRunInput) (WorkflowRun, error) {
	if s == nil || s.pool == nil {
		return WorkflowRun{}, errors.New("workflow run store is unavailable")
	}
	input.WorkflowID, input.ExecutionID, input.ScopeID = strings.TrimSpace(input.WorkflowID), strings.TrimSpace(input.ExecutionID), strings.TrimSpace(input.ScopeID)
	if input.WorkflowID == "" || input.ExecutionID == "" || input.ScopeID == "" || input.WorkflowVersion < 1 {
		return WorkflowRun{}, fmt.Errorf("%w: workflow_id, scope_id, execution_id and positive version are required", ErrWorkflowInvalid)
	}
	encoded, err := json.Marshal(input.Input)
	if err != nil {
		return WorkflowRun{}, fmt.Errorf("%w: workflow input is not JSON", ErrWorkflowInvalid)
	}
	var id string
	err = s.pool.QueryRow(ctx, `INSERT INTO ai_workflow_runs(workflow_resource_id,workflow_version,execution_id,scope_id,input,created_by) SELECT $1::text,$2,$3,$4::text,$5::jsonb,$6::text FROM resources WHERE id=$1::text AND scope_id=$4::text AND kind='Workflow' AND deleted_at IS NULL RETURNING id::text`, input.WorkflowID, input.WorkflowVersion, input.ExecutionID, input.ScopeID, encoded, nullableUUID(input.CreatedBy)).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return WorkflowRun{}, ErrWorkflowRunConflict
		}
		return WorkflowRun{}, fmt.Errorf("create workflow run: %w", err)
	}
	return s.GetWorkflowRun(ctx, id)
}

func nullableUUID(value string) any {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return value
}

func (s *PostgresWorkflowRunStore) GetWorkflowRun(ctx context.Context, id string) (WorkflowRun, error) {
	var run WorkflowRun
	var input, state []byte
	var completed *time.Time
	err := s.pool.QueryRow(ctx, workflowRunSelect+` WHERE id=$1::text`, strings.TrimSpace(id)).Scan(&run.ID, &run.WorkflowID, &run.WorkflowVersion, &run.ExecutionID, &run.ScopeID, &run.CreatedBy, &run.Status, &run.CurrentNodeID, &run.Attempt, &input, &state, &run.ErrorCode, &run.ErrorMessage, &run.CreatedAt, &run.UpdatedAt, &completed)
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkflowRun{}, ErrWorkflowRunNotFound
	}
	if err != nil {
		return WorkflowRun{}, fmt.Errorf("get workflow run: %w", err)
	}
	run.CompletedAt = completed
	_ = json.Unmarshal(input, &run.Input)
	_ = json.Unmarshal(state, &run.State)
	return run, nil
}

func (s *PostgresWorkflowRunStore) ListWorkflowRuns(ctx context.Context, workflowID string, limit int, before *pagination.Position) ([]WorkflowRun, error) {
	at, id := before.Values()
	rows, err := s.pool.Query(ctx, workflowRunSelect+` WHERE workflow_resource_id=$1::text AND ($3::timestamptz IS NULL OR (created_at,id)<($3,$4)) ORDER BY created_at DESC,id DESC LIMIT $2`, strings.TrimSpace(workflowID), limit, at, id)
	if err != nil {
		return nil, fmt.Errorf("list workflow runs: %w", err)
	}
	defer rows.Close()
	items := make([]WorkflowRun, 0)
	for rows.Next() {
		var run WorkflowRun
		var input, state []byte
		if err := rows.Scan(&run.ID, &run.WorkflowID, &run.WorkflowVersion, &run.ExecutionID, &run.ScopeID, &run.CreatedBy, &run.Status, &run.CurrentNodeID, &run.Attempt, &input, &state, &run.ErrorCode, &run.ErrorMessage, &run.CreatedAt, &run.UpdatedAt, &run.CompletedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(input, &run.Input)
		_ = json.Unmarshal(state, &run.State)
		items = append(items, run)
	}
	return items, rows.Err()
}

// Every successful claim increments attempt. Only that attempt can renew or checkpoint.
const workflowLease = 30 * time.Second

func scanWorkflowUpdate(row pgx.Row) (WorkflowRun, error) {
	var run WorkflowRun
	err := row.Scan(&run.ID, &run.WorkflowID, &run.WorkflowVersion, &run.ExecutionID, &run.ScopeID, &run.CreatedBy, &run.Status, &run.CurrentNodeID, &run.Attempt, &run.Input, &run.State, &run.ErrorCode, &run.ErrorMessage, &run.CreatedAt, &run.UpdatedAt, &run.CompletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkflowRun{}, ErrWorkflowRunConflict
	}
	return run, err
}

func (s *PostgresWorkflowRunStore) ClaimWorkflowRun(ctx context.Context, expected WorkflowRun) (WorkflowRun, error) {
	run, err := scanWorkflowUpdate(s.pool.QueryRow(ctx, `UPDATE ai_workflow_runs
 SET status='running', attempt=attempt+1, lease_until=clock_timestamp()+$4*interval '1 second'
 WHERE id=$1 AND attempt=$2 AND status=$3 AND workflow_resource_id=$5 AND workflow_version=$6
 AND (status IN ('pending','queued','waiting_approval') OR (status='running' AND (lease_until IS NULL OR lease_until<=clock_timestamp())))
	RETURNING `+workflowRunColumns, expected.ID, expected.Attempt, expected.Status, workflowLease.Seconds(), expected.WorkflowID, expected.WorkflowVersion))
	if err == nil && run.Attempt > 1 {
		observability.RecordLeaseRecovery(ctx, "workflow")
	}
	return run, err
}

func (s *PostgresWorkflowRunStore) RenewWorkflowRun(ctx context.Context, id string, attempt int) error {
	tag, err := s.pool.Exec(ctx, `UPDATE ai_workflow_runs SET lease_until=clock_timestamp()+$3*interval '1 second'
 WHERE id=$1 AND attempt=$2 AND status='running' AND lease_until>clock_timestamp()`, id, attempt, workflowLease.Seconds())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrWorkflowRunConflict
	}
	return nil
}

func (s *PostgresWorkflowRunStore) CancelWorkflowRun(ctx context.Context, id string) (WorkflowRun, error) {
	return scanWorkflowUpdate(s.pool.QueryRow(ctx, `UPDATE ai_workflow_runs SET status='cancelled',lease_until=NULL,completed_at=now()
 WHERE id=$1 AND status IN ('pending','queued','running','waiting_approval') RETURNING `+workflowRunColumns, id))
}

func (s *PostgresWorkflowRunStore) UpdateWorkflowRun(ctx context.Context, id string, patch WorkflowRunPatch) (WorkflowRun, error) {
	if !validWorkflowTransition(WorkflowRunRunning, patch.Status) {
		return WorkflowRun{}, ErrWorkflowInvalid
	}
	return scanWorkflowUpdate(s.pool.QueryRow(ctx, `UPDATE ai_workflow_runs
 SET status=$2,current_node_id=$3,state=COALESCE($5::jsonb,state),error_code=$6,error_message=$7,
 completed_at=CASE WHEN $2 IN ('succeeded','failed','cancelled') THEN now() END,
 lease_until=CASE WHEN $2='running' THEN lease_until END
 WHERE id=$1 AND attempt=$4 AND status='running' AND lease_until>clock_timestamp()
 RETURNING `+workflowRunColumns, id, patch.Status, patch.CurrentNodeID, patch.Attempt, patch.State, patch.ErrorCode, patch.ErrorMessage))
}

// QueueWorkflowRun records an explicit start/resume. Approving a node persists
// that decision before publication, so a crash cannot lose the approval.
func (s *PostgresWorkflowRunStore) QueueWorkflowRun(ctx context.Context, expected WorkflowRun) (WorkflowRun, error) {
	return scanWorkflowUpdate(s.pool.QueryRow(ctx, `UPDATE ai_workflow_runs
 SET status='queued', state=CASE WHEN status='waiting_approval' THEN
 jsonb_set(state,'{completed_nodes}',COALESCE(state->'completed_nodes','{}'::jsonb)||jsonb_build_object(current_node_id,true)) ELSE state END
 WHERE id=$1 AND attempt=$2 AND status=$3 AND status IN ('pending','waiting_approval')
 RETURNING `+workflowRunColumns, expected.ID, expected.Attempt, expected.Status))
}

func (s *PostgresWorkflowRunStore) FailQueuedWorkflowRun(ctx context.Context, run WorkflowRun, message string) error {
	_, err := s.pool.Exec(ctx, `UPDATE ai_workflow_runs SET status='failed',error_code='execution_precondition',error_message=$3,completed_at=now(),lease_until=NULL
 WHERE id=$1 AND attempt=$2 AND (status='queued' OR (status='running' AND (lease_until IS NULL OR lease_until<=clock_timestamp())))`, run.ID, run.Attempt, message)
	return err
}
