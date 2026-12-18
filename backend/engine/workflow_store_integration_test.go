//go:build integration

package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"opsseek/backend/internal/testdb"
)

func TestPostgresWorkflowRunStorePersistsTransitionsAndSnapshots(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := testdb.Pool(t)
	var err error
	var scopeID, userID, workflowID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM scopes WHERE status='active' AND deleted_at IS NULL ORDER BY created_at LIMIT 1`).Scan(&scopeID); err != nil {
		t.Skipf("no active scope: %v", err)
	}
	_ = pool.QueryRow(ctx, `SELECT id::text FROM users WHERE status='active' AND deleted_at IS NULL ORDER BY created_at LIMIT 1`).Scan(&userID)
	config := `{"version":1,"enabled":true,"nodes":[{"id":"retrieve","type":"retrieval","name":"retrieve"}],"edges":[]}`
	if err := pool.QueryRow(ctx, `INSERT INTO resources(scope_id,kind,schema_version,name,config) VALUES($1::text,'Workflow',1,$2,$3::jsonb) RETURNING id::text`, scopeID, "integration-workflow-"+time.Now().Format("150405.000000"), config).Scan(&workflowID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM ai_workflow_runs WHERE workflow_resource_id=$1`, workflowID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM resources WHERE id=$1::text`, workflowID)
	})
	store := NewPostgresWorkflowRunStore(pool)
	run, err := store.CreateWorkflowRun(ctx, WorkflowRunInput{WorkflowID: workflowID, WorkflowVersion: 1, ExecutionID: "integration-workflow-exec-" + time.Now().Format("150405.000000"), ScopeID: scopeID, CreatedBy: userID, Input: map[string]any{"query": "latency"}})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != WorkflowRunPending || run.Input["query"] != "latency" {
		t.Fatalf("created run = %#v", run)
	}
	pending := run
	run, err = store.QueueWorkflowRun(ctx, pending)
	if err != nil || run.Status != WorkflowRunQueued {
		t.Fatalf("queue %v %v", run, err)
	}
	if _, err := store.QueueWorkflowRun(ctx, pending); !errors.Is(err, ErrWorkflowRunConflict) {
		t.Fatalf("duplicate submission %v", err)
	}
	pending = run
	run, err = store.ClaimWorkflowRun(ctx, pending)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.ClaimWorkflowRun(ctx, pending); !errors.Is(err, ErrWorkflowRunConflict) {
		t.Fatalf("duplicate claim: %v", err)
	}
	if err = store.RenewWorkflowRun(ctx, run.ID, run.Attempt); err != nil {
		t.Fatal(err)
	}
	if _, err = store.ClaimWorkflowRun(ctx, run); !errors.Is(err, ErrWorkflowRunConflict) {
		t.Fatalf("live lease: %v", err)
	}
	if _, err = pool.Exec(ctx, "UPDATE ai_workflow_runs SET lease_until=now()-interval '1 minute' WHERE id=$1", run.ID); err != nil {
		t.Fatal(err)
	}
	run, err = store.ClaimWorkflowRun(ctx, run)
	if err != nil || run.Attempt != 2 {
		t.Fatalf("reclaim: %v %v", run, err)
	}
	if _, err = store.UpdateWorkflowRun(ctx, run.ID, WorkflowRunPatch{Status: WorkflowRunSucceeded, Attempt: 1}); !errors.Is(err, ErrWorkflowRunConflict) {
		t.Fatalf("stale owner: %v", err)
	}
	run, err = store.UpdateWorkflowRun(ctx, run.ID, WorkflowRunPatch{Status: WorkflowRunRunning, Attempt: 2, CurrentNodeID: "retrieve", State: map[string]any{"cursor": 1}})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != WorkflowRunRunning || run.CurrentNodeID != "retrieve" || run.State["cursor"] != float64(1) {
		t.Fatalf("running run = %#v", run)
	}
	run, err = store.UpdateWorkflowRun(ctx, run.ID, WorkflowRunPatch{Status: WorkflowRunSucceeded, Attempt: 2})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != WorkflowRunSucceeded || run.CompletedAt == nil {
		t.Fatalf("completed run = %#v", run)
	}
	if _, err := store.UpdateWorkflowRun(ctx, run.ID, WorkflowRunPatch{Status: WorkflowRunRunning, Attempt: 2}); err == nil {
		t.Fatal("terminal run was allowed to resume")
	}
}

func TestPostgresWorkflowQueuedApprovalAndCancellation(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	var scopeID, workflowID string
	if err := pool.QueryRow(ctx, `SELECT scope_id FROM platforms LIMIT 1`).Scan(&scopeID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO resources(scope_id,kind,schema_version,name,config) VALUES($1,'Workflow',1,'approval-workflow','{}') RETURNING id`, scopeID).Scan(&workflowID); err != nil {
		t.Fatal(err)
	}
	store := NewPostgresWorkflowRunStore(pool)
	create := func(executionID string) WorkflowRun {
		t.Helper()
		run, err := store.CreateWorkflowRun(ctx, WorkflowRunInput{WorkflowID: workflowID, WorkflowVersion: 1, ExecutionID: executionID, ScopeID: scopeID})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	run, err := store.ClaimWorkflowRun(ctx, create("approval"))
	if err != nil {
		t.Fatal(err)
	}
	run, err = store.UpdateWorkflowRun(ctx, run.ID, WorkflowRunPatch{Status: WorkflowRunWaitingApproval, Attempt: run.Attempt, CurrentNodeID: "approve", State: map[string]any{"completed_nodes": map[string]any{"fetch": true}, "node_outputs": map[string]any{"fetch": map[string]any{"result": "preserved"}}}})
	if err != nil {
		t.Fatal(err)
	}
	run, err = store.QueueWorkflowRun(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	persisted, err := store.GetWorkflowRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	completed := persisted.State["completed_nodes"].(map[string]any)
	if completed["approve"] != true || completed["fetch"] != true || persisted.State["node_outputs"] == nil {
		t.Fatalf("approval lost checkpoint %#v", persisted.State)
	}
	cancelled, err := store.CancelWorkflowRun(ctx, run.ID)
	if err != nil || cancelled.Status != WorkflowRunCancelled {
		t.Fatalf("cancel %v %v", cancelled, err)
	}
	if _, err = store.ClaimWorkflowRun(ctx, run); !errors.Is(err, ErrWorkflowRunConflict) {
		t.Fatalf("cancelled run claimed %v", err)
	}
	pending := create("precondition")
	queued, err := store.QueueWorkflowRun(ctx, pending)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.FailQueuedWorkflowRun(ctx, queued, "definition changed"); err != nil {
		t.Fatal(err)
	}
	failed, err := store.GetWorkflowRun(ctx, queued.ID)
	if err != nil || failed.Status != WorkflowRunFailed || failed.ErrorCode != "execution_precondition" {
		t.Fatalf("precondition %v %v", failed, err)
	}
}
