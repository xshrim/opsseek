//go:build integration

package diagnosis

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/engine"
	"opsseek/backend/internal/testdb"
	"opsseek/backend/pagination"
)

func TestInterruptedDiagnosisAnswer(t *testing.T) {
	pool := testdb.Pool(t)
	s := NewStore(pool)
	var scope string
	if err := pool.QueryRow(t.Context(), "SELECT scope_id FROM platforms LIMIT 1").Scan(&scope); err != nil {
		t.Fatal(err)
	}
	const recovered = "检查完成。\n\n发现异常，token=[REDACTED]"
	for _, tc := range []struct {
		name, code, output, want string
		deadline, noText         bool
	}{
		{name: "stop", code: "cancelled", want: recovered},
		{name: "disconnect", code: "provider", want: recovered},
		{name: "timeout", code: "timeout", deadline: true, want: recovered},
		{name: "engine answer takes precedence", code: "provider", output: "修正后的内容", want: "修正后的内容"},
		{name: "no public text", code: "provider", noText: true},
		{name: "access revoked at timeout", code: "evidence_access", deadline: true, output: "未核实"},
		{name: "event failure", code: "event_sink", output: "未落库"},
		{name: "evidence failure", code: "evidence_storage", output: "未核实"},
		{name: "queue timeout", code: "execution_queue_timeout", output: "不应保留"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			session, err := s.Start(ctx, StartInput{ScopeID: scope, Question: "检查状态", ScopeShared: true})
			check(err)
			id := session.ID
			claim := func(key string) context.Context {
				t.Helper()
				claimed, ok, err := s.ClaimRunLease(ctx, id, key, time.Minute)
				check(err)
				if !ok {
					t.Fatal("run not claimed")
				}
				return claimed.executionContext(ctx, key)
			}
			owner := claim("old")
			o := NewOrchestrator(&Service{store: s}, nil, time.Minute)
			events := newExecutionEventCoordinator(o, id, nil)
			emit := func(kind string, payload map[string]any) {
				t.Helper()
				check(events.Handle(owner, engine.Event{Type: kind, Payload: payload}))
			}
			delta := func(iteration int, text string) {
				emit("assistant.delta", map[string]any{"iteration": iteration, "text": text})
			}
			delta(1, "过期内容")
			_, err = pool.Exec(ctx, "UPDATE diagnosis_sessions SET lease_expires_at=now()-interval '1 second' WHERE id=$1", id)
			check(err)
			owner = claim("new")
			delta(1, "内部说明")
			emit("assistant.progress", map[string]any{"iteration": 1, "kind": "tool_decision"})
			emit("tool.completed", map[string]any{"iteration": 1, "text": "工具结果"})
			delta(2, " \n")
			if !tc.noText {
				delta(3, "检查")
				delta(3, "完成。")
				emit("assistant.progress", map[string]any{"iteration": 3, "kind": "tool_decision", "in_answer": true})
				delta(4, "发现异常，tok")
				delta(4, "en=private")
			}
			status := StatusFailed
			if tc.code == "cancelled" {
				status = StatusCancelled
				stop := Completion{Status: status, Code: tc.code}
				check(s.Finish(ctx, id, stop))
				if s.Finish(ctx, id, stop) == nil {
					t.Fatal("second stop succeeded")
				}
			} else {
				emit("execution.failed", map[string]any{"error_code": tc.code})
				if tc.deadline {
					var cancel context.CancelFunc
					owner, cancel = context.WithDeadline(owner, time.Now().Add(-time.Second))
					defer cancel()
				}
				result := engine.Result{Status: engine.StatusFailed, ErrorCode: tc.code, Output: tc.output}
				o.finishDiagnosisExecutionFailure(owner, id, result, errors.New("连接中断"), events)
			}
			snap, err := s.Snapshot(ctx, id, 0)
			check(err)
			if snap.Session.Status != status || snap.Session.ErrorCode != tc.code || snap.Report != nil || len(snap.Runs) != 1 {
				t.Fatalf("unexpected terminal snapshot: %+v", snap)
			}
			run := snap.Runs[0]
			batch, err := s.EventsAfter(ctx, id, 0, 100)
			check(err)
			last := batch[len(batch)-1]
			if last.Type != "diagnosis."+string(status) {
				t.Fatalf("terminal event: %s", last.Type)
			}
			var terminal struct {
				Unverified bool `json:"answer_unverified"`
			}
			check(json.Unmarshal(last.Payload, &terminal))
			if terminal.Unverified != (tc.code == "evidence_access") {
				t.Fatalf("incorrect verification flag: %s", last.Payload)
			}
			var partials int
			for i, event := range batch {
				if event.Type != "assistant.partial" {
					continue
				}
				partials++
				var payload struct {
					Text    string
					Attempt int
				}
				check(json.Unmarshal(event.Payload, &payload))
				if payload.Text != tc.want || payload.Attempt != 2 || (batch[i+1].Type != "execution.failed" && batch[i+1].Type != "diagnosis.cancelled") {
					t.Fatalf("unexpected partial event: %s", event.Payload)
				}
			}
			if tc.want == "" {
				if partials != 0 || run.AnswerMessageID != nil || len(snap.Messages) != 1 {
					t.Fatalf("unexpected partial: %+v", snap.Messages)
				}
				return
			}
			if partials != 1 || len(snap.Messages) != 2 || !snap.Messages[1].Partial || snap.Messages[1].Content != tc.want || dereference(run.AnswerMessageID) != snap.Messages[1].ID {
				t.Fatalf("partial events=%d messages=%+v", partials, snap.Messages)
			}
		})
	}
}

func TestFollowUpWaitsForCompleteExecutionTree(t *testing.T) {
	pool := testdb.Pool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	replica, err := pgxpool.NewWithConfig(ctx, pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Close()
	first, second := NewStore(pool), NewStore(replica)
	var scopeID string
	if err := pool.QueryRow(ctx, `SELECT scope_id FROM platforms LIMIT 1`).Scan(&scopeID); err != nil {
		t.Fatal(err)
	}
	session, err := first.Start(ctx, StartInput{ScopeID: scopeID, Question: "initial"})
	if err != nil {
		t.Fatal(err)
	}
	leaseA, leaseB := first.(RunLeaseStore), second.(RunLeaseStore)
	claimed, ok, err := leaseA.ClaimRunLease(ctx, session.ID, "replica-a", time.Minute)
	if err != nil || !ok {
		t.Fatalf("first claim %v %v", ok, err)
	}
	ownerCtx := claimed.executionContext(ctx, "replica-a")
	chat := successfulTurn("answer")
	chat.SkipCausalChain = true
	if err := first.Finish(ownerCtx, session.ID, chat); err != nil {
		t.Fatal(err)
	}
	if _, claimed, err := first.(CausalChainStore).ClaimCausalChain(ctx, claimed.activeRun.ID, "chat-check", time.Minute); err != nil || claimed {
		t.Fatalf("unexpected chat chain claim: %v %v", claimed, err)
	}
	if _, err := second.AppendMessage(ctx, session.ID, AppendMessageInput{Role: "user", Content: "follow-up during post-processing"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := leaseB.ClaimRunLease(ctx, session.ID, "replica-b", time.Minute); err != nil || ok {
		t.Fatalf("overlapping post-processing %v %v", ok, err)
	}
	if ok, err := leaseA.HeartbeatRun(ctx, session.ID, "replica-a", time.Minute); err != nil || !ok {
		t.Fatalf("heartbeat after terminal status %v %v", ok, err)
	}
	if err := leaseA.ReleaseRunLease(ctx, session.ID, "replica-a"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := leaseB.ClaimRunLease(ctx, session.ID, "replica-b", time.Minute); err != nil || !ok {
		t.Fatalf("follow-up claim %v %v", ok, err)
	}
	if err := first.Finish(ownerCtx, session.ID, Completion{Status: StatusFailed}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale worker finish %v", err)
	}
}

func TestDiagnosisExpertOptions(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	var scope string
	if err := pool.QueryRow(ctx, "SELECT scope_id FROM platforms LIMIT 1").Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO experts(id,scope_id,name) VALUES('only-draft',$1,'draft'),('ready',$1,'ready')`, scope); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO expert_versions(expert_id,version,config,status) VALUES('ready',1,'{"description":"visible"}','published'),('only-draft',1,'{}','draft')`); err != nil {
		t.Fatal(err)
	}
	reader := &store{pool: pool}
	for _, allow := range []bool{false, true} {
		items, groups, err := reader.expertOptions(ctx, scope, allow, false)
		if err != nil || len(groups) != 0 {
			t.Fatalf("options %v %v", groups, err)
		}
		found := false
		for _, item := range items {
			if item.ID == "only-draft" {
				t.Fatal("draft visible")
			}
			if item.ID == "ready" && item.Description == "visible" {
				found = true
			}
		}
		if found != allow {
			t.Fatalf("unexpected options: %v", items)
		}
	}
}

func TestSnapshotCompactsOnlyFinishedTextBlocks(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	var scope string
	if err := pool.QueryRow(ctx, "SELECT scope_id FROM platforms LIMIT 1").Scan(&scope); err != nil {
		t.Fatal(err)
	}
	s := NewStore(pool)
	session, err := s.Start(ctx, StartInput{ScopeID: scope, ScopeShared: true, Question: "check"})
	if err != nil {
		t.Fatal(err)
	}
	lease, ok, err := s.ClaimRunLease(ctx, session.ID, "test", time.Minute)
	if !ok || err != nil {
		t.Fatal(err)
	}
	owner := lease.executionContext(ctx, "test")
	var last int64
	for _, text := range []string{"a", "b", "", "c", "d"} {
		kind := "assistant.delta"
		if text == "" {
			kind = "tool.started"
		}
		event, err := s.AppendEvent(owner, session.ID, CreateEventInput{Type: kind, Payload: map[string]any{"text": text, "iteration": 1}})
		if err != nil {
			t.Fatal(err)
		}
		last = event.ID
	}
	verify := func(want string) {
		snap, err := s.Snapshot(ctx, session.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		var got string
		var cursor int64
		for _, ev := range snap.Events {
			if ev.Type == "tool.started" {
				got += "|"
			}
			if ev.Type == "assistant.delta" {
				var data struct{ Text string }
				if err := json.Unmarshal(ev.Payload, &data); err != nil {
					t.Fatal(err)
				}
				got += "[" + data.Text + "]"
				cursor = ev.ID
			}
		}
		if got != want || cursor != last {
			t.Fatalf("timeline %q cursor %d want %q %d", got, cursor, want, last)
		}
	}
	verify("[a][b]|[c][d]")
	if err = s.Finish(owner, session.ID, successfulTurn("abcd")); err != nil {
		t.Fatal(err)
	}
	verify("[ab]|[cd]")
}

func TestEventCursorPreservesCrossReplicaCommitOrder(t *testing.T) {
	pool := testdb.Pool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	replica, err := pgxpool.NewWithConfig(ctx, pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Close()
	first, second := NewStore(pool), NewStore(replica)
	var scopeID string
	if err := pool.QueryRow(ctx, `SELECT scope_id FROM platforms LIMIT 1`).Scan(&scopeID); err != nil {
		t.Fatal(err)
	}
	session, err := first.Start(ctx, StartInput{ScopeID: scopeID, Question: "event order", ScopeShared: true})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(ctx, `SELECT id FROM diagnosis_sessions WHERE id=$1 FOR UPDATE`, session.ID); err != nil {
		t.Fatal(err)
	}
	var firstID int64
	if err = tx.QueryRow(ctx, `INSERT INTO diagnosis_events(session_id,event_type,payload) VALUES($1,'first','{}') RETURNING id`, session.ID).Scan(&firstID); err != nil {
		t.Fatal(err)
	}
	type result struct {
		event Event
		err   error
	}
	completed := make(chan result, 1)
	go func() {
		event, err := second.AppendEvent(ctx, session.ID, CreateEventInput{Type: "second", Payload: map[string]any{}})
		completed <- result{event, err}
	}()
	select {
	case result := <-completed:
		t.Fatalf("later event committed before earlier event %v", result)
	case <-time.After(50 * time.Millisecond):
	}
	if events, err := second.EventsAfter(ctx, session.ID, firstID-1, 10); err != nil || len(events) != 0 {
		t.Fatalf("cursor saw uncommitted/later event %v %v", events, err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	resultB := <-completed
	if resultB.err != nil || resultB.event.ID <= firstID {
		t.Fatalf("event order %v %v", resultB.event, resultB.err)
	}
	events, err := first.EventsAfter(ctx, session.ID, firstID-1, 10)
	if err != nil || len(events) != 2 || events[0].ID != firstID || events[1].ID != resultB.event.ID {
		t.Fatalf("durable cursor order %v %v", events, err)
	}
}

func successfulTurn(text string) Completion {
	return Completion{Status: StatusSucceeded, Answer: text, Report: &Report{Status: "succeeded", Conclusion: text, Recommendations: []byte("[]"), EvidenceIDs: []string{}}}
}

func TestRecoveryFencesExpiredWorkerAndCancellationClosesQueue(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	s := NewStore(pool)
	var scope string
	if err := pool.QueryRow(ctx, `SELECT scope_id FROM platforms LIMIT 1`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	session, err := s.Start(ctx, StartInput{ScopeID: scope, Question: "one", ScopeShared: true})
	if err != nil {
		t.Fatal(err)
	}
	id := session.ID
	first, ok, err := s.ClaimRunLease(ctx, id, "first", time.Minute)
	if err != nil || !ok {
		t.Fatal(err)
	}
	engineStore := engine.NewPostgresStore(pool)
	for _, node := range []string{"main", "investigation_1", "chain"} {
		executionID := first.activeRun.executionID(node)
		if err := engineStore.EnsureExecution(ctx, engine.Request{ExecutionID: executionID, ScopeID: scope, Purpose: engine.PurposeDiagnosis}); err != nil {
			t.Fatal(err)
		}
		if err := engineStore.AppendEvent(ctx, engine.Event{ExecutionID: executionID, Sequence: 1, Type: "model.completed", Timestamp: time.Now(), Payload: map[string]any{"iteration": 1, "total_tokens": 41}}); err != nil {
			t.Fatal(err)
		}
	}
	old := first.executionContext(ctx, "first")
	expired, err := s.AppendEvent(old, id, CreateEventInput{Type: "assistant.delta", Payload: map[string]any{"text": "expired"}})
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := s.SaveEvidence(old, id, CreateEvidenceInput{RunID: first.activeRun.ID, CollectedAt: time.Now(), Capability: "metrics"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AppendMessage(ctx, id, AppendMessageInput{Role: "user", Content: "two"}); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE diagnosis_sessions SET lease_expires_at=now()-interval '1 second' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	next, ok, err := s.ClaimRunLease(ctx, id, "next", time.Minute)
	if err != nil || !ok || first.activeRun.ID != next.activeRun.ID || next.activeRun.Attempt != 2 {
		t.Fatalf("reclaim: %+v %v", next.activeRun, err)
	}
	if u := next.activeRun.priorUsage; u.TotalTokens != 82 {
		t.Fatalf("prior usage %+v", u)
	}
	if err = s.Finish(first.executionContext(ctx, "first"), id, successfulTurn("late")); !errors.Is(err, ErrConflict) {
		t.Fatalf("expired finish: %v", err)
	}
	recovered := next.executionContext(ctx, "next")
	if items, err := s.EvidenceForRun(recovered, id, next.activeRun.ID); err != nil || len(items) != 0 {
		t.Fatalf("expired evidence leaked: %+v %v", items, err)
	}
	stale := successfulTurn("invalid citation")
	stale.Report.EvidenceIDs = []string{evidence.ID}
	if err = s.Finish(recovered, id, stale); !IsInvalid(err) {
		t.Fatalf("expired evidence accepted: %v", err)
	}
	if err = s.Finish(ctx, id, Completion{Status: StatusCancelled}); err != nil {
		t.Fatal(err)
	}
	events, err := s.EventsAfter(ctx, id, 0, 100)
	if err != nil || len(events) == 0 {
		t.Fatalf("cancel events: %v %v", events, err)
	}
	for _, event := range events {
		if event.ID == expired.ID {
			t.Fatal("replayed expired attempt")
		}
	}
	var terminal struct {
		RunID   string `json:"run_id"`
		Attempt int    `json:"attempt"`
	}
	last := events[len(events)-1]
	if last.Type != "diagnosis.cancelled" || json.Unmarshal(last.Payload, &terminal) != nil || terminal.RunID != next.activeRun.ID || terminal.Attempt != 2 {
		t.Fatalf("cancel identity: %+v %s", last, last.Payload)
	}
	owner := next.executionContext(ctx, "next")
	if _, err = s.AppendEvent(owner, id, CreateEventInput{Type: "assistant.delta"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("late event: %v", err)
	}
	if err = s.Finish(owner, id, successfulTurn("late")); !errors.Is(err, ErrConflict) {
		t.Fatalf("late finish: %v", err)
	}
	runs, err := s.Runs(ctx, id)
	if err != nil || len(runs) != 2 || runs[0].Status != "cancelled" || runs[1].Status != "queued" || runs[1].StartedAt != nil {
		t.Fatalf("runs: %+v %v", runs, err)
	}
}

func TestGuidanceUsesLatestSessionSelection(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	var scope string
	if err := pool.QueryRow(ctx, "SELECT scope_id FROM platforms LIMIT 1").Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO resources(id,scope_id,name,kind) VALUES('repo',$1,'opsseek','Repository')`, scope); err != nil {
		t.Fatal(err)
	}
	s := NewStore(pool)
	session, err := s.Start(ctx, StartInput{ScopeID: scope, Question: "first"})
	if err != nil {
		t.Fatal(err)
	}
	claim := func() context.Context {
		t.Helper()
		next, ok, err := s.ClaimRunLease(ctx, session.ID, "worker", time.Minute)
		if err != nil || !ok {
			t.Fatalf("claim: %v", err)
		}
		return next.executionContext(ctx, "worker")
	}
	finish := func(owner context.Context) {
		t.Helper()
		if err := s.Finish(owner, session.ID, successfulTurn("answer")); err != nil {
			t.Fatal(err)
		}
		if err := s.ReleaseRunLease(ctx, session.ID, "worker"); err != nil {
			t.Fatal(err)
		}
	}
	first := claim()
	for _, q := range []string{"read code", "follow up"} {
		if _, err := s.AppendMessage(ctx, session.ID, AppendMessageInput{Role: "user", Content: q}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ReplaceTargets(ctx, session.ID, []string{"repo"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if targets, err := s.Targets(first, session.ID); err != nil || len(targets) != 0 {
		t.Fatalf("first targets=%v %v", targets, err)
	}
	finish(first)
	second := claim()
	if _, err := s.ReplaceTargets(ctx, session.ID, nil, []string{}, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if targets, err := s.Targets(second, session.ID); err != nil || len(targets) != 1 || targets[0].ResourceID != "repo" {
		t.Fatalf("second targets=%v %v", targets, err)
	}
	finish(second)
	third := claim()
	if targets, err := s.Targets(third, session.ID); err != nil || len(targets) != 0 {
		t.Fatalf("third targets=%v %v", targets, err)
	}
	if messages, err := s.Messages(third, session.ID, 20); err != nil || len(messages) != 5 || messages[4].Content != "follow up" {
		t.Fatalf("history=%v %v", messages, err)
	}
	finish(third)
}

func TestGuidanceThroughoutRunningTurn(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	var scope string
	if err := pool.QueryRow(ctx, "SELECT scope_id FROM platforms LIMIT 1").Scan(&scope); err != nil {
		t.Fatal(err)
	}
	s := NewStore(pool)
	session, err := s.Start(ctx, StartInput{ScopeID: scope, Question: "first", ScopeShared: true})
	if err != nil {
		t.Fatal(err)
	}
	check := func(visible int, queued ...string) {
		t.Helper()
		snapshot, err := NewStore(pool).Snapshot(ctx, session.ID, 0)
		if err != nil || len(snapshot.Messages) != visible || len(snapshot.QueuedMessages) != len(queued) {
			t.Fatalf("visible=%d guidance=%+v error=%v", len(snapshot.Messages), snapshot.QueuedMessages, err)
		}
		for i, want := range queued {
			if got := snapshot.QueuedMessages[i].Content; got != want {
				t.Fatalf("guidance[%d] = %q, want %q", i, got, want)
			}
		}
	}
	ask := func(content string) Message {
		t.Helper()
		msg, err := s.AppendMessage(ctx, session.ID, AppendMessageInput{Role: "user", Content: content})
		if err != nil {
			t.Fatal(err)
		}
		return msg
	}
	check(1)
	claimed, ok, err := s.ClaimRunLease(ctx, session.ID, "owner", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim: %v", err)
	}
	owner := claimed.executionContext(ctx, "owner")
	emit := func(kind string, payload map[string]any) {
		t.Helper()
		if _, err := s.AppendEvent(owner, session.ID, CreateEventInput{Type: kind, Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetStatus(owner, session.ID, StatusCollecting); err != nil {
		t.Fatal(err)
	}
	emit("model.started", map[string]any{"iteration": 1})
	early := ask("collecting")
	if early.GuidanceFor != claimed.activeRun.ID {
		t.Fatalf("guidance during collection = %q, want %q", early.GuidanceFor, claimed.activeRun.ID)
	}
	check(1, "collecting")
	emit("assistant.delta", map[string]any{"text": " \n\t"})
	emit("tool.requested", map[string]any{"iteration": 1})
	ask("before first text")
	check(1, "collecting", "before first text")
	if err := s.SetStatus(owner, session.ID, StatusAnalyzing); err != nil {
		t.Fatal(err)
	}
	emit("assistant.delta", map[string]any{"text": "answer"})
	msg := ask("during answer")
	if msg.GuidanceFor != claimed.activeRun.ID {
		t.Fatalf("guidance run = %q", msg.GuidanceFor)
	}
	check(1, "collecting", "before first text", "during answer")
	if _, err = s.(queuedMessageEditor).UpdateQueuedMessage(ctx, session.ID, msg.ID, AppendMessageInput{Content: "edited", Guide: false, Links: []string{"https://example.org/test"}}); err != nil {
		t.Fatal(err)
	}
	emit("assistant.progress", map[string]any{"kind": "tool_decision"})
	emit("tool.requested", map[string]any{"iteration": 2})
	ask("during tool")
	emit("tool.completed", map[string]any{"iteration": 2})
	emit("model.resumed", map[string]any{"iteration": 2})
	emit("assistant.progress", map[string]any{"kind": "tool_decision"})
	ask("after resume")
	check(1, "collecting", "before first text", "edited", "during tool", "after resume")
	if err = s.Finish(owner, session.ID, successfulTurn("answer")); err != nil {
		t.Fatal(err)
	}
	check(3, "before first text", "edited", "during tool", "after resume")
	ask("during handoff")
	waiting := []string{"before first text", "edited", "during tool", "after resume", "during handoff"}
	check(3, waiting...)
	for i := 0; i <= len(waiting); i++ {
		if err := s.ReleaseRunLease(ctx, session.ID, "owner"); err != nil {
			t.Fatal(err)
		}
		next, ok, err := s.ClaimRunLease(ctx, session.ID, "owner", time.Minute)
		if err != nil || !ok {
			t.Fatalf("claim follow-up %d: %v", i, err)
		}
		check(3+2*i, waiting[i:]...)
		if err := s.Finish(next.executionContext(ctx, "owner"), session.ID, successfulTurn("follow-up answer")); err != nil {
			t.Fatal(err)
		}
	}
	check(14)
	if msg := ask("after answer"); msg.GuidanceFor != "" {
		t.Fatalf("completed run still receives guidance: %q", msg.GuidanceFor)
	}
	check(15)
}

func TestSnapshotWindowKeepsRunningQuestionAndAuthorizedStream(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	var scope string
	if err := pool.QueryRow(ctx, `SELECT scope_id FROM platforms LIMIT 1`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	s := NewStore(pool)
	session, err := s.Start(ctx, StartInput{ScopeID: scope, Question: "initial", ScopeShared: true})
	if err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := s.ClaimRunLease(ctx, session.ID, "owner", time.Minute)
	if err != nil || !ok {
		t.Fatal(err)
	}
	for range 52 {
		if _, err = s.AppendMessage(ctx, session.ID, AppendMessageInput{Role: "user", Content: "follow-up"}); err != nil {
			t.Fatal(err)
		}
	}
	recent, err := s.Snapshot(ctx, session.ID, 0)
	if err != nil || len(recent.Runs) != 51 || len(recent.Messages) != 1 || len(recent.QueuedMessages) != 52 || recent.Runs[0].ID != claimed.activeRun.ID || recent.BeforeSequence != recent.Runs[1].Sequence {
		t.Fatalf("runs=%d messages=%d queued=%d %v", len(recent.Runs), len(recent.Messages), len(recent.QueuedMessages), err)
	}
	older, err := s.Snapshot(ctx, session.ID, recent.BeforeSequence)
	if err != nil || len(older.Runs) != 3 || older.BeforeSequence != 0 || len(older.Messages) != 1 || older.Messages[0].Content != "initial" || len(older.QueuedMessages) != 0 || len(older.Evidence) != 0 || older.Report != nil {
		t.Fatalf("older=%d %v", len(older.Runs), err)
	}
	for _, event := range older.Events {
		if event.Type == "session.created" {
			t.Fatalf("history repeated session event: %+v", event)
		}
	}
	events, err := s.EventsAfter(ctx, session.ID, 0, 100)
	if err != nil || len(events) < 53 {
		t.Fatalf("events=%d %v", len(events), err)
	}
	after := events[len(events)-1].ID
	if events, err = s.EventsAfter(ctx, session.ID, after, 10); err != nil || len(events) != 0 {
		t.Fatal(events, err)
	}
	if _, err = s.SetScopeShared(ctx, session.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.EventsAfter(ctx, session.ID, after, 10); err == nil {
		t.Fatal("idle stream retained access")
	}
}

func TestCausalChainJobCanBeReclaimedAfterReportCommit(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	var scope string
	if err := pool.QueryRow(ctx, `SELECT scope_id FROM platforms LIMIT 1`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	s := NewStore(pool)
	session, err := s.Start(ctx, StartInput{ScopeID: scope, Question: "chain recovery", ScopeShared: true})
	if err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := s.ClaimRunLease(ctx, session.ID, "diagnosis-owner", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim diagnosis: %v %v", ok, err)
	}
	if err = s.Finish(claimed.executionContext(ctx, "diagnosis-owner"), session.ID, successfulTurn("answer")); err != nil {
		t.Fatal(err)
	}
	store := s.(CausalChainStore)
	first, ok, err := store.ClaimCausalChain(ctx, claimed.activeRun.ID, "chain-owner-a", time.Minute)
	if err != nil || !ok || first.Run.ID != claimed.activeRun.ID || first.Attempt != 1 {
		t.Fatalf("first chain claim: %+v %v %v", first, ok, err)
	}
	if renewed, err := store.HeartbeatCausalChain(ctx, claimed.activeRun.ID, "chain-owner-a", time.Minute); err != nil || !renewed {
		t.Fatalf("active chain renewal: %v %v", renewed, err)
	}
	if _, err = pool.Exec(ctx, `UPDATE diagnosis_runs SET causal_chain_lease_until=now()-interval '1 second' WHERE id=$1`, claimed.activeRun.ID); err != nil {
		t.Fatal(err)
	}
	second, ok, err := store.ClaimCausalChain(ctx, claimed.activeRun.ID, "chain-owner-b", time.Minute)
	if err != nil || !ok || second.Attempt != 2 {
		t.Fatalf("chain recovery claim: %+v %v %v", second, ok, err)
	}
	if renewed, err := store.HeartbeatCausalChain(ctx, claimed.activeRun.ID, "chain-owner-a", time.Minute); err != nil || renewed {
		t.Fatalf("stale chain renewal: %v %v", renewed, err)
	}
	chain := fallbackCausalChain(session.ID, claimed.activeRun.ID, "answer", second.Evidence)
	if err = store.FinishCausalChain(ctx, claimed.activeRun.ID, "chain-owner-a", &chain); !errors.Is(err, ErrConflict) {
		t.Fatalf("expired chain owner wrote result: %v", err)
	}
	if err = store.FinishCausalChain(ctx, claimed.activeRun.ID, "chain-owner-b", &chain); err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.Snapshot(ctx, session.ID, 0)
	if err != nil || len(snapshot.CausalChains) != 1 || snapshot.Runs[0].CausalChainStatus != "succeeded" {
		t.Fatalf("chain snapshot: %+v %v", snapshot, err)
	}
	events, err := s.EventsAfter(ctx, session.ID, 0, 20)
	if err != nil || len(events) == 0 || events[len(events)-1].Type != "causal_chain.ready" {
		t.Fatalf("chain terminal event: %+v %v", events, err)
	}
}

func TestSnapshotBoundsEvidenceAndSupportsCursorHistory(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := t.Context()
	var scope string
	if err := pool.QueryRow(ctx, `SELECT scope_id FROM platforms LIMIT 1`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	s := NewStore(pool)
	session, err := s.Start(ctx, StartInput{ScopeID: scope, Question: "many evidence records", ScopeShared: true})
	if err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := s.ClaimRunLease(ctx, session.ID, "evidence-owner", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim run: %v %v", ok, err)
	}
	var ids []string
	for range 53 {
		saved, err := s.SaveEvidence(claimed.executionContext(ctx, "evidence-owner"), session.ID, CreateEvidenceInput{
			RunID: claimed.activeRun.ID, CollectedAt: time.Now(), Capability: "metrics", Summary: []byte(`{"value":1}`), Content: []byte(`{"value":1}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, saved.ID)
	}
	snapshot, err := s.Snapshot(ctx, session.ID, 0)
	if err != nil || len(snapshot.Evidence) != 50 || snapshot.EvidenceNext == nil {
		t.Fatalf("bounded snapshot evidence=%d next=%v err=%v", len(snapshot.Evidence), snapshot.EvidenceNext, err)
	}
	position, err := pagination.DecodeCursor[pagination.Position](*snapshot.EvidenceNext)
	if err != nil {
		t.Fatal(err)
	}
	items, more, next, err := s.EvidencePage(ctx, session.ID, 50, &position)
	if err != nil || len(items) != 3 || more || next != nil {
		t.Fatalf("evidence continuation items=%d more=%v next=%v err=%v", len(items), more, next, err)
	}
	for i, item := range append(items, snapshot.Evidence...) {
		if item.ID != ids[i] {
			t.Fatalf("evidence %d: got %s, want %s", i, item.ID, ids[i])
		}
	}
}
