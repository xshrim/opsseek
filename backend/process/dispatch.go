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
// The cursor uses creation/update time before the identifier because IDs are
// random UUIDs and are not a useful ordering key on their own.
type taskSource struct {
	kind    string
	query   string
	afterAt time.Time
	afterID string
}

func taskSources() []taskSource {
	return []taskSource{
		{kind: "diagnosis", query: `SELECT id,created_at FROM diagnosis_sessions WHERE (created_at,id)>($1::timestamptz,$2) AND status IN ('queued','planning','collecting','analyzing') AND (lease_expires_at IS NULL OR lease_expires_at<=now()) ORDER BY created_at,id LIMIT 200`},
		{kind: "diagnosis-chain", query: `SELECT id,started_at FROM diagnosis_runs WHERE (started_at,id)>($1::timestamptz,$2) AND NOT superseded AND (causal_chain_status='queued' OR (causal_chain_status='running' AND causal_chain_lease_until<=now())) ORDER BY started_at,id LIMIT 200`},
		{kind: "inspection", query: `SELECT id,created_at FROM inspection_jobs WHERE (created_at,id)>($1::timestamptz,$2) AND ((status='queued' AND available_at<=now()) OR (status='leased' AND lease_expires_at<=now())) ORDER BY created_at,id LIMIT 200`},
		{kind: "workflow", query: `SELECT id,created_at FROM ai_workflow_runs WHERE (created_at,id)>($1::timestamptz,$2) AND (status='queued' OR (status='running' AND (lease_until IS NULL OR lease_until<=now()))) ORDER BY created_at,id LIMIT 200`},
		{kind: "notification", query: `SELECT id,created_at FROM inspection_run_notifications WHERE (created_at,id)>($1::timestamptz,$2) AND ((status='queued' AND available_at<=now()) OR (status='leased' AND lease_expires_at<=now())) ORDER BY created_at,id LIMIT 200`},
		{kind: "knowledge", query: `SELECT knowledge_base_id,updated_at FROM knowledge_index_jobs WHERE (updated_at,knowledge_base_id)>($1::timestamptz,$2) AND ((status='queued' AND available_at<=now()) OR (status='leased' AND lease_expires_at<=now())) ORDER BY updated_at,knowledge_base_id LIMIT 200`},
	}
}
func publishTasks(ctx context.Context, pool *pgxpool.Pool, q taskqueue.Queue, sources []taskSource) (bool, error) {
	published := false
	for i := range sources {
		s := &sources[i]
		rows, err := pool.Query(ctx, s.query, s.afterAt, s.afterID)
		if err != nil {
			return published, err
		}
		type candidate struct {
			id string
			at time.Time
		}
		items := []candidate{}
		for rows.Next() {
			var id string
			var at time.Time
			if err = rows.Scan(&id, &at); err != nil {
				break
			}
			items = append(items, candidate{id: id, at: at})
		}
		rows.Close()
		if err != nil {
			return published, err
		}
		if err = rows.Err(); err != nil {
			return published, err
		}
		for _, item := range items {
			if err = q.Publish(ctx, taskqueue.Task{Kind: s.kind, ID: item.id}); err != nil {
				return published, err
			}
			s.afterAt = item.at
			s.afterID = item.id
			published = true
		}
		if len(items) < 200 {
			s.afterAt = time.Time{}
			s.afterID = ""
		}
	}
	return published, nil
}

func dispatchOnce(ctx context.Context, q taskqueue.Queue, kinds []string, runtime *engine.Runtime, handle func(context.Context, taskqueue.Task) error) (bool, error) {
	delivery, err := q.Receive(ctx, kinds)
	if err != nil || delivery == nil {
		return false, err
	}
	return true, taskqueue.Handle(ctx, delivery, func(c context.Context, t taskqueue.Task) error {
		// Handle owns the delivery lease while this function waits for a local
		// execution slot. Idle consumers therefore do not reserve Engine slots,
		// while queued work remains recoverable across replicas.
		if runtime != nil {
			acquired, release, err := runtime.AcquireExecution(c)
			if err != nil {
				return err
			}
			defer release()
			c = acquired
		}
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
