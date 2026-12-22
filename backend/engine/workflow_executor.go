package engine

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"opsseek/backend/observability"
	"opsseek/backend/workflowcontract"
)

type WorkflowNodeResult struct {
	Output map[string]any
}

// WorkflowNodeExecutor is the adapter point for Agent, Skill, Tool and
// Retrieval actions. The callback must use the normal Engine/Tool Gateway
// paths; the orchestrator only owns ordering and durable state.
type WorkflowNodeExecutor func(context.Context, WorkflowRun, WorkflowNode) (WorkflowNodeResult, error)

type WorkflowExecutor struct {
	Runs      WorkflowRunStore
	Events    EventStore
	Admission ExecutionAdmission
}

func (e WorkflowExecutor) Execute(ctx context.Context, workflow Workflow, runID string, execute WorkflowNodeExecutor) (WorkflowRun, error) {
	if e.Runs == nil || execute == nil {
		return WorkflowRun{}, errors.New("workflow executor dependencies are unavailable")
	}
	expected, err := e.Runs.GetWorkflowRun(ctx, runID)
	if err != nil {
		return WorkflowRun{}, err
	}
	return e.executeRun(ctx, workflow, expected, execute)
}

const maxWorkflowConcurrency = 8

type workflowConcurrencyKey struct{}

type workflowConcurrency struct {
	slots chan struct{}
}

// withWorkflowConcurrency puts one limiter on the complete workflow tree.
// Parallel nodes keep their concurrency semantics, while nested branches still
// share the same bounded execution budget as ordinary DAG nodes.
func withWorkflowConcurrency(ctx context.Context) context.Context {
	if _, ok := ctx.Value(workflowConcurrencyKey{}).(*workflowConcurrency); ok {
		return ctx
	}
	return context.WithValue(ctx, workflowConcurrencyKey{}, &workflowConcurrency{slots: make(chan struct{}, maxWorkflowConcurrency)})
}

func acquireWorkflowNode(ctx context.Context, nodeType WorkflowNodeType) (func(), error) {
	if nodeType == WorkflowNodeParallel || nodeType == WorkflowNodeApproval {
		return func() {}, nil
	}
	limiter, ok := ctx.Value(workflowConcurrencyKey{}).(*workflowConcurrency)
	if !ok {
		return func() {}, nil
	}
	select {
	case limiter.slots <- struct{}{}:
		return func() { <-limiter.slots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (e WorkflowExecutor) executeRun(ctx context.Context, workflow Workflow, expected WorkflowRun, execute WorkflowNodeExecutor) (WorkflowRun, error) {
	order, err := workflow.Order()
	if err != nil {
		return WorkflowRun{}, err
	}
	if expected.WorkflowID != workflow.ID || expected.WorkflowVersion != workflow.Version {
		return WorkflowRun{}, ErrWorkflowInvalid
	}
	if e.Admission != nil {
		var release func()
		ctx, release, err = e.Admission.AcquireExecution(ctx)
		if err != nil {
			return WorkflowRun{}, err
		}
		defer release()
	}
	run, err := e.Runs.ClaimWorkflowRun(ctx, expected)
	if err != nil {
		return WorkflowRun{}, err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	ctx = withWorkflowConcurrency(ctx)
	var workers sync.WaitGroup
	defer func() { cancel(nil); workers.Wait() }()
	workers.Add(1)
	go func() {
		defer workers.Done()
		tick := time.NewTicker(workflowLease / 3)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				renewCtx, stop := context.WithTimeout(ctx, workflowLease/3)
				err := e.Runs.RenewWorkflowRun(renewCtx, run.ID, run.Attempt)
				stop()
				if err != nil {
					cancel(err)
					return
				}
			}
		}
	}()
	eventSequence := int64(run.Attempt-1) * 10000
	emit := func(eventType string, status Status, node WorkflowNode, payload map[string]any) {
		eventSequence++
		if payload == nil {
			payload = map[string]any{}
		}
		payload["workflow_id"] = workflow.ID
		if node.ID != "" {
			payload["node_id"], payload["node_name"], payload["node_type"] = node.ID, node.Name, node.Type
		}
		if executionTrace, ok := ctx.Value(workflowTraceKey{}).(*observability.ExecutionTrace); ok {
			executionTrace.Event(ctx, eventType, payload)
		}
		if e.Events == nil {
			return
		}
		eventCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer stop()
		_ = e.Events.AppendEvent(eventCtx, Event{ExecutionID: run.ExecutionID, ScopeID: run.ScopeID, ActorID: run.CreatedBy, Sequence: eventSequence, Type: eventType, Status: status, Timestamp: time.Now().UTC(), Payload: payload})
	}

	emit("workflow.started", StatusRunning, WorkflowNode{}, map[string]any{"status": run.Status})
	state := cloneMap(run.State)
	done, _ := state["completed_nodes"].(map[string]any)
	done = cloneMap(done)
	outputs := cloneMap(workflowOutputs(state))
	state["completed_nodes"], state["node_outputs"] = done, outputs
	if expected.Status == WorkflowRunWaitingApproval {
		done[run.CurrentNodeID] = true
	}

	save := func(status WorkflowRunStatus, id, code, message string) (WorkflowRun, error) {
		writeCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		return e.Runs.UpdateWorkflowRun(writeCtx, run.ID, WorkflowRunPatch{Status: status, Attempt: run.Attempt, CurrentNodeID: id, State: state, ErrorCode: code, ErrorMessage: message})
	}
	type completion struct {
		node   WorkflowNode
		result WorkflowNodeResult
		err    error
	}
	results := make(chan completion, maxWorkflowConcurrency)
	parents := map[string][]string{}
	for _, edge := range workflow.Edges {
		parents[edge.To] = append(parents[edge.To], edge.From)
	}
	active := map[string]bool{}
	for {
		var approval WorkflowNode
		for _, node := range order {
			if len(active) >= maxWorkflowConcurrency || ctx.Err() != nil {
				break
			}
			if _, ok := done[node.ID]; ok || active[node.ID] {
				continue
			}
			ready := true
			for _, id := range parents[node.ID] {
				if _, ok := done[id]; !ok {
					ready = false
					break
				}
			}
			if !ready {
				continue
			}
			if node.Type == WorkflowNodeApproval {
				approval = node
				break
			}
			if _, err := save(WorkflowRunRunning, node.ID, "", ""); err != nil {
				return WorkflowRun{}, err
			}
			active[node.ID] = true
			emit("workflow.node.started", StatusRunning, node, nil)
			snapshot := run
			snapshot.CurrentNodeID = node.ID
			snapshot.State = cloneMap(state)
			snapshot.State["completed_nodes"], snapshot.State["node_outputs"] = cloneMap(done), cloneMap(outputs)
			workers.Add(1)
			go func(node WorkflowNode) {
				defer workers.Done()
				result, err := executeWorkflowNode(ctx, snapshot, node, execute)
				results <- completion{node, result, err}
			}(node)
		}
		if ctx.Err() == nil && len(active) == 0 {
			if approval.ID != "" {
				updated, err := save(WorkflowRunWaitingApproval, approval.ID, "", "")
				if err == nil {
					emit("workflow.waiting_approval", StatusRunning, approval, nil)
				}
				return updated, err
			}
			updated, err := save(WorkflowRunSucceeded, "", "", "")
			if err == nil {
				emit("workflow.completed", StatusSucceeded, WorkflowNode{}, nil)
			}
			return updated, err
		}
		var item completion
		select {
		case item = <-results:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			if errors.Is(context.Cause(ctx), ErrWorkerStopped) {
				return run, context.Cause(ctx)
			}
			item.err = context.Cause(ctx)
		}
		if item.err != nil {
			status, code, event, eventStatus := WorkflowRunFailed, "node_failed", "workflow.failed", StatusFailed
			if errors.Is(item.err, context.Canceled) || errors.Is(item.err, context.DeadlineExceeded) {
				status, code, event, eventStatus = WorkflowRunCancelled, "cancelled", "workflow.cancelled", StatusCancelled
			}
			cancel(item.err)
			updated, err := save(status, item.node.ID, code, item.err.Error())
			if err == nil {
				if item.node.ID != "" {
					emit("workflow.node.failed", StatusFailed, item.node, map[string]any{"error_code": code, "error": item.err.Error()})
				}
				emit(event, eventStatus, item.node, map[string]any{"error": item.err.Error()})
			}
			// A persisted business failure is terminal for this run. Returning only
			// a persistence error keeps the transport from retrying the same node.
			return updated, err
		}
		delete(active, item.node.ID)
		done[item.node.ID] = true
		if item.result.Output != nil {
			outputs[item.node.ID] = redactValue(item.result.Output)
		}
		if _, err := save(WorkflowRunRunning, item.node.ID, "", ""); err != nil {
			return WorkflowRun{}, err
		}
		emit("workflow.node.completed", StatusSucceeded, item.node, nil)
	}
}

func executeWorkflowNode(ctx context.Context, run WorkflowRun, node WorkflowNode, execute WorkflowNodeExecutor) (WorkflowNodeResult, error) {
	config, err := workflowcontract.ResolveReferences(node.Config, workflowOutputs(run.State))
	if err != nil {
		return WorkflowNodeResult{}, err
	}
	node.Config = config
	for attempt := 1; ; attempt++ {
		if ctx.Err() != nil {
			return WorkflowNodeResult{}, ctx.Err()
		}
		attrs := []attribute.KeyValue{
			attribute.String("opsseek.workflow.node_id", node.ID),
			attribute.String("opsseek.workflow.node_type", string(node.Type)),
			attribute.Int("opsseek.workflow.attempt", attempt),
			attribute.String("opsseek.workflow.run_id", run.ID),
		}
		attrs = append(attrs, observability.ContentAttributes("opsseek.workflow.input", fmt.Sprint(config))...)
		nodeCtx, nodeSpan, endNode := observability.StartSpan(ctx, "opsseek.workflow.node", attrs...)
		stop := func() {}
		if node.TimeoutSecs > 0 {
			nodeCtx, stop = context.WithTimeout(nodeCtx, time.Duration(node.TimeoutSecs)*time.Second)
		}
		node.attempt = attempt
		if node.path == "" {
			node.path = url.QueryEscape(node.ID)
		}
		result, err := execute(nodeCtx, run, node)
		if err == nil {
			err = nodeCtx.Err()
		}
		stop()
		if result.Output != nil {
			nodeSpan.SetAttributes(observability.ContentAttributes("opsseek.workflow.output", fmt.Sprint(result.Output))...)
		}
		endNode(err)
		if err == nil || attempt >= node.Retry.MaxAttempts {
			return result, err
		}
		observability.RecordExecutionRetry(ctx, "workflow_node")
		if node.Retry.BackoffSecs > 0 {
			select {
			case <-time.After(time.Duration(node.Retry.BackoffSecs) * time.Second):
			case <-ctx.Done():
				return WorkflowNodeResult{}, ctx.Err()
			}
		}
	}
}

func workflowOutputs(state map[string]any) map[string]any {
	outputs, ok := state["node_outputs"].(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return outputs
}

func cloneMap(input map[string]any) map[string]any {
	if input == nil {
		return map[string]any{}
	}
	output := make(map[string]any, len(input))
	for key, value := range input {
		output[key] = value
	}
	return output
}
