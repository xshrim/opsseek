package inspection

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
	"github.com/robfig/cron/v3"
	"opsseek/backend/capability"
)

type Store interface {
	ContainsScope(context.Context, string, string) (bool, error)
	UpdateTask(context.Context, Task, string) (Task, error)
	CreateTask(context.Context, Task, string) (Task, error)
	ListTasks(context.Context, string) ([]Task, error)
	ResolveTargets(context.Context, Task) ([]string, error)
	ScheduleDue(context.Context, time.Time) (int, error)
	CreateScheduledRun(context.Context, Task, time.Time, time.Time, []string) (string, bool, error)
	CreateManualRun(context.Context, Task, time.Time, []string) (string, error)
	ClaimJob(context.Context, string, time.Duration) (Job, bool, error)
	Heartbeat(context.Context, string, string, time.Duration) (bool, error)
	FinishJob(context.Context, string, string, error) error
	GetRun(context.Context, string) (Run, Task, []string, error)
	StartRun(context.Context, string) error
	CompleteRun(context.Context, string, string, string, ExecutionResult, error) error
	ListRuns(context.Context, string, int) ([]Run, error)
	ListAlerts(context.Context, string, int) ([]Alert, error)
	Summary(context.Context, string) (Summary, error)
	SetTaskStatus(context.Context, string, string, string, *Task) error
	CreateNotificationRule(context.Context, NotificationRule) (NotificationRule, error)
	UpdateNotificationRule(context.Context, NotificationRule) (NotificationRule, error)
	ListNotificationRules(context.Context, string) ([]NotificationRule, error)
	ListNotificationRecords(context.Context, string, string) ([]NotificationRecord, error)
	DeleteNotificationRule(context.Context, string, string) error
	GetAccessibleConfiguredChannel(context.Context, string, string) (encryptedChannel, error)
	ClaimNotification(context.Context, string, time.Duration) (NotificationJob, bool, error)
	FinishNotification(context.Context, string, string, error) error
}

type store struct{ pool *pgxpool.Pool }

func NewStore(pool *pgxpool.Pool) Store { return &store{pool: pool} }

func (s *store) ContainsScope(ctx context.Context, root, target string) (bool, error) {
	var contains bool
	err := s.pool.QueryRow(ctx, `SELECT resource_scope_contains($1::text,$2::text)`, root, target).Scan(&contains)
	return contains, err
}

func (s *store) CreateTask(ctx context.Context, input Task, actorID string) (Task, error) {
	return s.saveTask(ctx, input, actorID, false)
}

func (s *store) UpdateTask(ctx context.Context, input Task, actorID string) (Task, error) {
	return s.saveTask(ctx, input, actorID, true)
}

func (s *store) saveTask(ctx context.Context, input Task, actorID string, update bool) (Task, error) {
	targetLabels, err := json.Marshal(input.TargetLabels)
	if err != nil {
		return Task{}, err
	}
	labels, err := json.Marshal(input.Labels)
	if err != nil {
		return Task{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Task{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id string
	query := `INSERT INTO inspection_tasks (scope_id,name,description,cron,status,target_labels,labels,expert_id,expert_version_id,expert_group_id,expert_group_version_id,skill_id,skill_version_id,timeout_seconds,retries,max_tool_calls,max_tokens,created_by,updated_by)
		VALUES ($1::text,$2,$3,$4,$5,$6::jsonb,$7::jsonb,NULLIF($8,'')::text,NULLIF($9,'')::text,NULLIF($10,'')::text,NULLIF($11,'')::text,NULLIF($12,'')::text,NULLIF($13,'')::text,$14,$15,$16,$17,NULLIF($18,'')::text,NULLIF($18,'')::text) RETURNING id::text,COALESCE(created_by::text,''),COALESCE(updated_by::text,'')`
	if update {
		query = `UPDATE inspection_tasks SET name=$2,description=$3,cron=$4,status=$5,target_labels=$6::jsonb,labels=$7::jsonb,expert_id=NULLIF($8,'')::text,expert_version_id=NULLIF($9,'')::text,expert_group_id=NULLIF($10,'')::text,expert_group_version_id=NULLIF($11,'')::text,skill_id=NULLIF($12,'')::text,skill_version_id=NULLIF($13,'')::text,timeout_seconds=$14,retries=$15,max_tool_calls=$16,max_tokens=$17,updated_by=NULLIF($18,'')::text,updated_at=now() WHERE scope_id=$1::text AND id=$19::text AND deleted_at IS NULL RETURNING id::text,COALESCE(created_by::text,''),COALESCE(updated_by::text,'')`
	}
	args := []any{
		input.ScopeID, input.Name, input.Description, input.Cron, input.Status, targetLabels, labels,
		input.ExpertID, input.ExpertVersionID, input.ExpertGroupID, input.ExpertGroupVersionID, input.SkillID, input.SkillVersionID,
		int(input.Timeout.Seconds()), input.Retries, input.MaxToolCalls, input.MaxTokens, actorID}
	if update {
		args = append(args, input.ID)
	}
	if update {
		err = tx.QueryRow(ctx, query, args...).Scan(&id, &input.CreatedBy, &input.UpdatedBy)
	} else {
		err = tx.QueryRow(ctx, query, args...).Scan(&id, &input.CreatedBy, &input.UpdatedBy)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, mapError(err)
	}
	if update {
		if _, err := tx.Exec(ctx, `DELETE FROM inspection_task_targets WHERE task_id=$1::text`, id); err != nil {
			return Task{}, err
		}
	}
	for _, target := range input.TargetResourceIDs {
		if _, err := tx.Exec(ctx, `INSERT INTO inspection_task_targets(task_id,resource_id) VALUES($1::text,$2::text)`, id, target); err != nil {
			return Task{}, mapError(err)
		}
	}
	for _, target := range input.TargetScopeIDs {
		if _, err := tx.Exec(ctx, `INSERT INTO inspection_task_targets(task_id,scope_id) VALUES($1::text,$2::text)`, id, target); err != nil {
			return Task{}, mapError(err)
		}
	}
	for _, target := range input.TargetApplicationIDs {
		if _, err := tx.Exec(ctx, `INSERT INTO inspection_task_targets(task_id,application_id) VALUES($1::text,$2::text)`, id, target); err != nil {
			return Task{}, mapError(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Task{}, err
	}
	input.ID = id
	if !update {
		input.CreatedBy = actorID
	} else {
		input.UpdatedBy = actorID
	}
	return input, nil
}

func (s *store) ListTasks(ctx context.Context, scopeID string) ([]Task, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text,scope_id::text,name,description,cron,status,target_labels,labels,COALESCE(expert_id::text,''),COALESCE(expert_version_id::text,''),COALESCE(expert_group_id::text,''),COALESCE(expert_group_version_id::text,''),COALESCE(skill_id::text,''),COALESCE(skill_version_id::text,''),timeout_seconds,retries,max_tool_calls,max_tokens,COALESCE(created_by::text,''),COALESCE(updated_by::text,'') FROM inspection_tasks WHERE scope_id=$1::text AND deleted_at IS NULL ORDER BY created_at DESC`, scopeID)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	items := []Task{}
	for rows.Next() {
		item, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		if err := s.loadTaskChildren(ctx, &item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

type taskScanner interface{ Scan(...any) error }

func scanTask(row taskScanner) (Task, error) {
	var item Task
	var targetLabels, labels []byte
	var seconds int
	if err := row.Scan(&item.ID, &item.ScopeID, &item.Name, &item.Description, &item.Cron, &item.Status, &targetLabels, &labels, &item.ExpertID, &item.ExpertVersionID, &item.ExpertGroupID, &item.ExpertGroupVersionID, &item.SkillID, &item.SkillVersionID, &seconds, &item.Retries, &item.MaxToolCalls, &item.MaxTokens, &item.CreatedBy, &item.UpdatedBy); err != nil {
		return Task{}, err
	}
	item.Timeout = time.Duration(seconds) * time.Second
	item.TimeoutSeconds = seconds
	_ = json.Unmarshal(targetLabels, &item.TargetLabels)
	_ = json.Unmarshal(labels, &item.Labels)
	return item, nil
}

func (s *store) loadTaskChildren(ctx context.Context, item *Task) error {
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(array_agg(scope_id::text ORDER BY scope_id::text) FILTER (WHERE scope_id IS NOT NULL),'{}'),COALESCE(array_agg(resource_id::text ORDER BY resource_id::text) FILTER (WHERE resource_id IS NOT NULL),'{}'),COALESCE(array_agg(application_id::text ORDER BY application_id::text) FILTER (WHERE application_id IS NOT NULL),'{}') FROM inspection_task_targets WHERE task_id=$1::text`, item.ID).Scan(&item.TargetScopeIDs, &item.TargetResourceIDs, &item.TargetApplicationIDs); err != nil {
		return err
	}
	return nil
}

func (s *store) ResolveTargets(ctx context.Context, task Task) ([]string, error) {
	labels, err := json.Marshal(task.TargetLabels)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `WITH selected_scopes AS (
		SELECT scope.id FROM scopes scope WHERE scope.id=ANY($4::text[])
		UNION
		SELECT project.scope_id FROM projects project WHERE project.deleted_at IS NULL AND $2::jsonb<>'null'::jsonb AND $2::jsonb<>'{}'::jsonb AND project.labels @> $2::jsonb
		UNION
		SELECT team.scope_id FROM teams team WHERE team.deleted_at IS NULL AND $2::jsonb<>'null'::jsonb AND $2::jsonb<>'{}'::jsonb AND team.labels @> $2::jsonb
	), selected_applications AS (
		SELECT app.id FROM applications app JOIN projects project ON project.id=app.project_id AND project.deleted_at IS NULL
		WHERE app.deleted_at IS NULL AND resource_scope_contains($1::text,project.scope_id)
		AND (app.id=ANY($5::text[]) OR ($2::jsonb<>'null'::jsonb AND $2::jsonb<>'{}'::jsonb AND app.labels @> $2::jsonb) OR EXISTS (SELECT 1 FROM selected_scopes scope WHERE resource_scope_contains(scope.id,project.scope_id)))
	)
	SELECT DISTINCT target_id::text FROM (
		SELECT resource.id target_id FROM resources resource
		WHERE resource.deleted_at IS NULL AND resource_scope_contains($1::text,resource.scope_id)
		AND (resource.id=ANY($3::text[]) OR EXISTS (SELECT 1 FROM selected_scopes scope WHERE resource_scope_contains(scope.id,resource.scope_id)) OR ($2::jsonb<>'null'::jsonb AND $2::jsonb<>'{}'::jsonb AND resource.labels @> $2::jsonb))
		UNION
		SELECT relation.target_resource_id FROM selected_applications app
		JOIN (SELECT application_id,target_resource_id,status FROM application_instances UNION ALL SELECT application_id,target_resource_id,status FROM application_dependencies) relation ON relation.application_id=app.id AND relation.status<>'disabled'
		JOIN resources resource ON resource.id=relation.target_resource_id AND resource.deleted_at IS NULL
	) targets ORDER BY target_id::text`, task.ScopeID, labels, task.TargetResourceIDs, task.TargetScopeIDs, task.TargetApplicationIDs)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	values := []string{}
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *store) ScheduleDue(ctx context.Context, now time.Time) (created int, runErr error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	// A transaction lock cannot leak back into the pool after cancellation or a broken connection.
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := tx.Rollback(cleanup); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			runErr = errors.Join(runErr, fmt.Errorf("release inspection schedule lock: %w", err))
		}
	}()
	const lockID int64 = 0x4f50534b494e5332
	var locked bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, lockID).Scan(&locked); err != nil || !locked {
		return 0, err
	}
	rows, err := tx.Query(ctx, `SELECT id::text,scope_id::text,name,description,cron,status,target_labels,labels,COALESCE(expert_id::text,''),COALESCE(expert_version_id::text,''),COALESCE(expert_group_id::text,''),COALESCE(expert_group_version_id::text,''),COALESCE(skill_id::text,''),COALESCE(skill_version_id::text,''),timeout_seconds,retries,max_tool_calls,max_tokens,COALESCE(created_by::text,''),COALESCE(updated_by::text,'') FROM inspection_tasks WHERE status='active' AND deleted_at IS NULL`)
	if err != nil {
		return 0, mapError(err)
	}
	defer rows.Close()
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return created, err
		}
		if err := s.loadTaskChildren(ctx, &task); err != nil {
			return created, err
		}
		schedule, err := cron.ParseStandard(task.Cron)
		if err != nil {
			continue
		}
		localNow := now.In(time.Local).Truncate(time.Minute)
		if next := schedule.Next(localNow.Add(-time.Minute)); !next.Equal(localNow) {
			continue
		}
		targets, err := s.ResolveTargets(ctx, task)
		if err != nil {
			return created, err
		}
		if len(targets) == 0 {
			continue
		}
		if _, ok, err := s.CreateScheduledRun(ctx, task, localNow.UTC(), localNow.UTC().Add(time.Minute), targets); err != nil {
			return created, err
		} else if ok {
			created++
		}
	}
	return created, rows.Err()
}

func (s *store) CreateScheduledRun(ctx context.Context, task Task, start, end time.Time, targets []string) (string, bool, error) {
	return s.createRun(ctx, task, start, end, targets, "schedule", true)
}
func (s *store) CreateManualRun(ctx context.Context, task Task, now time.Time, targets []string) (string, error) {
	trigger := "manual"
	if task.ID == "" {
		trigger = "debug"
	}
	id, _, err := s.createRun(ctx, task, now.UTC(), now.UTC().Add(time.Nanosecond), targets, trigger, false)
	return id, err
}
func (s *store) createRun(ctx context.Context, task Task, start, end time.Time, targets []string, trigger string, unique bool) (string, bool, error) {
	taskRaw, _ := json.Marshal(task)
	targetRaw, _ := json.Marshal(targets)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = capability.Lock(ctx, tx); err != nil {
		return "", false, err
	}
	if task.ID != "" {
		var available bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM inspection_tasks WHERE id=$1::text AND scope_id=$2::text AND deleted_at IS NULL AND ($3<>'schedule' OR status='active'))`, task.ID, task.ScopeID, trigger).Scan(&available); err != nil {
			return "", false, err
		}
		if !available {
			if unique {
				return "", false, nil
			}
			return "", false, ErrNotFound
		}
	}
	var id string
	query := `INSERT INTO inspection_runs(task_id,scope_id,window_start,window_end,trigger,task_snapshot,target_snapshot) VALUES(NULLIF($1,'')::text,$2::text,$3,$4,$5,$6::jsonb,$7::jsonb)`
	if unique {
		query += ` ON CONFLICT(task_id,window_start) DO NOTHING`
	}
	query += ` RETURNING id::text`
	err = tx.QueryRow(ctx, query, task.ID, task.ScopeID, start, end, trigger, taskRaw, targetRaw).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, tx.Commit(ctx)
	}
	if err != nil {
		return "", false, mapError(err)
	}
	key := task.ID + ":" + trigger + ":" + start.UTC().Format(time.RFC3339Nano)
	if _, err = tx.Exec(ctx, `INSERT INTO inspection_jobs(run_id,idempotency_key,max_attempts) VALUES($1::text,$2,$3)`, id, key, task.Retries+1); err != nil {
		return "", false, mapError(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return "", false, err
	}
	return id, true, nil
}

func (s *store) ClaimJob(ctx context.Context, owner string, lease time.Duration) (Job, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Job{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var job Job
	err = tx.QueryRow(ctx, `WITH next AS (SELECT id FROM inspection_jobs WHERE (status='queued' AND available_at<=now()) OR (status='leased' AND lease_expires_at<now()) ORDER BY available_at,id FOR UPDATE SKIP LOCKED LIMIT 1) UPDATE inspection_jobs job SET status='leased',attempt=attempt+1,lease_owner=$1,lease_expires_at=now()+$2::interval,heartbeat_at=now(),updated_at=now() FROM next WHERE job.id=next.id RETURNING job.id::text,job.run_id::text,job.lease_owner,job.attempt,job.max_attempts`, owner, lease.String()).Scan(&job.ID, &job.RunID, &job.LeaseOwner, &job.Attempt, &job.MaxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, false, tx.Commit(ctx)
	}
	if err != nil {
		return Job{}, false, mapError(err)
	}
	return job, true, tx.Commit(ctx)
}
func (s *store) Heartbeat(ctx context.Context, id, owner string, lease time.Duration) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE inspection_jobs SET heartbeat_at=now(),lease_expires_at=now()+$3::interval,updated_at=now() WHERE id=$1::text AND status='leased' AND lease_owner=$2`, id, owner, lease.String())
	return tag.RowsAffected() == 1, mapError(err)
}
func (s *store) FinishJob(ctx context.Context, id, owner string, runErr error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = capability.Lock(ctx, tx); err != nil {
		return err
	}
	var runID string
	var attempt, maxAttempts int
	if err = tx.QueryRow(ctx, `SELECT run_id::text,attempt,max_attempts FROM inspection_jobs WHERE id=$1::text AND lease_owner=$2 AND status='leased' FOR UPDATE`, id, owner).Scan(&runID, &attempt, &maxAttempts); err != nil {
		return ErrConflict
	}
	var deleted bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM inspection_runs r JOIN inspection_tasks t ON t.id=r.task_id WHERE r.id=$1::text AND t.deleted_at IS NOT NULL)`, runID).Scan(&deleted); err != nil {
		return err
	}
	if runErr != nil && attempt < maxAttempts && !deleted {
		if _, err := tx.Exec(ctx, `UPDATE inspection_runs SET status='queued',completed_at=NULL,updated_at=now() WHERE id=$1::text`, runID); err != nil {
			return err
		}
		delay := time.Duration(1<<(attempt-1)) * time.Second
		_, err = tx.Exec(ctx, `UPDATE inspection_jobs SET status='queued',lease_owner='',lease_expires_at=NULL,heartbeat_at=NULL,available_at=now()+$2::interval,error_code='worker',error_message=$3,updated_at=now() WHERE id=$1::text`, id, delay.String(), errorText(runErr))
		if err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	status := "succeeded"
	if runErr != nil {
		status = "failed"
		if _, err := tx.Exec(ctx, `UPDATE inspection_runs SET status='failed',error_code='worker',error_message=$2,completed_at=now(),updated_at=now() WHERE id=$1::text AND status IN ('queued','running')`, runID, errorText(runErr)); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE inspection_jobs SET status=$3,completed_at=now(),lease_expires_at=NULL,error_code=$4,error_message=$5,updated_at=now() WHERE id=$1::text AND lease_owner=$2`, id, owner, status, func() string {
		if runErr != nil {
			return "worker"
		}
		return ""
	}(), errorText(runErr))
	if err != nil {
		return mapError(err)
	}
	return tx.Commit(ctx)
}

func (s *store) GetRun(ctx context.Context, id string) (Run, Task, []string, error) {
	var run Run
	var taskRaw, targetsRaw []byte
	err := s.pool.QueryRow(ctx, `SELECT id::text,COALESCE(task_id::text,''),scope_id::text,trigger,status,window_start,window_end,report_markdown,result_level,notification_requested,notification_reason,tool_call_count,total_tokens,partial,error_code,error_message,started_at,completed_at,task_snapshot,target_snapshot FROM inspection_runs WHERE id=$1::text`, id).Scan(&run.ID, &run.TaskID, &run.ScopeID, &run.Trigger, &run.Status, &run.WindowStart, &run.WindowEnd, &run.ReportMarkdown, &run.ResultLevel, &run.NotificationRequested, &run.NotificationReason, &run.ToolCallCount, &run.TotalTokens, &run.Partial, &run.ErrorCode, &run.ErrorMessage, &run.StartedAt, &run.CompletedAt, &taskRaw, &targetsRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, Task{}, nil, ErrNotFound
	}
	if err != nil {
		return Run{}, Task{}, nil, mapError(err)
	}
	var task Task
	if err := json.Unmarshal(taskRaw, &task); err != nil {
		return Run{}, Task{}, nil, err
	}
	var targets []string
	if err := json.Unmarshal(targetsRaw, &targets); err != nil {
		return Run{}, Task{}, nil, err
	}
	return run, task, targets, nil
}
func (s *store) StartRun(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE inspection_runs SET status='running',started_at=COALESCE(started_at,now()),updated_at=now() WHERE id=$1::text AND status IN ('queued','running')`, id)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}
func (s *store) CompleteRun(ctx context.Context, runID, jobID, owner string, result ExecutionResult, runErr error) error {
	status := RunSucceeded
	if runErr != nil {
		status = RunFailed
	}
	if errors.Is(runErr, context.Canceled) {
		status = RunCancelled
	}
	if !validResultLevel(result.ResultLevel) {
		result.ResultLevel = ResultNormal
	}
	if runErr != nil {
		result.ResultLevel, result.NotificationRequested = ResultWarning, true
		if strings.TrimSpace(result.NotificationReason) == "" {
			result.NotificationReason = errorText(runErr)
		}
	}
	partial := result.Partial || strings.TrimSpace(result.ReportMarkdown) != "" && runErr != nil
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = capability.Lock(ctx, tx); err != nil {
		return err
	}
	var attempt, maxAttempts int
	if err := tx.QueryRow(ctx, `SELECT attempt,max_attempts FROM inspection_jobs WHERE id=$1::text AND run_id=$2::text AND lease_owner=$3 AND status='leased' AND lease_expires_at>now() FOR UPDATE`, jobID, runID, owner).Scan(&attempt, &maxAttempts); err != nil {
		return ErrConflict
	}
	var taskDeleted bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM inspection_runs r JOIN inspection_tasks t ON t.id=r.task_id WHERE r.id=$1::text AND t.deleted_at IS NOT NULL)`, runID).Scan(&taskDeleted); err != nil {
		return err
	}
	retrying := runErr != nil && attempt < maxAttempts && !taskDeleted
	if retrying {
		status = RunQueued
		result.NotificationRequested = false
	}
	// A retry can fail before generating output; keep the preceding evidence.
	if runErr != nil && strings.TrimSpace(result.ReportMarkdown) == "" {
		if err := tx.QueryRow(ctx, `SELECT report_markdown,tool_call_count,total_tokens FROM inspection_runs WHERE id=$1::text`, runID).Scan(&result.ReportMarkdown, &result.ToolCallCount, &result.TotalTokens); err != nil {
			return err
		}
		partial = partial || strings.TrimSpace(result.ReportMarkdown) != ""
	}
	var taskRaw, targetsRaw []byte
	var windowStart, windowEnd time.Time
	var trigger string
	var startedAt, completedAt *time.Time
	completedAtSQL := "now()"
	if retrying {
		completedAtSQL = "NULL"
	}
	updateRunSQL := `UPDATE inspection_runs SET status=$2,report_markdown=$3,result_level=$4,notification_requested=$5,notification_reason=$6,tool_call_count=$7,total_tokens=$8,partial=$9,error_code=$10,error_message=$11,completed_at=` + completedAtSQL + `,updated_at=now() WHERE id=$1::text`
	tag, err := tx.Exec(ctx, updateRunSQL, runID, status, result.ReportMarkdown, result.ResultLevel, result.NotificationRequested, result.NotificationReason, result.ToolCallCount, result.TotalTokens, partial, errorCode(runErr), errorText(runErr))
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	if retrying {
		return tx.Commit(ctx)
	}
	if err := tx.QueryRow(ctx, `SELECT task_snapshot,target_snapshot,trigger,window_start,window_end,started_at,completed_at FROM inspection_runs WHERE id=$1::text`, runID).Scan(&taskRaw, &targetsRaw, &trigger, &windowStart, &windowEnd, &startedAt, &completedAt); err != nil {
		return mapError(err)
	}
	var task Task
	if err := json.Unmarshal(taskRaw, &task); err != nil {
		return err
	}
	var targets []string
	if err := json.Unmarshal(targetsRaw, &targets); err != nil {
		return err
	}
	alerts := distinctAlerts(result.Alerts)
	for _, alert := range alerts {
		if _, err := tx.Exec(ctx, `INSERT INTO inspection_alerts(run_id,task_id,scope_id,severity,title) VALUES($1::text,NULLIF($2,'')::text,$3::text,$4,$5) ON CONFLICT(run_id,severity,title) DO NOTHING`, runID, task.ID, task.ScopeID, alert.Severity, alert.Title); err != nil {
			return mapError(err)
		}
	}
	if result.NotificationRequested {
		rule, channelTemplates, scopeType, err := s.matchNotificationRule(ctx, tx, task, result.ResultLevel)
		if err != nil {
			return err
		}
		if rule.ID != "" {
			run := Run{ID: runID, TaskID: task.ID, ScopeID: task.ScopeID, Trigger: trigger, Status: status, WindowStart: windowStart, WindowEnd: windowEnd, ReportMarkdown: result.ReportMarkdown, ResultLevel: result.ResultLevel, NotificationRequested: true, NotificationReason: result.NotificationReason, ToolCallCount: result.ToolCallCount, TotalTokens: result.TotalTokens, Partial: partial, ErrorCode: errorCode(runErr), ErrorMessage: errorText(runErr), StartedAt: startedAt, CompletedAt: completedAt}
			for _, channel := range channelTemplates {
				channelRule := rule
				channelRule.SubjectTemplate = channel.SubjectTemplate
				channelRule.BodyTemplate = channel.BodyTemplate
				subject, message := renderNotificationTemplate(channelRule, task, run, scopeType, targets, alerts)
				if _, err := tx.Exec(ctx, `INSERT INTO inspection_run_notifications(run_id,scope_id,rule_id,channel_id,subject,message,body_format,max_attempts) VALUES($1::text,$2::text,$3::text,$4::text,$5,$6,$7,3) ON CONFLICT(run_id,channel_id) DO NOTHING`, runID, task.ScopeID, rule.ID, channel.ChannelID, subject, message, channel.BodyFormat); err != nil {
					return mapError(err)
				}
			}
		}
	}
	return tx.Commit(ctx)
}

func (s *store) ListRuns(ctx context.Context, scopeID string, limit int) ([]Run, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text,COALESCE(task_id::text,''),COALESCE(task_snapshot->>'name','巡检任务'),scope_id::text,trigger,status,window_start,window_end,report_markdown,result_level,notification_requested,notification_reason,tool_call_count,total_tokens,partial,error_code,error_message,started_at,completed_at FROM inspection_runs WHERE resource_scope_contains($1::text,scope_id) ORDER BY created_at DESC LIMIT $2`, scopeID, limit)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	items := []Run{}
	for rows.Next() {
		var item Run
		if err := rows.Scan(&item.ID, &item.TaskID, &item.TaskName, &item.ScopeID, &item.Trigger, &item.Status, &item.WindowStart, &item.WindowEnd, &item.ReportMarkdown, &item.ResultLevel, &item.NotificationRequested, &item.NotificationReason, &item.ToolCallCount, &item.TotalTokens, &item.Partial, &item.ErrorCode, &item.ErrorMessage, &item.StartedAt, &item.CompletedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) ListAlerts(ctx context.Context, scopeID string, limit int) ([]Alert, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `SELECT alert.id::text,alert.run_id::text,COALESCE(alert.task_id::text,''),COALESCE(run.task_snapshot->>'name','巡检任务'),alert.scope_id::text,alert.severity,alert.title,alert.created_at FROM inspection_alerts alert JOIN inspection_runs run ON run.id=alert.run_id WHERE resource_scope_contains($1::text,alert.scope_id) ORDER BY alert.created_at DESC LIMIT $2`, scopeID, limit)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	items := []Alert{}
	for rows.Next() {
		var item Alert
		if err := rows.Scan(&item.ID, &item.RunID, &item.TaskID, &item.TaskName, &item.ScopeID, &item.Severity, &item.Title, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) Summary(ctx context.Context, scopeID string) (Summary, error) {
	var item Summary
	now := time.Now().In(time.Local)
	localDayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local).UTC()
	err := s.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM inspection_tasks WHERE deleted_at IS NULL AND resource_scope_contains($1::text,scope_id)),
		(SELECT count(*) FROM inspection_tasks WHERE deleted_at IS NULL AND status='active' AND resource_scope_contains($1::text,scope_id)),
		(SELECT count(*) FROM inspection_runs WHERE status='queued' AND window_start>=$2 AND resource_scope_contains($1::text,scope_id)),
		(SELECT count(*) FROM inspection_runs WHERE window_start>=$2 AND resource_scope_contains($1::text,scope_id)),
		(SELECT count(*) FROM inspection_runs WHERE status='succeeded' AND window_start>=$2 AND resource_scope_contains($1::text,scope_id)),
		(SELECT count(*) FROM inspection_runs WHERE status='failed' AND window_start>=$2 AND resource_scope_contains($1::text,scope_id)),
		(SELECT count(*) FROM inspection_alerts WHERE created_at>=$2 AND resource_scope_contains($1::text,scope_id))`, scopeID, localDayStart).Scan(&item.TaskCount, &item.ActiveTaskCount, &item.TodayQueuedRuns, &item.TodayRunCount, &item.TodaySucceededRuns, &item.TodayFailedRuns, &item.TodayAlertCount)
	if err != nil {
		return Summary{}, mapError(err)
	}
	return item, nil
}
func (s *store) SetTaskStatus(ctx context.Context, id, scopeID, status string, prepared *Task) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return mapError(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var current Task
	var targetLabels, labels []byte
	err = tx.QueryRow(ctx, `SELECT id::text,scope_id::text,name,description,cron,status,target_labels,labels,COALESCE(expert_id::text,''),COALESCE(expert_version_id::text,''),COALESCE(expert_group_id::text,''),COALESCE(expert_group_version_id::text,''),COALESCE(skill_id::text,''),COALESCE(skill_version_id::text,''),timeout_seconds,retries,max_tool_calls,max_tokens,COALESCE(created_by::text,''),COALESCE(updated_by::text,'') FROM inspection_tasks WHERE id=$1::text AND scope_id=$2::text AND deleted_at IS NULL FOR UPDATE`, id, scopeID).Scan(&current.ID, &current.ScopeID, &current.Name, &current.Description, &current.Cron, &current.Status, &targetLabels, &labels, &current.ExpertID, &current.ExpertVersionID, &current.ExpertGroupID, &current.ExpertGroupVersionID, &current.SkillID, &current.SkillVersionID, &current.Timeout, &current.Retries, &current.MaxToolCalls, &current.MaxTokens, &current.CreatedBy, &current.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return mapError(err)
	}
	if prepared != nil {
		current = *prepared
	}
	tag, err := tx.Exec(ctx, `UPDATE inspection_tasks SET status=$3,updated_at=now() WHERE id=$1::text AND scope_id=$2::text AND deleted_at IS NULL`, id, scopeID, status)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}

func (s *store) ClaimNotification(ctx context.Context, owner string, lease time.Duration) (NotificationJob, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return NotificationJob{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var item NotificationJob
	err = tx.QueryRow(ctx, `WITH next AS (
		SELECT id FROM inspection_run_notifications
		WHERE (status='queued' AND available_at<=now()) OR (status='leased' AND lease_expires_at<now())
		ORDER BY available_at,id FOR UPDATE SKIP LOCKED LIMIT 1
	) UPDATE inspection_run_notifications job
	SET status='leased',attempt=attempt+1,lease_owner=$1,lease_expires_at=now()+$2::interval,updated_at=now()
	FROM next WHERE job.id=next.id
	RETURNING job.id::text,job.run_id::text,job.scope_id::text,job.channel_id::text,job.subject,job.message,job.body_format,job.attempt,job.max_attempts`, owner, lease.String()).Scan(&item.ID, &item.RunID, &item.ScopeID, &item.ChannelID, &item.Subject, &item.Message, &item.BodyFormat, &item.Attempt, &item.MaxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return NotificationJob{}, false, tx.Commit(ctx)
	}
	if err != nil {
		return NotificationJob{}, false, mapError(err)
	}
	return item, true, tx.Commit(ctx)
}

func (s *store) FinishNotification(ctx context.Context, id, owner string, sendErr error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var attempt, maxAttempts int
	if err := tx.QueryRow(ctx, `SELECT attempt,max_attempts FROM inspection_run_notifications WHERE id=$1::text AND lease_owner=$2 AND status='leased' FOR UPDATE`, id, owner).Scan(&attempt, &maxAttempts); err != nil {
		return ErrConflict
	}
	if sendErr != nil && attempt < maxAttempts {
		delay := time.Duration(1<<(attempt-1)) * time.Second
		_, err = tx.Exec(ctx, `UPDATE inspection_run_notifications SET status='queued',lease_owner='',lease_expires_at=NULL,available_at=now()+$3::interval,error_message=$4,updated_at=now() WHERE id=$1::text AND lease_owner=$2`, id, owner, delay.String(), errorText(sendErr))
	} else {
		status := "succeeded"
		if sendErr != nil {
			status = "failed"
		}
		_, err = tx.Exec(ctx, `UPDATE inspection_run_notifications SET status=$3,lease_expires_at=NULL,error_message=$4,completed_at=now(),updated_at=now() WHERE id=$1::text AND lease_owner=$2`, id, owner, status, errorText(sendErr))
	}
	if err != nil {
		return mapError(err)
	}
	return tx.Commit(ctx)
}

func errorCode(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	return "execution"
}

func distinctAlerts(values []AlertInput) []AlertInput {
	seen := make(map[string]bool, len(values))
	items := make([]AlertInput, 0, len(values))
	for _, value := range values {
		value.Severity = strings.ToLower(strings.TrimSpace(value.Severity))
		value.Title = strings.TrimSpace(value.Title)
		if value.Severity == "info" {
			value.Severity = ResultReminder
		}
		if (value.Severity != ResultCritical && value.Severity != ResultWarning && value.Severity != ResultReminder) || value.Title == "" || len([]rune(value.Title)) > 500 {
			continue
		}
		key := value.Severity + "\x00" + value.Title
		if !seen[key] {
			seen[key] = true
			items = append(items, value)
		}
	}
	return items
}

func distinctIDs(values []string) []string {
	seen := make(map[string]bool, len(values))
	items := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			seen[value] = true
			items = append(items, value)
		}
	}
	return items
}
func errorText(err error) string {
	if err == nil {
		return ""
	}
	text := strings.TrimSpace(err.Error())
	if len(text) > 2000 {
		text = text[:2000]
	}
	return text
}
func mapError(err error) error {
	if err == nil {
		return nil
	}
	var databaseErr *pgconn.PgError
	if errors.As(err, &databaseErr) {
		switch databaseErr.Code {
		case "23505":
			return ErrConflict
		case "23514":
			return ErrConflict
		case "23503", "22P02":
			return ErrNotFound
		}
	}
	return err
}
