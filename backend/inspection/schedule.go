package inspection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/robfig/cron/v3"
	"opsseek/backend/authorization"
	"opsseek/backend/capability"
)

const activeScheduleScopes = `WITH RECURSIVE active_scopes(id) AS (
	SELECT id FROM scopes WHERE parent_scope_id IS NULL AND status='active' AND deleted_at IS NULL
	UNION
	SELECT child.id FROM scopes child JOIN active_scopes parent ON child.parent_scope_id=parent.id WHERE child.status='active' AND child.deleted_at IS NULL
) `

const scheduleBatchSize = 50

func (s *store) ScheduleDue(ctx context.Context, now time.Time) (int, error) {
	var pass schedulePass
	for {
		more, err := s.scheduleBatch(ctx, now, &pass)
		if err != nil || !more {
			return pass.created, errors.Join(err, errors.Join(pass.failures...))
		}
	}
}

// Exclude failed tasks only for this pass. They remain due for the next tick.
type schedulePass struct {
	created   int
	failedIDs []string
	failures  []error
}

func (s *store) scheduleBatch(ctx context.Context, now time.Time, pass *schedulePass) (more bool, runErr error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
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
		return false, err
	}
	if err := capability.Lock(ctx, tx); err != nil {
		return false, err
	}
	rows, err := tx.Query(ctx, activeScheduleScopes+`SELECT `+taskSelectFields+` FROM inspection_tasks task WHERE id<>ALL($3::text[]) AND scope_id IN (SELECT id FROM active_scopes) AND status='active' AND deleted_at IS NULL AND next_run_at <= $1 ORDER BY next_run_at,id LIMIT $2 FOR UPDATE`, now.UTC(), scheduleBatchSize, append([]string{}, pass.failedIDs...))
	if err != nil {
		return false, mapError(err)
	}
	due, err := collectTasks(rows)
	if err != nil {
		return false, err
	}
	created := 0
	for _, task := range due {
		// A nested transaction is a savepoint. A failed insert must also undo
		// this task's schedule advance, without undoing successful siblings.
		var queued bool
		err := pgx.BeginFunc(ctx, tx, func(inner pgx.Tx) error {
			var err error
			queued, err = scheduleTask(ctx, inner, task, now)
			return err
		})
		if err != nil {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			pass.failedIDs = append(pass.failedIDs, task.ID)
			pass.failures = append(pass.failures, fmt.Errorf("schedule inspection task %s: %w", task.ID, err))
			continue
		}
		if queued {
			created++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, mapError(err)
	}
	pass.created += created
	return len(due) == scheduleBatchSize, nil
}

func scheduleTask(ctx context.Context, tx pgx.Tx, task Task, now time.Time) (bool, error) {
	next, err := nextInspectionRun(task.Cron, now)
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, "UPDATE inspection_tasks SET next_run_at=$2 WHERE id=$1", task.ID, next); err != nil {
		return false, mapError(err)
	}
	targets, err := resolveTargets(ctx, tx, task)
	if err != nil {
		return false, err
	}
	start := now.UTC().Truncate(time.Minute)
	id, err := insertRun(ctx, tx, task, start, targets, "schedule")
	return id != "" && !targets.empty(), err
}

func nextInspectionRun(expression string, after time.Time) (time.Time, error) {
	var next [1]time.Time
	err := inspectionRunTimes(expression, after, next[:])
	return next[0], err
}

func PreviewSchedule(expression string, after time.Time) ([3]time.Time, error) {
	var times [3]time.Time
	err := inspectionRunTimes(expression, after, times[:])
	return times, err
}

func inspectionRunTimes(expression string, after time.Time, times []time.Time) error {
	expression = strings.TrimSpace(expression)
	if len(expression) > 200 || strings.Contains(expression, "=") || (!strings.HasPrefix(expression, "@") && len(strings.Fields(expression)) != 5) {
		return invalid("请按分、时、日、月、周填写五段 Cron 表达式")
	}
	if interval, ok := strings.CutPrefix(expression, "@every "); ok {
		duration, err := time.ParseDuration(interval)
		if err != nil || duration < time.Minute || duration%time.Minute != 0 {
			return invalid("巡检间隔必须是至少 1 分钟的整分钟数")
		}
	}
	schedule, err := cron.ParseStandard(expression)
	if err != nil {
		return invalid("Cron 格式或取值无效，星期范围为 0 至 6，周日为 0")
	}
	next := after.In(time.Local)
	for i := range times {
		next = schedule.Next(next)
		if next.IsZero() {
			return invalid("定时计划没有可用的下次执行时间")
		}
		times[i] = next
	}
	return nil
}

func (s *store) CreateManualRun(ctx context.Context, task Task, now time.Time) (string, error) {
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
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM inspection_tasks WHERE id=$1 AND scope_id=$2 AND deleted_at IS NULL AND status='active' AND revision=$3)`, task.ID, task.ScopeID, task.Revision).Scan(&available); err != nil {
			return "", err
		}
		if !available {
			return "", ErrNotFound
		}
	}
	selection, err := resolveTargets(ctx, tx, task)
	if err != nil {
		return "", err
	}
	if selection.empty() {
		if task.ID != "" {
			return "", ErrConflict
		}
		return "", invalid("no executable inspection targets")
	}
	id, err := insertRun(ctx, tx, task, now.UTC(), selection, trigger)
	if err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}

func insertRun(ctx context.Context, tx pgx.Tx, task Task, start time.Time, targets targetSelection, trigger string) (string, error) {
	taskRaw, err := json.Marshal(runSnapshot{Task: task, DebugTaskID: task.debugTaskID, Applications: targets.applications})
	if err != nil {
		return "", err
	}
	var id string
	query := `INSERT INTO inspection_runs(task_id,scope_id,window_start,trigger,task_snapshot,triggered_by)
 SELECT NULLIF($1,''),s.id,$3,$4,
 $5::jsonb || jsonb_build_object('scope',s.scope_type,'sname',COALESCE(p.name,t.name,j.name,s.id),
 'pid',COALESCE(proj.id,''),'project',COALESCE(proj.name,''),
 'gid',COALESCE(t.id,parent.id,''),'team',COALESCE(t.name,parent.name,''),
 'actor',COALESCE(u.name,'')),NULLIF($6,'')
 FROM scopes s
 LEFT JOIN platforms p ON p.scope_id=s.id
 LEFT JOIN teams t ON t.scope_id=s.id
 LEFT JOIN projects j ON j.scope_id=s.id
 LEFT JOIN LATERAL (
   SELECT candidate.id,candidate.name,candidate.team_id
   FROM (
     SELECT pr.*, count(*) FILTER (WHERE pr.name=$8 AND $8<>'') OVER () AS name_count
     FROM projects pr JOIN scopes ps ON ps.id=pr.scope_id AND ps.status='active' AND ps.deleted_at IS NULL
     WHERE pr.deleted_at IS NULL AND resource_scope_contains(s.id,pr.scope_id)
       AND (pr.scope_id=s.id OR ($8<>'' AND (pr.id=$8 OR pr.name=$8))
       OR pr.scope_id=ANY($9::text[]) OR pr.scope_id IN (SELECT scope_id FROM resources WHERE id=ANY($10::text[])))
   ) candidate
   WHERE candidate.scope_id=s.id OR candidate.id=$8 OR (candidate.name=$8 AND name_count=1)
      OR candidate.scope_id=ANY($9::text[]) OR candidate.scope_id IN (SELECT scope_id FROM resources WHERE id=ANY($10::text[]))
   ORDER BY (candidate.scope_id=s.id) DESC,(candidate.id=$8) DESC,(candidate.name=$8 AND name_count=1) DESC,candidate.id
   LIMIT 1
 ) proj ON true
 LEFT JOIN teams parent ON parent.id=proj.team_id AND parent.deleted_at IS NULL
 LEFT JOIN users u ON u.id=$7
 WHERE s.id=$2`
	if trigger == "schedule" {
		query += ` ON CONFLICT(task_id,window_start) DO NOTHING`
	}
	query += ` RETURNING id::text`
	var triggeredBy string
	switch trigger {
	case "manual":
		triggeredBy = authorization.ActorID(ctx)
	case "debug":
		triggeredBy = task.CreatedBy
	}
	actor := triggeredBy
	if trigger == "schedule" {
		actor = task.UpdatedBy
	}
	projectScopes := make([]string, 0, len(targets.applications))
	for _, app := range targets.applications {
		projectScopes = append(projectScopes, app.ProjectScopeID)
	}
	err = tx.QueryRow(ctx, query, task.ID, task.ScopeID, start, trigger, taskRaw, triggeredBy, actor, task.Labels["project"], projectScopes, targets.resources).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", mapError(err)
	}
	if targets.empty() {
		_, err = tx.Exec(ctx, `UPDATE inspection_runs SET status='failed',result_level='warning',error_code='no_targets',error_message='没有匹配的可执行巡检目标',completed_at=now() WHERE id=$1`, id)
		return id, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO inspection_run_targets(run_id,resource_id)
		SELECT $1,resource_id FROM unnest($2::text[]) AS target(resource_id) ON CONFLICT DO NOTHING`, id, targets.resources); err != nil {
		return "", mapError(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO inspection_jobs(run_id,max_attempts) VALUES($1::text,$2)`, id, task.Retries+1); err != nil {
		return "", mapError(err)
	}
	return id, nil
}
