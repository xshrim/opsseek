package inspection

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"opsseek/backend/engine"
	"opsseek/backend/pagination"
)

func (s *store) ListRunsPage(ctx context.Context, scopeID string, filter RunFilter, limit int, cursor *RunCursor) ([]Run, bool, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	var beforeCreatedAt, beforeID any
	if cursor != nil {
		beforeCreatedAt, beforeID = cursor.WindowStart, cursor.ID
	}
	cte, allowed := visibleInspectionScopes(ctx, 7)
	query := cte + `SELECT r.id,coalesce(task_id,''),coalesce(task_snapshot->>'name','巡检任务'),r.scope_id,trigger,coalesce(triggered_by,''),
		coalesce(r.task_snapshot->>'actor',''),CASE WHEN coalesce(r.task_snapshot->>'expert_group_id','')<>'' THEN coalesce((r.task_snapshot->>'collaboration')::int,0) ELSE 0 END,r.status,window_start,
  CASE WHEN NOT $8 THEN content ELSE '' END,CASE WHEN NOT $8 THEN evidence ELSE '' END,
  CASE WHEN NOT $8 THEN knowledge ELSE '' END,CASE WHEN NOT $8 THEN reason ELSE '' END,coalesce(report_attempt,0),result_level,
		CASE WHEN NOT $8 THEN unchecked ELSE '{}' END,tool_call_count,total_tokens,estimated,
		partial,error_code,error_message,started_at,completed_at,
 CASE WHEN NOT $8 THEN execution_ids END,CASE WHEN NOT $8 THEN evidence_ids END,
 CASE WHEN NOT $8 THEN
 (SELECT jsonb_agg((to_jsonb(a)-'run_id') ORDER BY a.attempt) FROM inspection_attempts a WHERE a.run_id=r.id) END
	FROM (
		SELECT *
		FROM inspection_runs WHERE trigger<>'debug' AND scope_id IN (SELECT id FROM visible_scopes)
		AND ($2='' OR task_id=$2) AND (coalesce(cardinality($6::text[]),0)=0 OR id=ANY($6))
		AND ($3::timestamptz IS NULL OR (window_start,id)<($3::timestamptz,$4::text))
		ORDER BY window_start DESC,id DESC LIMIT $5
	) r ORDER BY window_start DESC,r.id DESC`
	args := []any{scopeID, filter.TaskID, beforeCreatedAt, beforeID, limit + 1, filter.IDs, allowed, filter.Summary}
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, false, mapError(err)
	}
	defer rows.Close()
	items := []Run{}
	for rows.Next() {
		var item Run
		if err := rows.Scan(&item.ID, &item.TaskID, &item.TaskName, &item.ScopeID, &item.Trigger, &item.TriggeredBy, &item.ExecutorName, &item.Collaboration, &item.Status, &item.WindowStart, &item.Content, &item.Evidence, &item.Knowledge, &item.Reason, &item.ReportAttempt, &item.ResultLevel, &item.Unchecked, &item.ToolCallCount, &item.TotalTokens, &item.Estimated, &item.Partial, &item.ErrorCode, &item.ErrorMessage, &item.StartedAt, &item.CompletedAt, &item.ExecutionIDs, &item.EvidenceIDs, &item.Attempts); err != nil {
			return nil, false, err
		}
		item.Summary = filter.Summary
		item.Content = engine.InspectionText(item.Content)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	if filter.Summary || len(items) == 0 {
		return items, hasMore, nil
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

const eventSelect = `SELECT id,tid,task,labels,sid,scope,sname,pid,project,gid,team,trigger,uid,actor,ctime,duration,status,level,unchecked,content,evidence,knowledge,reason,notification_status FROM inspection_events event`

func scanEvent(row pgx.Row) (Event, error) {
	var e Event
	err := row.Scan(&e.ID, &e.TaskID, &e.TaskName, &e.TaskLabels, &e.ScopeID, &e.Scope, &e.ScopeName, &e.ProjectID, &e.Project, &e.TeamID, &e.Team, &e.Trigger, &e.ActorID, &e.Actor, &e.CreatedAt, &e.Duration, &e.Status, &e.Level, &e.Unchecked, &e.Content, &e.Evidence, &e.Knowledge, &e.Reason, &e.NotificationStatus)
	e.Content = engine.InspectionText(e.Content)
	return e, err
}

func (s *store) ListEventsPage(ctx context.Context, scopeID string, filter EventFilter, limit int, cursor *pagination.Position) ([]Event, bool, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	beforeCreatedAt, beforeID := cursor.Values()
	cte, allowed := visibleInspectionScopes(ctx, 6)
	query := cte + eventSelect + ` WHERE event.sid IN (SELECT id FROM visible_scopes) AND (coalesce(cardinality($2::text[]),0)=0 OR event.level=ANY($2))
	AND ($3::timestamptz IS NULL OR (event.ctime,event.id)<($3::timestamptz,$4::text))
	`
	args := []any{scopeID, filter.Levels, beforeCreatedAt, beforeID, limit + 1, allowed}
	add := func(value, condition string) {
		if value = strings.TrimSpace(value); value != "" {
			args = append(args, likePattern(value))
			query += " AND " + fmt.Sprintf(condition, len(args))
		}
	}
	bind := func(condition string, value any) {
		args = append(args, value)
		query += " AND " + fmt.Sprintf(condition, len(args))
	}
	if filter.TaskID != "" {
		bind("event.tid=$%d", filter.TaskID)
	}
	if filter.EventID != "" {
		bind("event.id=$%d", filter.EventID)
	}
	if filter.From != nil {
		bind("event.ctime >= $%d", filter.From)
	}
	if filter.To != nil {
		bind("event.ctime < $%d", filter.To)
	}
	const contentMatch = "event.content ILIKE $%[1]d"
	const taskMatch = "event.task ILIKE $%[1]d"
	add(filter.Content, contentMatch)
	add(filter.Task, taskMatch)
	for _, term := range strings.Fields(filter.Query) {
		add(term, "("+contentMatch+" OR "+taskMatch+")")
	}
	query += " ORDER BY event.ctime DESC,event.id DESC LIMIT $5"
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, false, mapError(err)
	}
	defer rows.Close()
	items := make([]Event, 0, limit+1)
	for rows.Next() {
		item, err := scanEvent(rows)
		if err != nil {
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

func (s *store) Summary(ctx context.Context, scopeID string, taskIDs []string) (Summary, error) {
	var item Summary
	now := time.Now().In(time.Local)
	localDayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	item.TodayStart = localDayStart.UTC()
	item.TomorrowStart = localDayStart.AddDate(0, 0, 1).UTC()
	cte, allowed := visibleInspectionScopes(ctx, 3)
	err := s.pool.QueryRow(ctx, cte+`, tasks AS (
		SELECT count(*) AS total, count(*) FILTER (WHERE status='active') AS active
		FROM inspection_tasks WHERE deleted_at IS NULL AND scope_id IN (SELECT id FROM visible_scopes)
	), runs AS (
		SELECT count(*) AS total, count(*) FILTER (WHERE status='queued') AS queued,
			count(*) FILTER (WHERE status='succeeded') AS succeeded, count(*) FILTER (WHERE status='failed') AS failed
		FROM inspection_runs WHERE trigger<>'debug' AND window_start>=$2 AND scope_id IN (SELECT id FROM visible_scopes)
	), events AS (
		SELECT count(*) FILTER (WHERE ctime>=$2) AS today,
			count(*) FILTER (WHERE ctime>=now()-interval '24 hours') AS last_24h
		FROM inspection_events WHERE sid IN (SELECT id FROM visible_scopes)
			AND ctime>=least($2,now()-interval '24 hours') AND ctime<=now()
	)
	SELECT tasks.total, tasks.active, runs.queued, runs.total, runs.succeeded, runs.failed, events.today, events.last_24h,
		coalesce((SELECT id FROM inspection_events WHERE sid IN (SELECT id FROM visible_scopes) ORDER BY ctime DESC,id DESC LIMIT 1),''),
		(SELECT jsonb_object_agg(task.id,`+latestTaskRun+`) FROM inspection_tasks task
		 WHERE task.id=ANY($4::text[]) AND task.deleted_at IS NULL AND task.scope_id IN (SELECT id FROM visible_scopes))
	FROM tasks CROSS JOIN runs CROSS JOIN events`, scopeID, localDayStart, allowed, taskIDs).Scan(
		&item.TaskCount, &item.ActiveTaskCount, &item.TodayQueuedRuns, &item.TodayRunCount,
		&item.TodaySucceededRuns, &item.TodayFailedRuns, &item.TodayEventCount, &item.EventCount24h,
		&item.LatestEventID, &item.LastRuns)
	if err != nil {
		return Summary{}, mapError(err)
	}
	return item, nil
}
