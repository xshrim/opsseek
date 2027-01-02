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

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/notification"

	"opsseek/backend/pagination"
)

type Store interface {
	serviceStore
	ScheduleDue(context.Context, time.Time) (int, error)
	ClaimJob(context.Context, string, string, time.Duration) (Job, bool, error)
	Heartbeat(context.Context, Job, time.Duration) (bool, error)
	GetRun(context.Context, string) (Run, Task, []string, error)
	StartRun(context.Context, Job) error
	CompleteRun(context.Context, Job, ExecutionResult, error) error

	DispatchNotification(context.Context) (bool, error)
	ClaimNotification(context.Context, string, string, time.Duration) (NotificationJob, bool, error)
	StartNotificationAttempt(context.Context, NotificationJob, string, string, string, []string) error
	FinishNotification(context.Context, NotificationJob, string, error) error
}

type store struct {
	pool      *pgxpool.Pool
	previews  draftCache
	templates notification.TemplateCache
}

func NewStore(pool *pgxpool.Pool) Store { return &store{pool: pool} }

const taskSelectFields = `id::text,scope_id::text,name,description,cron,provider_id,model_name,status,labels,
	COALESCE(expert_id::text,''),COALESCE(expert_version_id::text,''),
	COALESCE(expert_group_id::text,''),COALESCE(expert_group_version_id::text,''),
	COALESCE(skill_id::text,''),COALESCE(skill_version_id::text,''),timeout_seconds,
	retries,max_tool_calls,max_tokens,collaboration,COALESCE(created_by::text,''),COALESCE(updated_by::text,''),revision,
 ARRAY(SELECT scope_id FROM inspection_task_targets WHERE task_id=task.id AND scope_id IS NOT NULL ORDER BY scope_id),
 ARRAY(SELECT resource_id FROM inspection_task_targets WHERE task_id=task.id AND resource_id IS NOT NULL ORDER BY resource_id),
 ARRAY(SELECT application_id FROM inspection_task_targets WHERE task_id=task.id AND application_id IS NOT NULL ORDER BY application_id)`

type taskTargetQueryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (s *store) ContainsScopes(ctx context.Context, root string, targets []string) (bool, error) {
	var contains bool
	err := s.pool.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM unnest($2::text[]) AS t(id) WHERE resource_scope_contains($1,t.id) IS NOT TRUE)`, root, targets).Scan(&contains)
	return contains, err
}

func (s *store) CreateTask(ctx context.Context, input Task, actorID string) (Task, error) {
	return s.saveTask(ctx, input, actorID, false)
}

func (s *store) UpdateTask(ctx context.Context, input Task, actorID string) (Task, error) {
	return s.saveTask(ctx, input, actorID, true)
}

func (s *store) saveTask(ctx context.Context, input Task, actorID string, update bool) (Task, error) {
	if input.Collaboration == 0 {
		input.Collaboration = 2
	}
	if input.Labels == nil {
		input.Labels = map[string]string{}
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
	query := `INSERT INTO inspection_tasks (scope_id,name,description,cron,status,labels,expert_id,expert_version_id,expert_group_id,expert_group_version_id,skill_id,skill_version_id,timeout_seconds,retries,max_tool_calls,max_tokens,created_by,updated_by,next_run_at,provider_id,model_name,collaboration)
		VALUES ($1::text,$2,$3,$4,$5,$6::jsonb,NULLIF($7,'')::text,NULLIF($8,'')::text,NULLIF($9,'')::text,NULLIF($10,'')::text,NULLIF($11,'')::text,NULLIF($12,'')::text,$13,$14,$15,$16,NULLIF($17,'')::text,NULLIF($17,'')::text,$18,$19,$20,$21) RETURNING id::text,COALESCE(created_by::text,''),COALESCE(updated_by::text,''),revision`
	if update {
		query = `UPDATE inspection_tasks SET revision=revision+1,provider_id=$19,model_name=$20,collaboration=$21,name=$2,description=$3,cron=$4,status=$5,labels=$6::jsonb,expert_id=NULLIF($7,'')::text,expert_version_id=NULLIF($8,'')::text,expert_group_id=NULLIF($9,'')::text,expert_group_version_id=NULLIF($10,'')::text,skill_id=NULLIF($11,'')::text,skill_version_id=NULLIF($12,'')::text,timeout_seconds=$13,retries=$14,max_tool_calls=$15,max_tokens=$16,updated_by=NULLIF($17,'')::text,updated_at=now(),next_run_at=CASE WHEN status=$5 AND cron=$4 THEN next_run_at ELSE $18 END WHERE scope_id=$1::text AND id=$22::text AND revision=$23 AND deleted_at IS NULL RETURNING id::text,COALESCE(created_by::text,''),COALESCE(updated_by::text,''),revision`
	}
	args := []any{
		input.ScopeID, input.Name, input.Description, input.Cron, input.Status, labels,
		input.ExpertID, input.ExpertVersionID, input.ExpertGroupID, input.ExpertGroupVersionID, input.SkillID, input.SkillVersionID,
		input.TimeoutSeconds, input.Retries, input.MaxToolCalls, input.MaxTokens, actorID, nextRunAt, input.ProviderID, input.ModelName, input.Collaboration}
	if update {
		args = append(args, input.ID, input.Revision)
	}
	err = tx.QueryRow(ctx, query, args...).Scan(&id, &input.CreatedBy, &input.UpdatedBy, &input.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, ErrConflict
	}
	if err != nil {
		return Task{}, mapError(err)
	}
	if update {
		if _, err := tx.Exec(ctx, `DELETE FROM inspection_task_targets WHERE task_id=$1::text`, id); err != nil {
			return Task{}, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO inspection_task_targets(task_id,resource_id,scope_id,application_id)
 SELECT $1,id,NULL,NULL FROM unnest($2::text[]) t(id)
 UNION ALL SELECT $1,NULL,id,NULL FROM unnest($3::text[]) t(id)
 UNION ALL SELECT $1,NULL,NULL,id FROM unnest($4::text[]) t(id)`, id, input.TargetResourceIDs, input.TargetScopeIDs, input.TargetApplicationIDs); err != nil {
		return Task{}, mapError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Task{}, err
	}
	input.ID = id
	return input, nil
}

// Filter after walking the tree so an intermediate scope need not be readable.
func visibleInspectionScopes(ctx context.Context, parameter int) (string, []string) {
	var allowed []string
	if filter, ok := authorization.ScopeFilterFromContext(ctx); ok {
		allowed = append([]string{}, filter.ScopeIDs...)
	}
	return fmt.Sprintf(`WITH RECURSIVE descendants(id) AS (
		SELECT id FROM scopes WHERE id=$1::text AND status='active' AND deleted_at IS NULL
		UNION
		SELECT child.id FROM scopes child JOIN descendants parent ON child.parent_scope_id=parent.id WHERE child.status='active' AND child.deleted_at IS NULL
	), visible_scopes AS (
		SELECT id FROM descendants WHERE $%[1]d::text[] IS NULL OR id=ANY($%[1]d::text[])
	) `, parameter), allowed
}

// Lists include the authorized inspection subtree plus read-only inherited
// summaries. Require a complete active chain up to the root.
func visibleNotificationScopes(ctx context.Context) (string, []string) {
	cte, allowed := visibleInspectionScopes(ctx, 2)
	return cte + `, ancestors(id,parent_id) AS (
		SELECT id,parent_scope_id FROM scopes WHERE id=$1 AND status='active' AND deleted_at IS NULL
		UNION
		SELECT s.id,s.parent_scope_id FROM scopes s JOIN ancestors a ON s.id=a.parent_id
		WHERE s.status='active' AND s.deleted_at IS NULL
	), notification_scopes AS (
		SELECT id,inherited FROM (
			SELECT id,false AS inherited FROM visible_scopes
			UNION ALL
			SELECT id,true FROM ancestors WHERE id<>$1
		) candidates WHERE EXISTS (SELECT 1 FROM ancestors WHERE parent_id IS NULL)
	) `, allowed
}

func likePattern(value string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value) + "%"
}

const latestTaskRun = `(SELECT jsonb_build_object('id',r.id,'window_start',r.window_start,'status',r.status)
 FROM inspection_runs r WHERE r.scope_id=task.scope_id AND r.task_id=task.id AND r.trigger<>'debug'
 ORDER BY r.window_start DESC,r.id DESC LIMIT 1)`

func (s *store) ListTasksPage(ctx context.Context, scopeID string, filter TaskFilter, page, pageSize int) (Page[Task], error) {
	if page < 1 || pageSize < 1 || pageSize > pagination.MaxLimit {
		return Page[Task]{}, invalid("page must be positive and page_size must be between 1 and 200")
	}
	cte, allowed := visibleInspectionScopes(ctx, 2)
	where := ` FROM inspection_tasks task WHERE task.scope_id IN (SELECT id FROM visible_scopes) AND task.deleted_at IS NULL`
	args := []any{scopeID, allowed}
	if filter.TaskID != "" {
		args = append(args, filter.TaskID)
		where += fmt.Sprintf(" AND task.id=$%d", len(args))
	}
	const targetMatch = `EXISTS (SELECT 1 FROM inspection_task_targets t WHERE t.task_id=task.id AND coalesce(t.resource_id,t.scope_id,t.application_id) ILIKE $%[1]d)`
	add := func(value, condition string) {
		if value = strings.TrimSpace(value); value != "" {
			args = append(args, likePattern(value))
			where += " AND " + fmt.Sprintf(condition, len(args))
		}
	}
	add(filter.Name, "task.name ILIKE $%d")
	add(filter.Schedule, "task.cron ILIKE $%d")
	add(filter.Target, targetMatch)
	if filter.Status != "" {
		args = append(args, filter.Status)
		where += fmt.Sprintf(" AND task.status=$%d", len(args))
	}
	for _, term := range strings.Fields(filter.Query) {
		add(term, "(task.name ILIKE $%[1]d OR task.description ILIKE $%[1]d OR task.cron ILIKE $%[1]d OR task.status ILIKE $%[1]d OR task.labels::text ILIKE $%[1]d OR task.model_name ILIKE $%[1]d OR "+targetMatch+")")
	}
	result := Page[Task]{Page: page, PageSize: pageSize}
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, cte+"SELECT count(*)"+where, args...).Scan(&result.Total); err != nil {
			return err
		}
		query := cte + "SELECT " + taskSelectFields + "," + latestTaskRun + where + " ORDER BY task.created_at DESC,task.id" + fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
		rows, err := tx.Query(ctx, query, append(args, pageSize, (page-1)*pageSize)...)
		if err != nil {
			return err
		}
		result.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Task, error) {
			var latest *TaskRunSummary
			task, err := scanTask(row, &latest)
			task.LastRun = latest
			return task, err
		})
		return err
	})
	if err != nil {
		return Page[Task]{}, mapError(err)
	}
	return result, nil
}

func collectTasks(rows pgx.Rows) ([]Task, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Task, error) { return scanTask(row) })
}

func (s *store) GetTask(ctx context.Context, scopeID, taskID string) (Task, error) {
	item, err := scanTask(s.pool.QueryRow(ctx, `SELECT `+taskSelectFields+` FROM inspection_tasks task WHERE scope_id=$1::text AND id=$2::text AND deleted_at IS NULL`, scopeID, taskID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, mapError(err)
	}
	return item, nil
}

func scanTask(row pgx.Row, extra ...any) (Task, error) {
	var item Task
	fields := []any{&item.ID, &item.ScopeID, &item.Name, &item.Description, &item.Cron, &item.ProviderID, &item.ModelName, &item.Status, &item.Labels, &item.ExpertID, &item.ExpertVersionID, &item.ExpertGroupID, &item.ExpertGroupVersionID, &item.SkillID, &item.SkillVersionID, &item.TimeoutSeconds, &item.Retries, &item.MaxToolCalls, &item.MaxTokens, &item.Collaboration, &item.CreatedBy, &item.UpdatedBy, &item.Revision, &item.TargetScopeIDs, &item.TargetResourceIDs, &item.TargetApplicationIDs}
	if err := row.Scan(append(fields, extra...)...); err != nil {
		return Task{}, err
	}
	return item, nil
}

func (s *store) SetTaskStatus(ctx context.Context, task Task, actor string) error {
	var next *time.Time
	if task.Status == TaskActive {
		at, err := nextInspectionRun(task.Cron, time.Now())
		if err != nil {
			return err
		}
		next = &at
	}
	tag, err := s.pool.Exec(ctx, `UPDATE inspection_tasks SET status=$3,next_run_at=$4,updated_at=now(),updated_by=NULLIF($5,''),
 revision=revision+1
 WHERE id=$1 AND scope_id=$2 AND revision=$6 AND deleted_at IS NULL`, task.ID, task.ScopeID, task.Status, next, actor, task.Revision)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}
func errorCode(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, errBudgetExhausted) {
		return "budget_exhausted"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	return "execution"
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
	text := engine.SafeDisplayText(strings.TrimSpace(strings.ReplaceAll(err.Error(), "\x00", "")))
	if len(text) > 2000 {
		text = text[:2000]
	}
	return strings.ToValidUTF8(text, "")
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
