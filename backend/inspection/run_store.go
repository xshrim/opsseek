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
	err = tx.QueryRow(ctx, `WITH next AS (SELECT id FROM inspection_jobs WHERE id=$3 AND ((status='queued' AND available_at<=now()) OR (status='leased' AND lease_expires_at<now())) ORDER BY available_at,id FOR UPDATE SKIP LOCKED LIMIT 1) UPDATE inspection_jobs job SET status='leased',attempt=attempt+1,lease_owner=$1,lease_expires_at=now()+$2::interval,heartbeat_at=now(),updated_at=now() FROM next WHERE job.id=next.id RETURNING job.id::text,job.run_id::text,job.lease_owner,job.attempt,job.max_attempts`, owner, lease.String(), id).Scan(&job.ID, &job.RunID, &job.LeaseOwner, &job.Attempt, &job.MaxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, false, tx.Commit(ctx)
	}
	if err != nil {
		return Job{}, false, mapError(err)
	}
	if job.Attempt > 1 {
		observability.RecordLeaseRecovery(ctx, "inspection")
	}
	return job, true, tx.Commit(ctx)
}
func (s *store) Heartbeat(ctx context.Context, job Job, lease time.Duration) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE inspection_jobs SET heartbeat_at=now(),lease_expires_at=now()+$4::interval,updated_at=now()
		WHERE id=$1 AND lease_owner=$2 AND attempt=$3 AND status='leased' AND lease_expires_at>now()`, job.ID, job.LeaseOwner, job.Attempt, lease.String())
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
	err := s.pool.QueryRow(ctx, `SELECT id::text,COALESCE(task_id::text,''),scope_id::text,trigger,COALESCE(triggered_by,''),status,window_start,window_end,report_markdown,result_level,notification_requested,notification_reason,unchecked,tool_call_count,total_tokens,partial,error_code,error_message,started_at,completed_at,execution_ids,evidence_ids,task_snapshot FROM inspection_runs WHERE id=$1::text`, id).Scan(&run.ID, &run.TaskID, &run.ScopeID, &run.Trigger, &run.TriggeredBy, &run.Status, &run.WindowStart, &run.WindowEnd, &run.ReportMarkdown, &run.ResultLevel, &run.NotificationRequested, &run.NotificationReason, &run.Unchecked, &run.ToolCallCount, &run.TotalTokens, &run.Partial, &run.ErrorCode, &run.ErrorMessage, &run.StartedAt, &run.CompletedAt, &run.ExecutionIDs, &run.EvidenceIDs, &taskRaw)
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
	// Only timeout_seconds survives the JSON snapshot.
	task.Timeout = time.Duration(task.TimeoutSeconds) * time.Second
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
	if _, err := tx.Exec(ctx, `UPDATE inspection_run_targets SET status='pending',error_code='',execution_id='',evidence_ids='{}',tool_calls=0,updated_at=now() WHERE run_id=$1::text`, job.RunID); err != nil {
		return mapError(err)
	}
	return tx.Commit(ctx)
}

func (s *store) CompleteRun(ctx context.Context, job Job, result ExecutionResult, runErr error) error {
	runID := job.RunID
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
	} else {
		if err := closeUnfinishedTargets(ctx, tx, runID, errors.Is(runErr, context.Canceled)); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO inspection_attempts(run_id,attempt,report_markdown,error_code) VALUES($1,$2,$3,$4)`, runID, attempt, result.ReportMarkdown, errorCode(runErr)); err != nil {
		return mapError(err)
	}
	if attempt > 1 {
		previous, err := loadPreviousExecutionResult(ctx, tx, runID)
		if err != nil {
			return err
		}
		if errors.Is(runErr, authorization.ErrForbidden) {
			previous.ReportMarkdown = ""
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
	if trigger == "manual" {
		result.NotificationRequested = false
		result.NotificationReason = "手动试运行不通知"
	}
	completedAtSQL := "now()"
	if retrying {
		completedAtSQL = "NULL"
	}
	updateRunSQL := `UPDATE inspection_runs SET status=$2,report_markdown=$3,result_level=$4,notification_requested=$5,notification_reason=$6,unchecked=COALESCE($14::text[],'{}'),tool_call_count=$7,total_tokens=$8,partial=$9,error_code=$10,error_message=$11,execution_ids=COALESCE($12::text[], '{}'),evidence_ids=COALESCE($13::text[], '{}'),completed_at=` + completedAtSQL + `,updated_at=now() WHERE id=$1::text`
	tag, err := tx.Exec(ctx, updateRunSQL, runID, status, result.ReportMarkdown, result.ResultLevel, result.NotificationRequested, result.NotificationReason, result.ToolCallCount, result.TotalTokens, partial, errorCode(runErr), errorText(runErr), result.ExecutionIDs, result.EvidenceIDs, result.Unchecked)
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
	_, err := tx.Exec(ctx, `UPDATE inspection_run_targets SET status=$2,error_code=$3,updated_at=now() WHERE run_id=$1 AND status IN ('pending','running')`, runID, status, code)
	return mapError(err)
}

func loadPreviousExecutionResult(ctx context.Context, tx pgx.Tx, runID string) (ExecutionResult, error) {
	var result ExecutionResult
	err := tx.QueryRow(ctx, `SELECT report_markdown,result_level,tool_call_count,total_tokens,execution_ids,evidence_ids FROM inspection_runs WHERE id=$1`, runID).
		Scan(&result.ReportMarkdown, &result.ResultLevel, &result.ToolCallCount, &result.TotalTokens, &result.ExecutionIDs, &result.EvidenceIDs)
	return result, err
}

func mergeExecutionAttempt(previous, current ExecutionResult, successful bool) ExecutionResult {
	current.ToolCallCount += previous.ToolCallCount
	current.TotalTokens += previous.TotalTokens
	current.ExecutionIDs = distinctIDs(append(previous.ExecutionIDs, current.ExecutionIDs...))
	current.EvidenceIDs = distinctIDs(append(previous.EvidenceIDs, current.EvidenceIDs...))
	if successful {
		return current
	}
	if strings.TrimSpace(current.ReportMarkdown) == "" {
		current.ReportMarkdown = previous.ReportMarkdown
	}
	current.ResultLevel = MaxResultLevel(previous.ResultLevel, current.ResultLevel)
	current.NotificationRequested = false
	return current
}
