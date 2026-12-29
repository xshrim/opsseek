package inspection

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"opsseek/backend/authorization"
	"opsseek/backend/capability"
	"opsseek/backend/observability"
)

func (s *store) ClaimJob(ctx context.Context, id, owner string, lease time.Duration) (Job, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Job{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var job Job
	var expired, deleted bool
	err = tx.QueryRow(ctx, `SELECT j.id,j.run_id,j.attempt,j.max_attempts,j.status='leased',t.deleted_at IS NOT NULL
 FROM inspection_jobs j JOIN inspection_runs r ON r.id=j.run_id LEFT JOIN inspection_tasks t ON t.id=r.task_id
 WHERE j.id=$1 AND ((j.status='queued' AND j.available_at<=now()) OR (j.status='leased' AND j.lease_expires_at<=now()))
 FOR UPDATE OF j SKIP LOCKED`, id).Scan(&job.ID, &job.RunID, &job.Attempt, &job.MaxAttempts, &expired, &deleted)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, false, tx.Commit(ctx)
	}
	if err != nil {
		return Job{}, false, mapError(err)
	}
	claimed := !deleted && job.Attempt < job.MaxAttempts
	if expired || !claimed {
		if err = closeUnfinishedTargets(ctx, tx, job.RunID, deleted); err != nil {
			return Job{}, false, err
		}
	}
	if expired {
		if err = saveAttempt(ctx, tx, job, ExecutionResult{}, "lease_expired"); err != nil {
			return Job{}, false, err
		}
	}
	if !claimed {
		status, code, message := RunFailed, "lease_expired", "巡检执行租约已过期，重试次数已用尽"
		if deleted {
			status, code, message = RunCancelled, "task_deleted", "巡检任务已删除"
		}
		if _, err = tx.Exec(ctx, `UPDATE inspection_jobs SET status='failed',lease_owner='',lease_expires_at=NULL,completed_at=now(),updated_at=now(),error_code=$2,error_message=$3 WHERE id=$1`, id, code, message); err != nil {
			return Job{}, false, err
		}
		if _, err = tx.Exec(ctx, `UPDATE inspection_runs SET status=$2,completed_at=now(),updated_at=now(),error_code=$3,error_message=$4,notification_requested=false,
 report_attempt=NULL,report_markdown='',unchecked='{}',execution_ids='{}',evidence_ids='{}',partial=false WHERE id=$1`, job.RunID, status, code, message); err != nil {
			return Job{}, false, err
		}
	} else {
		job.Attempt++
		job.LeaseOwner = owner
		if _, err = tx.Exec(ctx, `UPDATE inspection_jobs SET status='leased',attempt=$2,lease_owner=$3,lease_expires_at=clock_timestamp()+$4::interval,heartbeat_at=now(),updated_at=now() WHERE id=$1`, id, job.Attempt, owner, lease.String()); err != nil {
			return Job{}, false, err
		}
		if job.Attempt > 1 {
			if _, err = tx.Exec(ctx, `UPDATE inspection_run_targets SET status='pending',error_code='',execution_id='',evidence_ids='{}',tool_calls=0,updated_at=now() WHERE run_id=$1`, job.RunID); err != nil {
				return Job{}, false, err
			}
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return Job{}, false, err
	}
	if expired {
		observability.RecordLeaseRecovery(ctx, "inspection")
	}
	if !claimed {
		return Job{}, false, nil
	}
	return job, true, nil
}
func (s *store) Heartbeat(ctx context.Context, job Job, lease time.Duration) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE inspection_jobs SET heartbeat_at=now(),lease_expires_at=now()+$4::interval,updated_at=now()
		WHERE id=$1 AND lease_owner=$2 AND attempt=$3 AND status='leased' AND lease_expires_at>clock_timestamp()`, job.ID, job.LeaseOwner, job.Attempt, lease.String())
	return tag.RowsAffected() == 1, mapError(err)
}

func lockJob(ctx context.Context, tx pgx.Tx, job Job) (int, int, error) {
	var attempt, maxAttempts int
	err := tx.QueryRow(ctx, `SELECT attempt,max_attempts FROM inspection_jobs WHERE id=$1 AND run_id=$2
		AND lease_owner=$3 AND attempt=$4 AND status='leased' AND lease_expires_at>clock_timestamp() FOR UPDATE`,
		job.ID, job.RunID, job.LeaseOwner, job.Attempt).Scan(&attempt, &maxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, ErrConflict
	}
	return attempt, maxAttempts, err
}

func (s *store) GetRun(ctx context.Context, id string) (Run, Task, []string, error) {
	var run Run
	var taskRaw []byte
	err := s.pool.QueryRow(ctx, `SELECT id::text,COALESCE(task_id::text,''),scope_id::text,trigger,COALESCE(triggered_by,''),status,window_start,report_markdown,result_level,notification_requested,notification_reason,unchecked,tool_call_count,total_tokens,partial,error_code,error_message,started_at,completed_at,execution_ids,evidence_ids,coalesce(report_attempt,0),task_snapshot FROM inspection_runs WHERE id=$1::text`, id).Scan(&run.ID, &run.TaskID, &run.ScopeID, &run.Trigger, &run.TriggeredBy, &run.Status, &run.WindowStart, &run.ReportMarkdown, &run.ResultLevel, &run.NotificationRequested, &run.NotificationReason, &run.Unchecked, &run.ToolCallCount, &run.TotalTokens, &run.Partial, &run.ErrorCode, &run.ErrorMessage, &run.StartedAt, &run.CompletedAt, &run.ExecutionIDs, &run.EvidenceIDs, &run.ReportAttempt, &taskRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, Task{}, nil, ErrNotFound
	}
	if err != nil {
		return Run{}, Task{}, nil, mapError(err)
	}
	var snapshot runSnapshot
	if err := json.Unmarshal(taskRaw, &snapshot); err != nil {
		return Run{}, Task{}, nil, err
	}
	task := snapshot.Task
	run.Applications = snapshot.Applications
	if run.ReportAttempt > 0 && len(run.EvidenceIDs) > 0 && (run.Status == RunQueued || run.Status == RunRunning) {
		err = s.pool.QueryRow(ctx, `SELECT jsonb_agg(jsonb_build_object('id',id,'resource_id',resource_id,'knowledge_base_id',knowledge_base_id))
 FROM engine_execution_evidence WHERE id=ANY($1) AND execution_id=ANY($2)`, run.EvidenceIDs, run.ExecutionIDs).Scan(&run.ReportEvidence)
		if err != nil {
			return Run{}, Task{}, nil, mapError(err)
		}
	}
	targetStates, err := s.listRunTargets(ctx, []string{id})
	if err != nil {
		return Run{}, Task{}, nil, err
	}
	run.TargetStates = targetStates[id]
	targets := make([]string, 0, len(run.TargetStates))
	for _, state := range run.TargetStates {
		targets = append(targets, state.ResourceID)
	}
	return run, task, targets, nil
}
func (s *store) StartRun(ctx context.Context, job Job) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, _, err := lockJob(ctx, tx, job); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE inspection_runs SET status='running',started_at=COALESCE(started_at,now()),updated_at=now() WHERE id=$1::text AND status IN ('queued','running')`, job.RunID)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return tx.Commit(ctx)
}

func (s *store) CompleteRun(ctx context.Context, job Job, result ExecutionResult, runErr error) error {
	runID := job.RunID
	if errors.Is(runErr, authorization.ErrForbidden) || errors.Is(runErr, authorization.ErrInvalidSubject) {
		result.ReportMarkdown = ""
		result.Unchecked = nil
		result.AllowPreviousReport = false
		runErr = authorization.ErrForbidden
	}
	if !validResultLevel(result.ResultLevel) {
		result.ResultLevel = ResultWarning
		if runErr == nil {
			runErr = errors.New("invalid inspection result level")
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = capability.Lock(ctx, tx); err != nil {
		return err
	}
	attempt, maxAttempts, err := lockJob(ctx, tx, job)
	if err != nil {
		return err
	}
	var taskDeleted bool
	var trigger string
	if err := tx.QueryRow(ctx, `SELECT r.trigger,t.deleted_at IS NOT NULL FROM inspection_runs r LEFT JOIN inspection_tasks t ON t.id=r.task_id WHERE r.id=$1`, runID).Scan(&trigger, &taskDeleted); err != nil {
		return err
	}
	if err := persistTargetStates(ctx, tx, runID, result.TargetStates); err != nil {
		return err
	}
	if runErr == nil && (result.Partial || strings.TrimSpace(result.ReportMarkdown) == "") {
		runErr = errors.New("inspection report is empty or incomplete")
	}
	status := RunSucceeded
	if runErr != nil {
		status = RunFailed
	}
	if errors.Is(runErr, context.Canceled) {
		status = RunCancelled
	}
	partial := result.Partial || runErr != nil && (strings.TrimSpace(result.ReportMarkdown) != "" || len(result.EvidenceIDs) > 0)
	retrying := runErr != nil && !errors.Is(runErr, authorization.ErrForbidden) && !IsInvalid(runErr) && attempt < maxAttempts && !taskDeleted && !errors.Is(runErr, context.Canceled)
	if retrying {
		status = RunQueued
	}
	if err = closeUnfinishedTargets(ctx, tx, runID, errors.Is(runErr, context.Canceled)); err != nil {
		return err
	}
	if err = saveAttempt(ctx, tx, job, result, errorCode(runErr)); err != nil {
		return err
	}
	if strings.TrimSpace(result.ReportMarkdown) != "" {
		result.ReportAttempt = attempt
	}
	if attempt > 1 {
		previous, err := loadPreviousExecutionResult(ctx, tx, runID)
		if err != nil {
			return err
		}
		result = mergeExecutionAttempt(previous, result, runErr == nil)
		partial = partial || runErr != nil && strings.TrimSpace(result.ReportMarkdown) != ""
	}
	if runErr != nil {
		result.ResultLevel = MaxResultLevel(result.ResultLevel, ResultWarning)
		result.NotificationRequested = false
		if strings.TrimSpace(result.NotificationReason) == "" {
			result.NotificationReason = errorText(runErr)
		}
	}
	completedAtSQL := "now()"
	if retrying {
		completedAtSQL = "NULL"
	}
	updateRunSQL := `UPDATE inspection_runs SET status=$2,report_attempt=NULLIF($15::integer,0),report_markdown=$3,result_level=$4,notification_requested=$5,notification_reason=$6,unchecked=COALESCE($14::text[],'{}'),tool_call_count=$7,total_tokens=$8,partial=$9,error_code=$10,error_message=$11,execution_ids=COALESCE($12::text[], '{}'),evidence_ids=COALESCE($13::text[], '{}'),completed_at=` + completedAtSQL + `,updated_at=now() WHERE id=$1::text`
	tag, err := tx.Exec(ctx, updateRunSQL, runID, status, result.ReportMarkdown, result.ResultLevel, result.NotificationRequested, result.NotificationReason, result.ToolCallCount, result.TotalTokens, partial, errorCode(runErr), errorText(runErr), result.ExecutionIDs, result.EvidenceIDs, result.Unchecked, result.ReportAttempt)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	if retrying {
		delay := time.Duration(1<<(attempt-1)) * time.Second
		if _, err := tx.Exec(ctx, `UPDATE inspection_jobs SET status='queued',lease_owner='',lease_expires_at=NULL,heartbeat_at=NULL,available_at=now()+$2::interval,error_code=$3,error_message=$4,updated_at=now() WHERE id=$1`, job.ID, delay.String(), errorCode(runErr), errorText(runErr)); err != nil {
			return mapError(err)
		}
		return tx.Commit(ctx)
	}
	jobStatus := "succeeded"
	if runErr != nil {
		jobStatus = "failed"
	}
	if _, err := tx.Exec(ctx, `UPDATE inspection_jobs SET status=$2,completed_at=now(),lease_expires_at=NULL,error_code=$3,error_message=$4,updated_at=now() WHERE id=$1`, job.ID, jobStatus, errorCode(runErr), errorText(runErr)); err != nil {
		return mapError(err)
	}
	if trigger != "schedule" || !result.NotificationRequested {
		return tx.Commit(ctx)
	}
	if err := s.createRunNotifications(ctx, tx, runID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func persistTargetStates(ctx context.Context, tx pgx.Tx, runID string, states []TargetState) error {
	if len(states) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `WITH updates AS (
 SELECT *,status='succeeded' AND (coalesce(cardinality(evidence_ids),0)=0 OR coalesce(execution_id,'')='') AS missing
 FROM jsonb_to_recordset($2) AS x(resource_id text,status text,tool_calls int,error_code text,execution_id text,evidence_ids text[])
 )
 UPDATE inspection_run_targets t SET status=CASE WHEN u.missing THEN 'failed' ELSE u.status END,
 tool_calls=t.tool_calls+u.tool_calls,error_code=CASE WHEN u.missing THEN 'missing_evidence' ELSE coalesce(u.error_code,'') END,
 execution_id=coalesce(u.execution_id,''),evidence_ids=coalesce(u.evidence_ids,'{}'),updated_at=now()
 FROM updates u WHERE t.run_id=$1 AND t.resource_id=u.resource_id`, runID, states)
	return mapError(err)
}
func closeUnfinishedTargets(ctx context.Context, tx pgx.Tx, runID string, cancelled bool) error {
	status, code := "not_checked", ""
	if cancelled {
		status, code = "cancelled", "cancelled"
	}
	_, err := tx.Exec(ctx, `UPDATE inspection_run_targets SET status=$2,error_code=$3,updated_at=now() WHERE run_id=$1 AND status='pending'`, runID, status, code)
	return mapError(err)
}

func saveAttempt(ctx context.Context, tx pgx.Tx, job Job, result ExecutionResult, code string) error {
	// Snapshot the normalized rows, including missing evidence and unchecked targets.
	_, err := tx.Exec(ctx, `INSERT INTO inspection_attempts(run_id,attempt,error_code,target_states,execution_ids,evidence_ids,tool_call_count,total_tokens,result_level,unchecked)
 SELECT $1,$2,$3,coalesce(jsonb_agg(jsonb_build_object('resource_id',resource_id,'status',status,'tool_calls',tool_calls,'error_code',error_code,'execution_id',execution_id,'evidence_ids',evidence_ids) ORDER BY resource_id),'[]'),
 coalesce($4::text[],'{}'),coalesce($5::text[],'{}'),$6,$7,$8,coalesce($9::text[],'{}') FROM inspection_run_targets WHERE run_id=$1`,
		job.RunID, job.Attempt, code, result.ExecutionIDs, result.EvidenceIDs, result.ToolCallCount, result.TotalTokens, result.ResultLevel, result.Unchecked)
	return mapError(err)
}

func loadPreviousExecutionResult(ctx context.Context, tx pgx.Tx, runID string) (ExecutionResult, error) {
	var result ExecutionResult
	err := tx.QueryRow(ctx, `SELECT coalesce(report_attempt,0),unchecked,report_markdown,result_level,tool_call_count,total_tokens,execution_ids,evidence_ids FROM inspection_runs WHERE id=$1`, runID).
		Scan(&result.ReportAttempt, &result.Unchecked, &result.ReportMarkdown, &result.ResultLevel, &result.ToolCallCount, &result.TotalTokens, &result.ExecutionIDs, &result.EvidenceIDs)
	return result, err
}

func mergeExecutionAttempt(previous, current ExecutionResult, successful bool) ExecutionResult {
	current.ToolCallCount += previous.ToolCallCount
	current.TotalTokens += previous.TotalTokens
	if successful {
		return current
	}
	if current.AllowPreviousReport && strings.TrimSpace(current.ReportMarkdown) == "" && previous.ReportAttempt > 0 {
		current.ReportMarkdown, current.ReportAttempt = previous.ReportMarkdown, previous.ReportAttempt
		current.Unchecked, current.ExecutionIDs, current.EvidenceIDs = previous.Unchecked, previous.ExecutionIDs, previous.EvidenceIDs
	}
	current.ResultLevel = MaxResultLevel(previous.ResultLevel, current.ResultLevel)
	current.NotificationRequested = false
	return current
}
