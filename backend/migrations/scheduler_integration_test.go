//go:build integration

package migrations

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"opsseek/backend/inspection"
)

func TestConcurrentSchedulersAndWorkers(t *testing.T) {
	pool := integrationPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var scope, resource, channel string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM scopes WHERE scope_type='platform' LIMIT 1`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO resources(scope_id,kind,name) VALUES($1::text,'PostgreSQL','role-test') RETURNING id::text`, scope).Scan(&resource); err != nil {
		t.Fatal(err)
	}
	first, second := inspection.NewStore(pool), inspection.NewStore(pool)
	_, err := first.CreateTask(ctx, inspection.Task{ScopeID: scope, Name: "并发调度", Description: "状态报告", Status: inspection.TaskActive, ProviderID: "channel", ModelName: "model", Cron: "* * * * *", TargetResourceIDs: []string{resource}, Retries: 1, TimeoutSeconds: 60, MaxTokens: 1000, MaxToolCalls: 2}, "")
	if err != nil {
		t.Fatal(err)
	}
	var now time.Time
	if err := pool.QueryRow(ctx, `SELECT next_run_at FROM inspection_tasks WHERE status='active'`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	var scheduled [2]int
	var errs [2]error
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, store := range []inspection.Store{first, second} {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; scheduled[i], errs[i] = store.ScheduleDue(ctx, now) }()
	}
	close(start)
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if scheduled[0]+scheduled[1] != 1 {
		t.Fatalf("two schedulers created %v runs", scheduled)
	}
	if n, err := second.ScheduleDue(ctx, now); err != nil || n != 0 {
		t.Fatalf("same scheduling window repeated: %d %v", n, err)
	}
	var jobID string
	if err := pool.QueryRow(ctx, `SELECT id FROM inspection_jobs`).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	var jobs [2]inspection.Job
	var claimed [2]bool
	start = make(chan struct{})
	for i, store := range []inspection.Store{first, second} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			jobs[i], claimed[i], errs[i] = store.ClaimJob(ctx, jobID, fmt.Sprintf("worker-%d", i), time.Minute)
		}()
	}
	close(start)
	wg.Wait()
	winner := -1
	for i := range jobs {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if claimed[i] {
			if winner >= 0 {
				t.Fatal("two workers claimed the same run")
			}
			winner = i
		}
	}
	if winner < 0 {
		t.Fatal("no worker claimed the scheduled run")
	}
	job := jobs[winner]
	if _, err := pool.Exec(ctx, `UPDATE inspection_jobs SET lease_expires_at=now()-interval '1 second' WHERE id=$1::text`, job.ID); err != nil {
		t.Fatal(err)
	}
	recovered, ok, err := second.ClaimJob(ctx, job.ID, "replacement", time.Minute)
	if err != nil || !ok || recovered.ID != job.ID || recovered.Attempt != 2 {
		t.Fatalf("expired lease not recovered: %+v %v %v", recovered, ok, err)
	}
	if err := first.CompleteRun(ctx, job, inspection.ExecutionResult{}, nil); err == nil {
		t.Fatal("old lease owner completed a reclaimed job")
	}
	if _, err = pool.Exec(ctx, "UPDATE inspection_jobs SET lease_expires_at=now() WHERE id=$1", job.ID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, ok, err := first.ClaimJob(ctx, job.ID, "exhausted", time.Minute); err != nil || ok {
			t.Fatal("claimed past retry limit", ok, err)
		}
	}
	if err = second.CompleteRun(ctx, recovered, inspection.ExecutionResult{}, nil); err == nil {
		t.Fatal("expired owner completed run")
	}
	var attempts int
	if err = pool.QueryRow(ctx, "SELECT attempt FROM inspection_jobs WHERE id=$1 AND status='failed'", job.ID).Scan(&attempts); err != nil || attempts != 2 {
		t.Fatal(attempts, err)
	}
	if events, _, err := first.ListEventsPage(ctx, scope, inspection.EventFilter{}, 10, nil); err != nil || len(events) != 0 {
		t.Fatal(events, err)
	}
	runs, _, err := first.ListRunsPage(ctx, scope, inspection.RunFilter{IDs: []string{job.RunID}}, 10, nil)
	if err != nil || len(runs) != 1 || runs[0].Status != "failed" || len(runs[0].Attempts) != 2 || runs[0].Attempts[0].ErrorCode != "lease_expired" || runs[0].Attempts[1].ErrorCode != "lease_expired" || runs[0].TargetStates[0].Status != "not_checked" {
		t.Fatalf("run count: %d %v", len(runs), err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO notification_channels(scope_id,name,kind) VALUES($1::text,'role-test','webhook') RETURNING id::text`, scope).Scan(&channel); err != nil {
		t.Fatal(err)
	}
	var notificationID string
	if err := pool.QueryRow(ctx, `INSERT INTO inspection_run_notifications(run_id,scope_id,channel_id) VALUES($1::text,$2::text,$3::text) RETURNING id`, job.RunID, scope, channel).Scan(&notificationID); err != nil {
		t.Fatal(err)
	}
	start = make(chan struct{})
	for i, store := range []inspection.Store{first, second} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, claimed[i], errs[i] = store.ClaimNotification(ctx, notificationID, fmt.Sprintf("notifier-%d", i), time.Minute)
		}()
	}
	close(start)
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || claimed[0] == claimed[1] {
		t.Fatalf("notification must have one owner: %v %v", claimed, errs)
	}
	expire := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE inspection_run_notifications SET lease_expires_at=now()-interval '1 second',max_attempts=3 WHERE id=$1`, notificationID); err != nil {
			t.Fatal(err)
		}
	}
	expire()
	old, ok, err := first.ClaimNotification(ctx, notificationID, "shared", time.Minute)
	if !ok || err != nil || old.Attempt != 1 || old.Generation != 2 {
		t.Fatalf("retry: %+v %v", old, err)
	}
	expire()
	last, ok, err := second.ClaimNotification(ctx, notificationID, "shared", time.Minute)
	if !ok || err != nil || last.Attempt != 1 || last.Generation != 3 {
		t.Fatalf("last: %+v %v", last, err)
	}
	if err := first.FinishNotification(ctx, old, "shared", nil); err != inspection.ErrConflict {
		t.Fatalf("stale attempt: %v", err)
	}
	expire()
	if err := second.FinishNotification(ctx, last, "shared", nil); err != inspection.ErrConflict {
		t.Fatalf("expired attempt: %v", err)
	}
	if _, ok, err := first.ClaimNotification(ctx, notificationID, "shared", time.Minute); ok || err != nil {
		t.Fatalf("exhausted: %t %v", ok, err)
	}
	var failed bool
	if err := pool.QueryRow(ctx, `SELECT status='failed' AND attempt=0 AND interruptions=max_attempts AND lease_expires_at IS NULL FROM inspection_run_notifications WHERE id=$1`, notificationID).Scan(&failed); err != nil || !failed {
		t.Fatalf("not terminal: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE inspection_run_notifications SET status='queued',attempt=0,interruptions=0,completed_at=NULL WHERE id=$1`, notificationID); err != nil {
		t.Fatal(err)
	}
	retry, ok, err := first.ClaimNotification(ctx, notificationID, "owner", time.Minute)
	if !ok || err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := first.FinishNotification(ctx, retry, "owner", fmt.Errorf("unavailable")); err != nil {
		t.Fatal(err)
	}
	var delayed bool
	if err := pool.QueryRow(ctx, `SELECT status='queued' AND available_at>updated_at AND completed_at IS NULL FROM inspection_run_notifications WHERE id=$1`, notificationID).Scan(&delayed); err != nil || !delayed {
		t.Fatalf("backoff: %v", err)
	}
}

func TestCancelledSchedulerReleasesLock(t *testing.T) {
	pool := integrationPool(t)
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	blocker, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback(context.Background())
	if _, err := blocker.Exec(ctx, `LOCK TABLE inspection_tasks IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := inspection.NewStore(pool).ScheduleDue(runCtx, time.Now()); done <- err }()
	// Observe the scheduler waiting on our isolated table, then cancel while it owns the advisory lock.
	for {
		var waiting bool
		err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_locks WHERE relation='inspection_tasks'::regclass AND NOT granted)`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled scheduler unexpectedly succeeded")
		}
	case <-ctx.Done():
		t.Fatal("cancelled scheduler did not finish")
	}
	probe, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Rollback(context.Background())
	var locked bool
	for !locked {
		if err := probe.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, int64(0x4f50534b494e5332)).Scan(&locked); err != nil {
			t.Fatalf("scheduler lock was not released before deadline: %v", err)
		}
		if !locked {
			// PostgreSQL may still be processing the cancelled connection's disconnect.
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func TestScheduleDueIsolatesFailedTasksAcrossBatches(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(ctx, `
	WITH platform AS (SELECT id FROM scopes WHERE scope_type='platform' LIMIT 1),
	resource AS (INSERT INTO resources(scope_id,kind,name) SELECT id,'PostgreSQL','schedule' FROM platform RETURNING id),
	tasks AS (INSERT INTO inspection_tasks(id,scope_id,name,status,provider_id,model_name,cron,next_run_at)
	SELECT 'task-'||i,platform.id,'check-'||i,'active','p','m',CASE WHEN i=0 THEN 'broken' ELSE '* * * * *' END,now()-interval '1 minute'
	FROM platform, generate_series(0,52) i RETURNING id)
	INSERT INTO inspection_task_targets(task_id,resource_id) SELECT tasks.id,resource.id FROM tasks,resource;
	ALTER TABLE inspection_runs ADD CONSTRAINT fail_one_run CHECK(task_id<>'task-1');
	`)
	if err != nil {
		t.Fatal(err)
	}
	store := inspection.NewStore(pool)
	now := time.Now()
	n, err := store.ScheduleDue(ctx, now)
	if n != 51 || err == nil || !strings.Contains(err.Error(), "task-0:") || !strings.Contains(err.Error(), "task-1:") {
		t.Fatalf("scheduled %d: %v", n, err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE inspection_runs DROP CONSTRAINT fail_one_run; UPDATE inspection_tasks SET cron='* * * * *' WHERE id='task-0'"); err != nil {
		t.Fatal(err)
	}
	if n, err := store.ScheduleDue(ctx, now); n != 2 || err != nil {
		t.Fatalf("retry scheduled %d: %v", n, err)
	}
}
