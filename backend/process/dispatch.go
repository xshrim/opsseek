package process

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/authorization"
	"opsseek/backend/config"
	"opsseek/backend/engine"
	"opsseek/backend/resource"
	"opsseek/backend/taskqueue"
)

func openTaskQueue(cfg config.Config, pool *pgxpool.Pool) (taskqueue.Queue, error) {
	switch cfg.MQBackend {
	case "memory":
		return taskqueue.NewMemory(), nil
	case "postgres":
		return taskqueue.NewPostgres(pool), nil
	case "nats":
		return taskqueue.NewNATS(cfg.NATSURL, cfg.NATSPrefix)
	default:
		return nil, fmt.Errorf("unsupported MQ backend %q", cfg.MQBackend)
	}
}

// Business records double as a durable publication source. A bounded keyset
// scan repairs a crash between committing a task and publishing its reference.
// This also rebuilds memory queues after restart. Each source advances its own
// cursor, so a busy prefix cannot starve the rest of the pending executions.
type taskSource struct{ kind, query, after string }

func taskSources() []taskSource {
	return []taskSource{
		{kind: "diagnosis", query: `SELECT id FROM diagnosis_sessions WHERE id>$1 AND status IN ('queued','planning','collecting','analyzing') AND (lease_expires_at IS NULL OR lease_expires_at<=now()) ORDER BY id LIMIT 200`},
		{kind: "inspection", query: `SELECT id FROM inspection_jobs WHERE id>$1 AND ((status='queued' AND available_at<=now()) OR (status='leased' AND lease_expires_at<=now())) ORDER BY id LIMIT 200`},
		{kind: "workflow", query: `SELECT id FROM ai_workflow_runs WHERE id>$1 AND (status='queued' OR (status='running' AND (lease_until IS NULL OR lease_until<=now()))) ORDER BY id LIMIT 200`},
		{kind: "notification", query: `SELECT id FROM inspection_run_notifications WHERE id>$1 AND ((status='queued' AND available_at<=now()) OR (status='leased' AND lease_expires_at<=now())) ORDER BY id LIMIT 200`},
		{kind: "knowledge", query: `SELECT knowledge_base_id FROM knowledge_index_jobs WHERE knowledge_base_id>$1 AND ((status='queued' AND available_at<=now()) OR (status='leased' AND lease_expires_at<=now())) ORDER BY knowledge_base_id LIMIT 200`},
	}
}
func publishTasks(ctx context.Context, pool *pgxpool.Pool, q taskqueue.Queue, sources []taskSource) (bool, error) {
	published := false
	for i := range sources {
		s := &sources[i]
		rows, err := pool.Query(ctx, s.query, s.after)
		if err != nil {
			return published, err
		}
		ids := []string{}
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
				break
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err != nil {
			return published, err
		}
		if err = rows.Err(); err != nil {
			return published, err
		}
		for _, id := range ids {
			if err = q.Publish(ctx, taskqueue.Task{Kind: s.kind, ID: id}); err != nil {
				return published, err
			}
			s.after = id
			published = true
		}
		if len(ids) < 200 {
			s.after = ""
		}
	}
	return published, nil
}

func dispatchOnce(ctx context.Context, q taskqueue.Queue, kinds []string, runtime *engine.Runtime, handle func(context.Context, taskqueue.Task) error) (bool, error) {
	if runtime != nil {
		acquired, release, err := runtime.AcquireExecution(ctx)
		if err != nil {
			return false, err
		}
		defer release()
		ctx = acquired
	}
	delivery, err := q.Receive(ctx, kinds)
	if err != nil || delivery == nil {
		return false, err
	}
	return true, taskqueue.Handle(ctx, delivery, func(c context.Context, t taskqueue.Task) error {
		// Transport interruption and shutdown leave business work recoverable.
		runCtx, cancel := context.WithCancelCause(context.WithoutCancel(c))
		stop := context.AfterFunc(c, func() { cancel(engine.ErrWorkerStopped) })
		defer stop()
		defer cancel(nil)
		if c.Err() != nil {
			cancel(engine.ErrWorkerStopped)
		}
		return handle(runCtx, t)
	})
}

func executeQueuedWorkflow(ctx context.Context, id string, runs *engine.PostgresWorkflowRunStore, service *engine.WorkflowService, resources *resource.Service, access *authorization.Service) error {
	run, err := runs.GetWorkflowRun(ctx, id)
	if errors.Is(err, engine.ErrWorkflowRunNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if run.Status != engine.WorkflowRunQueued && run.Status != engine.WorkflowRunRunning {
		return nil
	}
	fail := func(message string) error { return runs.FailQueuedWorkflowRun(ctx, run, message) }
	if run.CreatedBy == "" {
		return fail("Workflow 缺少执行人。")
	}
	ctx, err = access.ExecutionContext(ctx, authorization.Subject{UserID: run.CreatedBy}, authorization.DiagnosisStart, run.ScopeID)
	if err != nil {
		if errors.Is(err, authorization.ErrForbidden) || errors.Is(err, authorization.ErrInvalidSubject) {
			return fail("Workflow 执行权限已失效。")
		}
		return err
	}
	item, err := resources.Get(ctx, run.WorkflowID)
	if err != nil {
		if errors.Is(err, resource.ErrNotFound) {
			return fail("Workflow 资源不可用。")
		}
		return err
	}
	if filter, ok := authorization.ResourceFilterFromContext(ctx); ok && !filter.Allows(item.ScopeID, item.ID) {
		return fail("Workflow 资源访问权限已失效。")
	}
	workflow, err := engine.WorkflowFromResource(item.ID, item.ScopeID, item.Name, item.Config)
	if err != nil || !workflow.Enabled || item.Status != "active" || workflow.Version != run.WorkflowVersion {
		return fail("Workflow 定义已更改或禁用，请重新创建执行。")
	}
	_, err = service.ExecuteRun(ctx, workflow, run)
	if errors.Is(err, engine.ErrWorkflowRunConflict) {
		return nil
	}
	return err
}

// The three business execution types share one local slot pool. Notification
// and embedding consumers stay separate so slow AI calls cannot block them.
func startExecutionConsumers(ctx context.Context, loops *background, q taskqueue.Queue, runtime *engine.Runtime, capacity int, poll time.Duration, kinds []string, handle func(context.Context, taskqueue.Task) error) {
	for i := 0; i < capacity; i++ {
		loops.start(ctx, fmt.Sprintf("execution-%02d", i+1), poll, 0, true, func(c context.Context) (bool, error) { return dispatchOnce(c, q, kinds, runtime, handle) })
	}
}
