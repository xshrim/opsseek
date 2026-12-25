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
	"opsseek/backend/observability"
	"opsseek/backend/pagination"
)

type Store interface {
	ContainsScope(context.Context, string, string) (bool, error)
	UpdateTask(context.Context, Task, string) (Task, error)
	CreateTask(context.Context, Task, string) (Task, error)
	GetTask(context.Context, string, string) (Task, error)
	ListTasksPage(context.Context, string, string, int, int) (Page[Task], error)
	ResolveTargets(context.Context, Task) ([]string, error)
	ScheduleDue(context.Context, time.Time) (int, error)
	CreateManualRun(context.Context, Task, time.Time, []string) (string, error)
	ClaimJob(context.Context, string, string, time.Duration) (Job, bool, error)
	Heartbeat(context.Context, Job, time.Duration) (bool, error)
	GetRun(context.Context, string) (Run, Task, []string, error)
	StartRun(context.Context, Job) error
	Checkpoint(context.Context, Job, ExecutionResult) error
	CompleteRun(context.Context, Job, ExecutionResult, error) error

	ListRunsPage(context.Context, string, string, int, *RunCursor) ([]Run, bool, error)

	ListEventsPage(context.Context, string, string, int, *pagination.Position) ([]Event, bool, error)
	Summary(context.Context, string) (Summary, error)
	SetTaskStatus(context.Context, string, string, string, *Task) error
	CreateNotificationRule(context.Context, NotificationRule) (NotificationRule, error)
	UpdateNotificationRule(context.Context, NotificationRule) (NotificationRule, error)
	ListNotificationRules(context.Context, string) ([]NotificationRule, error)
	ListNotificationRulesPage(context.Context, string, string, int, int) (Page[NotificationRule], error)

	ListNotificationRecordsPage(context.Context, string, string, int, *pagination.Position) ([]NotificationRecord, bool, error)
	DeleteNotificationRule(context.Context, string, string) error
	GetAccessibleConfiguredChannel(context.Context, string, string) (encryptedChannel, error)
	ClaimNotification(context.Context, string, string, time.Duration) (NotificationJob, bool, error)
	FinishNotification(context.Context, string, string, error) error
}

type store struct{ pool *pgxpool.Pool }

func NewStore(pool *pgxpool.Pool) Store { return &store{pool: pool} }

const taskSelectFields = `id::text,scope_id::text,name,description,cron,status,target_labels,labels,
	COALESCE(expert_id::text,''),COALESCE(expert_version_id::text,''),
	COALESCE(expert_group_id::text,''),COALESCE(expert_group_version_id::text,''),
	COALESCE(skill_id::text,''),COALESCE(skill_version_id::text,''),timeout_seconds,
	retries,max_tool_calls,max_tokens,COALESCE(created_by::text,''),COALESCE(updated_by::text,'')`

type taskTargetQueryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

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
	if input.TargetLabels == nil {
		input.TargetLabels = map[string]string{}
	}
	if input.Labels == nil {
		input.Labels = map[string]string{}
	}
	targetLabels, err := json.Marshal(input.TargetLabels)
	if err != nil {
		return Task{}, err
	}
	labels, err := json.Marshal(input.Labels)
	if err != nil {
		return Task{}, err
	}
	var nextRunAt *time.Time
	if input.Status == TaskActive {
		next, parseErr := nextInspectionRun(input.Cron, time.Now())
		if parseErr != nil {
			return Task{}, mapError(parseErr)
		}
		nextRunAt = &next
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Task{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id string
	query := `INSERT INTO inspection_tasks (scope_id,name,description,cron,status,target_labels,labels,expert_id,expert_version_id,expert_group_id,expert_group_version_id,skill_id,skill_version_id,timeout_seconds,retries,max_tool_calls,max_tokens,created_by,updated_by,next_run_at)
		VALUES ($1::text,$2,$3,$4,$5,$6::jsonb,$7::jsonb,NULLIF($8,'')::text,NULLIF($9,'')::text,NULLIF($10,'')::text,NULLIF($11,'')::text,NULLIF($12,'')::text,NULLIF($13,'')::text,$14,$15,$16,$17,NULLIF($18,'')::text,NULLIF($18,'')::text,$19) RETURNING id::text,COALESCE(created_by::text,''),COALESCE(updated_by::text,'')`
	if update {
		query = `UPDATE inspection_tasks SET name=$2,description=$3,cron=$4,status=$5,target_labels=$6::jsonb,labels=$7::jsonb,expert_id=NULLIF($8,'')::text,expert_version_id=NULLIF($9,'')::text,expert_group_id=NULLIF($10,'')::text,expert_group_version_id=NULLIF($11,'')::text,skill_id=NULLIF($12,'')::text,skill_version_id=NULLIF($13,'')::text,timeout_seconds=$14,retries=$15,max_tool_calls=$16,max_tokens=$17,updated_by=NULLIF($18,'')::text,updated_at=now(),next_run_at=CASE WHEN status=$5 AND cron=$4 THEN next_run_at ELSE $19 END WHERE scope_id=$1::text AND id=$20::text AND deleted_at IS NULL RETURNING id::text,COALESCE(created_by::text,''),COALESCE(updated_by::text,'')`
	}
	args := []any{
		input.ScopeID, input.Name, input.Description, input.Cron, input.Status, targetLabels, labels,
		input.ExpertID, input.ExpertVersionID, input.ExpertGroupID, input.ExpertGroupVersionID, input.SkillID, input.SkillVersionID,
		int(input.Timeout.Seconds()), input.Retries, input.MaxToolCalls, input.MaxTokens, actorID, nextRunAt}
	if update {
		args = append(args, input.ID)
	}
	err = tx.QueryRow(ctx, query, args...).Scan(&id, &input.CreatedBy, &input.UpdatedBy)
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

func (s *store) ListTasksPage(ctx context.Context, scopeID, query string, page, pageSize int) (Page[Task], error) {
	if page < 1 || pageSize < 1 || pageSize > pagination.MaxLimit {
		return Page[Task]{}, invalid("page must be positive and page_size must be between 1 and 200")
	}
	where := ` FROM inspection_tasks task WHERE task.scope_id=$1::text AND task.deleted_at IS NULL`
	args := []any{scopeID}
	for _, term := range strings.Fields(query) {
		args = append(args, "%"+term+"%")
		position := fmt.Sprint(len(args))
		where += ` AND (to_jsonb(task)::text ILIKE $` + position + ` OR EXISTS (SELECT 1 FROM inspection_task_targets target WHERE target.task_id=task.id AND (COALESCE(target.resource_id::text,'') ILIKE $` + position + ` OR COALESCE(target.scope_id::text,'') ILIKE $` + position + ` OR COALESCE(target.application_id::text,'') ILIKE $` + position + `)))`
	}
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*)`+where, args...).Scan(&total); err != nil {
		return Page[Task]{}, mapError(err)
	}
	queryText := `SELECT ` + taskSelectFields + where + ` ORDER BY task.created_at DESC,task.id`
	queryText += fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	queryArgs := append(args, pageSize, (page-1)*pageSize)
	rows, err := s.pool.Query(ctx, queryText, queryArgs...)
	if err != nil {
		return Page[Task]{}, mapError(err)
	}
	items := make([]Task, 0)
	for rows.Next() {
		item, scanErr := scanTask(rows)
		if scanErr != nil {
			rows.Close()
			return Page[Task]{}, scanErr
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Page[Task]{}, err
	}
	rows.Close()
	if err := loadTaskTargets(ctx, s.pool, items); err != nil {
		return Page[Task]{}, err
	}
	return Page[Task]{Items: items, Page: page, PageSize: pageSize, Total: total}, nil
}

func (s *store) GetTask(ctx context.Context, scopeID, taskID string) (Task, error) {
	item, err := scanTask(s.pool.QueryRow(ctx, `SELECT `+taskSelectFields+` FROM inspection_tasks WHERE scope_id=$1::text AND id=$2::text AND deleted_at IS NULL`, scopeID, taskID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, mapError(err)
	}
	items := []Task{item}
	if err := loadTaskTargets(ctx, s.pool, items); err != nil {
		return Task{}, err
	}
	return items[0], nil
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

func loadTaskTargets(ctx context.Context, queryer taskTargetQueryer, tasks []Task) error {
	if len(tasks) == 0 {
		return nil
	}
	indexes := make(map[string]int, len(tasks))
	ids := make([]string, 0, len(tasks))
	for index := range tasks {
		tasks[index].TargetScopeIDs = []string{}
		tasks[index].TargetResourceIDs = []string{}
		tasks[index].TargetApplicationIDs = []string{}
		ids = append(ids, tasks[index].ID)
		indexes[tasks[index].ID] = index
	}
	rows, err := queryer.Query(ctx, `SELECT task_id::text,
		COALESCE(array_agg(scope_id::text ORDER BY scope_id::text) FILTER (WHERE scope_id IS NOT NULL),'{}'),
		COALESCE(array_agg(resource_id::text ORDER BY resource_id::text) FILTER (WHERE resource_id IS NOT NULL),'{}'),
		COALESCE(array_agg(application_id::text ORDER BY application_id::text) FILTER (WHERE application_id IS NOT NULL),'{}')
		FROM inspection_task_targets WHERE task_id=ANY($1::text[]) GROUP BY task_id`, ids)
	if err != nil {
		return mapError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var taskID string
		var scopes, resources, applications []string
		if err := rows.Scan(&taskID, &scopes, &resources, &applications); err != nil {
			return err
		}
		index, ok := indexes[taskID]
		if !ok {
			continue
		}
		tasks[index].TargetScopeIDs = scopes
		tasks[index].TargetResourceIDs = resources
		tasks[index].TargetApplicationIDs = applications
	}
	return rows.Err()
}

func (s *store) ResolveTargets(ctx context.Context, task Task) ([]string, error) {
	return resolveTargets(ctx, s.pool, task)
}

func resolveTargets(ctx context.Context, queryer taskTargetQueryer, task Task) ([]string, error) {
	labels, err := json.Marshal(task.TargetLabels)
	if err != nil {
		return nil, err
	}
	rows, err := queryer.Query(ctx, `WITH selected_scopes AS (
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
	if err := initializeInspectionSchedules(ctx, tx, now.UTC()); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `SELECT `+taskSelectFields+` FROM inspection_tasks WHERE status='active' AND deleted_at IS NULL AND next_run_at <= $1 ORDER BY next_run_at,id`, now.UTC())
	if err != nil {
		return 0, mapError(err)
	}
	due := []Task{}
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			rows.Close()
			return created, err
		}
		due = append(due, task)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return created, err
	}
	rows.Close()
	if err := loadTaskTargets(ctx, tx, due); err != nil {
		return created, err
	}
	// Updating a task takes the capability lock through its database trigger.
	// Freeze targets and enqueue the run in this same transaction.
	windowStart := now.UTC().Truncate(time.Minute)
	for _, task := range due {
		nextRun, err := nextInspectionRun(task.Cron, now)
		if err != nil {
			return 0, err
		}
		updated, err := tx.Exec(ctx, `UPDATE inspection_tasks SET next_run_at=$2 WHERE id=$1 AND status='active' AND deleted_at IS NULL AND next_run_at <= $3`, task.ID, nextRun, now)
		if err != nil {
			return 0, mapError(err)
		}
		if updated.RowsAffected() == 0 {
			continue
		}
		targets, err := resolveTargets(ctx, tx, task)
		if err != nil {
			return 0, err
		}
		if len(targets) == 0 {
			continue
		}
		if id, err := insertRun(ctx, tx, task, windowStart, windowStart.Add(time.Minute), targets, "schedule"); err != nil {
			return 0, err
		} else if id != "" {
			created++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, mapError(err)
	}
	return created, nil
}

func initializeInspectionSchedules(ctx context.Context, tx pgx.Tx, now time.Time) error {
	rows, err := tx.Query(ctx, `SELECT id::text,cron FROM inspection_tasks WHERE status='active' AND deleted_at IS NULL AND next_run_at IS NULL`)
	if err != nil {
		return mapError(err)
	}
	type scheduleRow struct{ id, expression string }
	items := []scheduleRow{}
	for rows.Next() {
		var item scheduleRow
		if err := rows.Scan(&item.id, &item.expression); err != nil {
			rows.Close()
			return err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, item := range items {
		next, err := nextInspectionRun(item.expression, now)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE inspection_tasks SET next_run_at=$2 WHERE id=$1::text AND next_run_at IS NULL`, item.id, next); err != nil {
			return mapError(err)
		}
	}
	return nil
}

func nextInspectionRun(expression string, after time.Time) (time.Time, error) {
	schedule, err := cron.ParseStandard(expression)
	if err != nil {
		return time.Time{}, err
	}
	return schedule.Next(after.In(time.Local)), nil
}

func (s *store) CreateManualRun(ctx context.Context, task Task, now time.Time, targets []string) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if err := capability.Lock(ctx, tx); err != nil {
		return "", err
	}
	trigger := "debug"
	if task.ID != "" {
		trigger = "manual"
		var available bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM inspection_tasks WHERE id=$1 AND scope_id=$2 AND deleted_at IS NULL)`, task.ID, task.ScopeID).Scan(&available); err != nil {
			return "", err
		}
		if !available {
			return "", ErrNotFound
		}
	}
	id, err := insertRun(ctx, tx, task, now.UTC(), now.UTC().Add(time.Nanosecond), targets, trigger)
	if err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}

func insertRun(ctx context.Context, tx pgx.Tx, task Task, start, end time.Time, targets []string, trigger string) (string, error) {
	taskRaw, err := json.Marshal(task)
	if err != nil {
		return "", err
	}
	var id string
	query := `INSERT INTO inspection_runs(task_id,scope_id,window_start,window_end,trigger,task_snapshot) VALUES(NULLIF($1,'')::text,$2::text,$3,$4,$5,$6::jsonb)`
	if trigger == "schedule" {
		query += ` ON CONFLICT(task_id,window_start) DO NOTHING`
	}
	query += ` RETURNING id::text`
	err = tx.QueryRow(ctx, query, task.ID, task.ScopeID, start, end, trigger, taskRaw).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", mapError(err)
	}
	if len(targets) == 0 {
		return "", fmt.Errorf("inspection run requires at least one frozen target")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO inspection_run_targets(run_id,resource_id)
		SELECT $1,resource_id FROM unnest($2::text[]) AS target(resource_id) ON CONFLICT DO NOTHING`, id, targets); err != nil {
		return "", mapError(err)
	}
	key := task.ID + ":" + trigger + ":" + start.UTC().Format(time.RFC3339Nano)
	if _, err = tx.Exec(ctx, `INSERT INTO inspection_jobs(run_id,idempotency_key,max_attempts) VALUES($1::text,$2,$3)`, id, key, task.Retries+1); err != nil {
		return "", mapError(err)
	}
	return id, nil
}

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
	err := s.pool.QueryRow(ctx, `SELECT id::text,COALESCE(task_id::text,''),scope_id::text,trigger,status,window_start,window_end,report_markdown,result_level,notification_requested,notification_reason,notification_level,notification_content,tool_call_count,total_tokens,partial,error_code,error_message,started_at,completed_at,execution_ids,evidence_ids,task_snapshot FROM inspection_runs WHERE id=$1::text`, id).Scan(&run.ID, &run.TaskID, &run.ScopeID, &run.Trigger, &run.Status, &run.WindowStart, &run.WindowEnd, &run.ReportMarkdown, &run.ResultLevel, &run.NotificationRequested, &run.NotificationReason, &run.NotificationLevel, &run.NotificationContent, &run.ToolCallCount, &run.TotalTokens, &run.Partial, &run.ErrorCode, &run.ErrorMessage, &run.StartedAt, &run.CompletedAt, &run.ExecutionIDs, &run.EvidenceIDs, &taskRaw)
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
	targetStates, err := s.listRunTargets(ctx, []string{id})
	if err != nil {
		return Run{}, Task{}, nil, err
	}
	run.TargetStates = targetStates[id]
	rows, err := s.pool.Query(ctx, `SELECT result FROM inspection_batch_reports WHERE run_id=$1 ORDER BY execution_id`, id)
	if err != nil {
		return Run{}, Task{}, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var batch ExecutionResult
		if err = rows.Scan(&batch); err != nil {
			return Run{}, Task{}, nil, err
		}
		run.CompletedBatches = append(run.CompletedBatches, batch)
	}
	if err = rows.Err(); err != nil {
		return Run{}, Task{}, nil, err
	}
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
	if _, err := tx.Exec(ctx, `UPDATE inspection_run_targets SET status='running',error_code='',updated_at=now() WHERE run_id=$1::text AND status IN ('pending','failed','not_checked','forbidden','cancelled','running')`, job.RunID); err != nil {
		return mapError(err)
	}
	return tx.Commit(ctx)
}

// Commit only reusable observations. CompleteRun handles failed targets and
// skips successes already committed here, including their tool counters.
func (s *store) Checkpoint(ctx context.Context, job Job, batch ExecutionResult) error {
	states := batch.TargetStates
	var completed []TargetState
	for _, state := range states {
		if state.Status == "succeeded" && state.ExecutionID != "" && len(state.EvidenceIDs) > 0 {
			completed = append(completed, state)
		}
	}
	if len(completed) == 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, _, err = lockJob(ctx, tx, job); err != nil {
		return err
	}
	if len(completed) == len(states) && !batch.Partial && len(batch.ExecutionIDs) == 1 && strings.TrimSpace(batch.ReportMarkdown) != "" {
		if _, err = tx.Exec(ctx, `INSERT INTO inspection_batch_reports(run_id,execution_id,result) VALUES($1,$2,$3)`, job.RunID, batch.ExecutionIDs[0], batch); err != nil {
			return err
		}
	}
	if err = persistTargetStates(ctx, tx, job.RunID, completed); err != nil {
		return err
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
	if runErr == nil {
		incomplete, err := runHasIncompleteTargets(ctx, tx, runID)
		if err != nil {
			return err
		}
		if incomplete {
			runErr = errors.New("inspection target coverage is incomplete")
		}
	}
	status := RunSucceeded
	if runErr != nil {
		status = RunFailed
	}
	if errors.Is(runErr, context.Canceled) {
		status = RunCancelled
	}
	partial := result.Partial || runErr != nil && (strings.TrimSpace(result.ReportMarkdown) != "" || len(result.EvidenceIDs) > 0)
	retrying := runErr != nil && !IsInvalid(runErr) && attempt < maxAttempts && !taskDeleted && !errors.Is(runErr, context.Canceled)
	if retrying {
		status = RunQueued
	} else {
		if err := closeUnfinishedTargets(ctx, tx, runID, errors.Is(runErr, context.Canceled)); err != nil {
			return err
		}
	}
	if attempt > 1 {
		previous, err := loadPreviousExecutionResult(ctx, tx, runID)
		if err != nil {
			return err
		}
		result = mergeExecutionAttempt(previous, result, runErr == nil)
		partial = partial || runErr != nil && strings.TrimSpace(result.ReportMarkdown) != ""
	}
	if runErr != nil && !retrying {
		result.ResultLevel = MaxResultLevel(result.ResultLevel, ResultWarning)
		result.NotificationRequested = false
		if strings.TrimSpace(result.NotificationReason) == "" {
			result.NotificationReason = errorText(runErr)
		}
	}
	if trigger == "manual" || trigger == "debug" {
		result.NotificationRequested = false
		result.NotificationReason = "手动试运行不通知"
	}
	if result.NotificationRequested && result.NotificationLevel == "" {
		result.NotificationLevel = result.ResultLevel
	}
	completedAtSQL := "now()"
	if retrying {
		completedAtSQL = "NULL"
	}
	updateRunSQL := `UPDATE inspection_runs SET status=$2,report_markdown=$3,result_level=$4,notification_requested=$5,notification_reason=$6,notification_level=$14,notification_content=$15,tool_call_count=$7,total_tokens=$8,partial=$9,error_code=$10,error_message=$11,execution_ids=COALESCE($12::text[], '{}'),evidence_ids=COALESCE($13::text[], '{}'),completed_at=` + completedAtSQL + `,updated_at=now() WHERE id=$1::text`
	tag, err := tx.Exec(ctx, updateRunSQL, runID, status, result.ReportMarkdown, result.ResultLevel, result.NotificationRequested, result.NotificationReason, result.ToolCallCount, result.TotalTokens, partial, errorCode(runErr), errorText(runErr), result.ExecutionIDs, result.EvidenceIDs, result.NotificationLevel, result.NotificationContent)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	if len(result.Events) > 0 {
		var taskID, scopeID string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(task_id,''),scope_id FROM inspection_runs WHERE id=$1`, runID).Scan(&taskID, &scopeID); err != nil {
			return err
		}
		for _, event := range distinctEvents(result.Events) {
			if _, err := tx.Exec(ctx, `INSERT INTO inspection_events(run_id,task_id,scope_id,level,title) VALUES($1::text,NULLIF($2,'')::text,$3::text,$4,$5) ON CONFLICT(run_id,level,title) DO NOTHING`, runID, taskID, scopeID, event.Level, event.Title); err != nil {
				return mapError(err)
			}
		}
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
	if !result.NotificationRequested {
		return tx.Commit(ctx)
	}
	if err := s.createRunNotifications(ctx, tx, runID, result, status, partial, runErr); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *store) createRunNotifications(ctx context.Context, tx pgx.Tx, runID string, result ExecutionResult, status string, partial bool, runErr error) error {
	var taskRaw []byte
	var windowStart, windowEnd time.Time
	var trigger string
	var startedAt, completedAt *time.Time
	if err := tx.QueryRow(ctx, `SELECT task_snapshot,trigger,window_start,window_end,started_at,completed_at FROM inspection_runs WHERE id=$1::text`, runID).Scan(&taskRaw, &trigger, &windowStart, &windowEnd, &startedAt, &completedAt); err != nil {
		return mapError(err)
	}
	var task Task
	if err := json.Unmarshal(taskRaw, &task); err != nil {
		return err
	}
	var targets []string
	var checked int
	if err := tx.QueryRow(ctx, `SELECT array_agg(resource_id ORDER BY resource_id),count(*) FILTER (WHERE status='succeeded') FROM inspection_run_targets WHERE run_id=$1`, runID).Scan(&targets, &checked); err != nil {
		return err
	}
	events := distinctEvents(result.Events)
	if runErr != nil {
		rows, err := tx.Query(ctx, `SELECT level,title FROM inspection_events WHERE run_id=$1 ORDER BY created_at,id`, runID)
		if err != nil {
			return err
		}
		events, err = pgx.CollectRows(rows, pgx.RowToStructByPos[EventInput])
		if err != nil {
			return err
		}
	}
	rules, err := s.matchNotificationRules(ctx, tx, task, result.NotificationLevel)
	if err != nil {
		return err
	}
	run := Run{
		ID: runID, TaskID: task.ID, ScopeID: task.ScopeID, Trigger: trigger,
		Status: status, WindowStart: windowStart, WindowEnd: windowEnd,
		ReportMarkdown: result.ReportMarkdown, ResultLevel: result.ResultLevel,
		NotificationRequested: true, NotificationReason: result.NotificationReason, NotificationLevel: result.NotificationLevel, NotificationContent: result.NotificationContent,
		ToolCallCount: result.ToolCallCount, TotalTokens: result.TotalTokens,
		Partial: partial, ErrorCode: errorCode(runErr), ErrorMessage: errorText(runErr),
		StartedAt: startedAt, CompletedAt: completedAt,
	}
	for _, matched := range rules {
		for _, channel := range matched.Templates {
			channelRule := matched.Rule
			channelRule.SubjectTemplate = channel.SubjectTemplate
			channelRule.BodyTemplate = channel.BodyTemplate
			subject, message := renderNotificationTemplate(channelRule, task, run, matched.ScopeType, targets, events)
			if result.NotificationContent == "" {
				message += fmt.Sprintf("\n\n目标覆盖：%d / %d", checked, len(targets))
			}
			if _, err := tx.Exec(ctx, `INSERT INTO inspection_run_notifications(run_id,scope_id,rule_id,channel_id,subject,message,body_format,max_attempts) VALUES($1::text,$2::text,$3::text,$4::text,$5,$6,$7,3) ON CONFLICT(run_id,rule_id,channel_id) DO NOTHING`, runID, task.ScopeID, matched.Rule.ID, channel.ChannelID, subject, message, channel.BodyFormat); err != nil {
				return mapError(err)
			}
		}
	}
	return nil
}

func persistTargetStates(ctx context.Context, tx pgx.Tx, runID string, states []TargetState) error {
	for _, target := range states {
		if target.Status == "succeeded" && (len(target.EvidenceIDs) == 0 || target.ExecutionID == "") {
			target.Status, target.ErrorCode = "failed", "missing_evidence"
		}
		_, err := tx.Exec(ctx, `UPDATE inspection_run_targets SET status=$3,tool_calls=tool_calls+$4,error_code=$5,
			execution_id=$6,evidence_ids=COALESCE($7::text[], '{}'),updated_at=now()
			WHERE run_id=$1 AND resource_id=$2 AND status <> 'succeeded'`, runID, target.ResourceID, target.Status, target.ToolCalls, target.ErrorCode, target.ExecutionID, target.EvidenceIDs)
		if err != nil {
			return mapError(err)
		}
	}
	return nil
}

func runHasIncompleteTargets(ctx context.Context, tx pgx.Tx, runID string) (bool, error) {
	var incomplete bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inspection_run_targets
		WHERE run_id=$1 AND (status <> 'succeeded' OR cardinality(evidence_ids)=0 OR execution_id=''))`, runID).Scan(&incomplete)
	return incomplete, err
}

func closeUnfinishedTargets(ctx context.Context, tx pgx.Tx, runID string, cancelled bool) error {
	status, code := "not_checked", "not_reported"
	if cancelled {
		status, code = "cancelled", "cancelled"
	}
	_, err := tx.Exec(ctx, `UPDATE inspection_run_targets SET status=$2,error_code=$3,updated_at=now() WHERE run_id=$1 AND status IN ('pending','running')`, runID, status, code)
	return mapError(err)
}

func loadPreviousExecutionResult(ctx context.Context, tx pgx.Tx, runID string) (ExecutionResult, error) {
	var result ExecutionResult
	err := tx.QueryRow(ctx, `SELECT report_markdown,result_level,notification_requested,notification_reason,notification_level,notification_content,tool_call_count,total_tokens,execution_ids,evidence_ids FROM inspection_runs WHERE id=$1`, runID).
		Scan(&result.ReportMarkdown, &result.ResultLevel, &result.NotificationRequested, &result.NotificationReason, &result.NotificationLevel, &result.NotificationContent, &result.ToolCallCount, &result.TotalTokens, &result.ExecutionIDs, &result.EvidenceIDs)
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
	// A nonempty attempt already includes all reauthorized checkpoints.
	if current.ReportMarkdown == "" && len(current.TargetStates) == 0 && !current.Partial {
		current.ReportMarkdown = previous.ReportMarkdown
	}
	current.ResultLevel = MaxResultLevel(previous.ResultLevel, current.ResultLevel)
	current.NotificationRequested = false
	return current
}

func (s *store) ListRunsPage(ctx context.Context, scopeID, taskID string, limit int, cursor *RunCursor) ([]Run, bool, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	var beforeCreatedAt, beforeID any
	if cursor != nil {
		beforeCreatedAt, beforeID = cursor.WindowStart, cursor.ID
	}
	query := `WITH RECURSIVE visible_scopes(id) AS (
		SELECT id FROM scopes WHERE id=$1::text AND status='active' AND deleted_at IS NULL
		UNION
		SELECT child.id FROM scopes child JOIN visible_scopes parent ON child.parent_scope_id=parent.id WHERE child.status='active' AND child.deleted_at IS NULL
	) SELECT id::text,COALESCE(task_id::text,''),COALESCE(task_snapshot->>'name','巡检任务'),scope_id::text,trigger,status,window_start,window_end,report_markdown,result_level,notification_requested,notification_reason,notification_level,notification_content,tool_call_count,total_tokens,partial,error_code,error_message,started_at,completed_at,execution_ids,evidence_ids FROM inspection_runs WHERE scope_id IN (SELECT id FROM visible_scopes) AND ($2 = '' OR task_id=$2::text) AND ($3::timestamptz IS NULL OR (window_start,id)<($3::timestamptz,$4::text)) ORDER BY window_start DESC,id DESC LIMIT $5`
	args := []any{scopeID, taskID, beforeCreatedAt, beforeID, limit + 1}
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, false, mapError(err)
	}
	defer rows.Close()
	items := []Run{}
	for rows.Next() {
		var item Run
		if err := rows.Scan(&item.ID, &item.TaskID, &item.TaskName, &item.ScopeID, &item.Trigger, &item.Status, &item.WindowStart, &item.WindowEnd, &item.ReportMarkdown, &item.ResultLevel, &item.NotificationRequested, &item.NotificationReason, &item.NotificationLevel, &item.NotificationContent, &item.ToolCallCount, &item.TotalTokens, &item.Partial, &item.ErrorCode, &item.ErrorMessage, &item.StartedAt, &item.CompletedAt, &item.ExecutionIDs, &item.EvidenceIDs); err != nil {
			return nil, false, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	states, err := s.listRunTargets(ctx, ids)
	if err != nil {
		return nil, false, err
	}
	for i := range items {
		items[i].TargetStates = states[items[i].ID]
	}
	return items, hasMore, nil
}

func (s *store) listRunTargets(ctx context.Context, runIDs []string) (map[string][]TargetState, error) {
	rows, err := s.pool.Query(ctx, `SELECT run_id,resource_id,status,tool_calls,error_code,execution_id,evidence_ids FROM inspection_run_targets WHERE run_id=ANY($1::text[]) ORDER BY run_id,resource_id`, runIDs)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	items := make(map[string][]TargetState, len(runIDs))
	for rows.Next() {
		var runID string
		var item TargetState
		if err := rows.Scan(&runID, &item.ResourceID, &item.Status, &item.ToolCalls, &item.ErrorCode, &item.ExecutionID, &item.EvidenceIDs); err != nil {
			return nil, err
		}
		items[runID] = append(items[runID], item)
	}
	return items, rows.Err()
}

func (s *store) ListEventsPage(ctx context.Context, scopeID, level string, limit int, cursor *pagination.Position) ([]Event, bool, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	beforeCreatedAt, beforeID := cursor.Values()
	query := `WITH RECURSIVE visible_scopes(id) AS (
		SELECT id FROM scopes WHERE id=$1::text AND status='active' AND deleted_at IS NULL
		UNION
		SELECT child.id FROM scopes child JOIN visible_scopes parent ON child.parent_scope_id=parent.id WHERE child.status='active' AND child.deleted_at IS NULL
	) SELECT event.id::text,event.run_id::text,COALESCE(event.task_id::text,''),COALESCE(run.task_snapshot->>'name','巡检任务'),event.scope_id::text,event.level,event.title,event.created_at
	FROM inspection_events event JOIN inspection_runs run ON run.id=event.run_id
	WHERE event.scope_id IN (SELECT id FROM visible_scopes) AND ($2='' OR event.level=$2)
	AND ($3::timestamptz IS NULL OR (event.created_at,event.id)<($3::timestamptz,$4::text))
	ORDER BY event.created_at DESC,event.id DESC LIMIT $5`
	args := []any{scopeID, level, beforeCreatedAt, beforeID, limit + 1}
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, false, mapError(err)
	}
	defer rows.Close()
	items := make([]Event, 0, limit+1)
	for rows.Next() {
		var item Event
		if err := rows.Scan(&item.ID, &item.RunID, &item.TaskID, &item.TaskName, &item.ScopeID, &item.Level, &item.Title, &item.CreatedAt); err != nil {
			return nil, false, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	return items, hasMore, nil
}

func (s *store) Summary(ctx context.Context, scopeID string) (Summary, error) {
	var item Summary
	now := time.Now().In(time.Local)
	localDayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local).UTC()
	err := s.pool.QueryRow(ctx, `WITH RECURSIVE visible_scopes(id) AS (
		SELECT id FROM scopes WHERE id=$1::text AND status='active' AND deleted_at IS NULL
		UNION
		SELECT child.id FROM scopes child JOIN visible_scopes parent ON child.parent_scope_id=parent.id WHERE child.status='active' AND child.deleted_at IS NULL
	) SELECT
		(SELECT count(*) FROM inspection_tasks WHERE deleted_at IS NULL AND scope_id IN (SELECT id FROM visible_scopes)),
		(SELECT count(*) FROM inspection_tasks WHERE deleted_at IS NULL AND status='active' AND scope_id IN (SELECT id FROM visible_scopes)),
		(SELECT count(*) FROM inspection_runs WHERE status='queued' AND window_start>=$2 AND scope_id IN (SELECT id FROM visible_scopes)),
		(SELECT count(*) FROM inspection_runs WHERE window_start>=$2 AND scope_id IN (SELECT id FROM visible_scopes)),
		(SELECT count(*) FROM inspection_runs WHERE status='succeeded' AND window_start>=$2 AND scope_id IN (SELECT id FROM visible_scopes)),
		(SELECT count(*) FROM inspection_runs WHERE status='failed' AND window_start>=$2 AND scope_id IN (SELECT id FROM visible_scopes)),
		(SELECT count(*) FROM inspection_events WHERE created_at>=$2 AND scope_id IN (SELECT id FROM visible_scopes))`, scopeID, localDayStart).Scan(&item.TaskCount, &item.ActiveTaskCount, &item.TodayQueuedRuns, &item.TodayRunCount, &item.TodaySucceededRuns, &item.TodayFailedRuns, &item.TodayEventCount)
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

func (s *store) ClaimNotification(ctx context.Context, id, owner string, lease time.Duration) (NotificationJob, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return NotificationJob{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var item NotificationJob
	err = tx.QueryRow(ctx, `WITH next AS (
		SELECT id FROM inspection_run_notifications
		WHERE id=$3 AND ((status='queued' AND available_at<=now()) OR (status='leased' AND lease_expires_at<now()))
		ORDER BY available_at,id FOR UPDATE SKIP LOCKED LIMIT 1
	) UPDATE inspection_run_notifications job
	SET status='leased',attempt=attempt+1,lease_owner=$1,lease_expires_at=now()+$2::interval,updated_at=now()
	FROM next WHERE job.id=next.id
	RETURNING job.id::text,job.run_id::text,job.scope_id::text,job.channel_id::text,job.subject,job.message,job.body_format,job.attempt,job.max_attempts`, owner, lease.String(), id).Scan(&item.ID, &item.RunID, &item.ScopeID, &item.ChannelID, &item.Subject, &item.Message, &item.BodyFormat, &item.Attempt, &item.MaxAttempts)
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

func distinctEvents(values []EventInput) []EventInput {
	seen := make(map[string]bool, len(values))
	items := make([]EventInput, 0, len(values))
	for _, value := range values {
		value.Level = strings.ToLower(strings.TrimSpace(value.Level))
		value.Title = strings.TrimSpace(value.Title)
		if (value.Level != "info" && value.Level != ResultCritical && value.Level != ResultWarning && value.Level != ResultNotice) || value.Title == "" || len([]rune(value.Title)) > 500 {
			continue
		}
		key := value.Level + "\x00" + value.Title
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
