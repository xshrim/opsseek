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
	"opsseek/backend/engine"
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
	ownerRequest := engine.Request{Purpose: engine.PurposeInspection}
	err = tx.QueryRow(ctx, `SELECT j.id,j.run_id,j.attempt,j.max_attempts,j.status='leased',t.deleted_at IS NOT NULL,r.scope_id,
 coalesce(CASE WHEN r.trigger='schedule' THEN r.task_snapshot->>'updated_by' ELSE r.triggered_by END,'')
 FROM inspection_jobs j JOIN inspection_runs r ON r.id=j.run_id LEFT JOIN inspection_tasks t ON t.id=r.task_id
 WHERE j.id=$1 AND ((j.status='queued' AND j.available_at<=now()) OR (j.status='leased' AND j.lease_expires_at<=now()))
 FOR UPDATE OF j SKIP LOCKED`, id).Scan(&job.ID, &job.RunID, &job.Attempt, &job.MaxAttempts, &expired, &deleted, &ownerRequest.ScopeID, &ownerRequest.ActorID)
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
		usage, recoverErr := engine.RecoverAttempt(ctx, tx, ownerRequest, job.RunID, job.Attempt)
		if recoverErr != nil {
			return Job{}, false, recoverErr
		}
		result := ExecutionResult{ExecutionIDs: usage.ExecutionIDs, TotalTokens: usage.TotalTokens, ToolCallCount: usage.ToolCallCount, Estimated: usage.Estimated}
		if err = saveAttempt(ctx, tx, job, result, "lease_expired"); err != nil {
			return Job{}, false, err
		}
		if _, err = tx.Exec(ctx, `UPDATE inspection_runs SET total_tokens=total_tokens+$2,tool_call_count=tool_call_count+$3,estimated=estimated OR $4 WHERE id=$1`, job.RunID, usage.TotalTokens, usage.ToolCallCount, usage.Estimated); err != nil {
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
		if _, err = tx.Exec(ctx, `UPDATE inspection_runs SET status=$2,completed_at=now(),updated_at=now(),error_code=$3,error_message=$4,
 report_attempt=NULL,evidence='',knowledge='',reason='',content='',unchecked='{}',execution_ids='{}',evidence_ids='{}',partial=false WHERE id=$1`, job.RunID, status, code, message); err != nil {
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
	err := s.pool.QueryRow(ctx, `SELECT id::text,COALESCE(task_id::text,''),scope_id::text,trigger,COALESCE(triggered_by,''),status,window_start,content,evidence,knowledge,reason,result_level,unchecked,tool_call_count,total_tokens,estimated,partial,error_code,error_message,started_at,completed_at,execution_ids,evidence_ids,coalesce(report_attempt,0),task_snapshot FROM inspection_runs WHERE id=$1::text`, id).Scan(&run.ID, &run.TaskID, &run.ScopeID, &run.Trigger, &run.TriggeredBy, &run.Status, &run.WindowStart, &run.Content, &run.Evidence, &run.Knowledge, &run.Reason, &run.ResultLevel, &run.Unchecked, &run.ToolCallCount, &run.TotalTokens, &run.Estimated, &run.Partial, &run.ErrorCode, &run.ErrorMessage, &run.StartedAt, &run.CompletedAt, &run.ExecutionIDs, &run.EvidenceIDs, &run.ReportAttempt, &taskRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, Task{}, nil, ErrNotFound
	}
	if err != nil {
		return Run{}, Task{}, nil, mapError(err)
	}
	var snapshot runSnapshot
	run.Content = engine.InspectionText(run.Content)
	if err := json.Unmarshal(taskRaw, &snapshot); err != nil {
		return Run{}, Task{}, nil, err
	}
	task := snapshot.Task
	if task.ExpertGroupID != "" {
		run.Collaboration = task.Collaboration
	}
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
		result.Content = ""
		result.Evidence, result.Knowledge, result.Reason = "", "", ""
		result.Unchecked = nil
		result.AllowPreviousReport = false
		runErr = authorization.ErrForbidden
	}
	if !ValidResultLevel(result.ResultLevel) {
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
	if runErr == nil && (result.Partial || strings.TrimSpace(result.Content) == "") {
		runErr = errors.New("inspection report is empty or incomplete")
	}
	status := RunSucceeded
	if runErr != nil {
		status = RunFailed
	}
	if errors.Is(runErr, context.Canceled) {
		status = RunCancelled
	}
	partial := result.Partial || runErr != nil && (strings.TrimSpace(result.Content) != "" || len(result.EvidenceIDs) > 0)
	if result.BudgetExhausted && runErr != nil && !errors.Is(runErr, authorization.ErrForbidden) && !errors.Is(runErr, context.Canceled) {
		runErr = errors.Join(errBudgetExhausted, runErr)
	}
	retrying := runErr != nil && !errors.Is(runErr, errBudgetExhausted) && !errors.Is(runErr, authorization.ErrForbidden) && !IsInvalid(runErr) && attempt < maxAttempts && !taskDeleted && !errors.Is(runErr, context.Canceled)
	if retrying {
		status = RunQueued
	}
	if err = closeUnfinishedTargets(ctx, tx, runID, errors.Is(runErr, context.Canceled)); err != nil {
		return err
	}
	if err = saveAttempt(ctx, tx, job, result, errorCode(runErr)); err != nil {
		return err
	}
	if strings.TrimSpace(result.Content) != "" {
		result.ReportAttempt = attempt
	}
	if attempt > 1 {
		previous, err := loadPreviousExecutionResult(ctx, tx, runID)
		if err != nil {
			return err
		}
		result = mergeExecutionAttempt(previous, result, runErr == nil)
		partial = partial || runErr != nil && strings.TrimSpace(result.Content) != ""
	}
	if runErr != nil {
		result.ResultLevel = MaxResultLevel(result.ResultLevel, ResultWarning)
	}
	completedAtSQL := "now()"
	if retrying {
		completedAtSQL = "NULL"
	}
	updateRunSQL := `UPDATE inspection_runs SET status=$2,report_attempt=NULLIF($13::integer,0),content=$3,evidence=$14,knowledge=$15,reason=$16,result_level=$4,unchecked=COALESCE($12::text[],'{}'),tool_call_count=$5,total_tokens=$6,estimated=$17,partial=$7,error_code=$8,error_message=$9,execution_ids=COALESCE($10::text[], '{}'),evidence_ids=COALESCE($11::text[], '{}'),completed_at=` + completedAtSQL + `,updated_at=now() WHERE id=$1::text`
	tag, err := tx.Exec(ctx, updateRunSQL, runID, status, result.Content, result.ResultLevel, result.ToolCallCount, result.TotalTokens, partial, errorCode(runErr), errorText(runErr), result.ExecutionIDs, result.EvidenceIDs, result.Unchecked, result.ReportAttempt, result.Evidence, result.Knowledge, result.Reason, result.Estimated)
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
	if trigger != "schedule" || status != RunSucceeded {
		return tx.Commit(ctx)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO inspection_notification_outbox(run_id) VALUES($1) ON CONFLICT DO NOTHING`, runID); err != nil {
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
	_, err := tx.Exec(ctx, `INSERT INTO inspection_attempts(run_id,attempt,error_code,target_states,execution_ids,evidence_ids,tool_call_count,total_tokens,result_level,unchecked,estimated)
 SELECT $1,$2,$3,coalesce(jsonb_agg(jsonb_build_object('resource_id',resource_id,'status',status,'tool_calls',tool_calls,'error_code',error_code,'execution_id',execution_id,'evidence_ids',evidence_ids) ORDER BY resource_id),'[]'),
 coalesce($4::text[],'{}'),coalesce($5::text[],'{}'),$6,$7,$8,coalesce($9::text[],'{}'),$10 FROM inspection_run_targets WHERE run_id=$1`,
		job.RunID, job.Attempt, code, result.ExecutionIDs, result.EvidenceIDs, result.ToolCallCount, result.TotalTokens, result.ResultLevel, result.Unchecked, result.Estimated)
	return mapError(err)
}

func loadPreviousExecutionResult(ctx context.Context, tx pgx.Tx, runID string) (ExecutionResult, error) {
	var result ExecutionResult
	err := tx.QueryRow(ctx, `SELECT coalesce(report_attempt,0),unchecked,content,evidence,knowledge,reason,result_level,tool_call_count,total_tokens,estimated,execution_ids,evidence_ids FROM inspection_runs WHERE id=$1`, runID).
		Scan(&result.ReportAttempt, &result.Unchecked, &result.Content, &result.Evidence, &result.Knowledge, &result.Reason, &result.ResultLevel, &result.ToolCallCount, &result.TotalTokens, &result.Estimated, &result.ExecutionIDs, &result.EvidenceIDs)
	return result, err
}

func mergeExecutionAttempt(previous, current ExecutionResult, successful bool) ExecutionResult {
	current.ToolCallCount += previous.ToolCallCount
	current.TotalTokens += previous.TotalTokens
	current.Estimated = current.Estimated || previous.Estimated
	if successful {
		return current
	}
	if current.AllowPreviousReport && strings.TrimSpace(current.Content) == "" && previous.ReportAttempt > 0 {
		current.Content, current.ReportAttempt = previous.Content, previous.ReportAttempt
		current.Evidence, current.Knowledge, current.Reason = previous.Evidence, previous.Knowledge, previous.Reason
		current.Unchecked, current.ExecutionIDs, current.EvidenceIDs = previous.Unchecked, previous.ExecutionIDs, previous.EvidenceIDs
	}
	current.ResultLevel = MaxResultLevel(previous.ResultLevel, current.ResultLevel)
	return current
}
