//go:build integration

package diagnosis

import (
	"errors"
	"fmt"
	"opsseek/backend/engine"
	"strings"
	"testing"
	"time"

	"opsseek/backend/authorization"
)

func TestForkCopiesOnlySelectedHistoryWithIndependentEvidence(t *testing.T) {
	pool := diagnosisIntegrationPool(t)
	ctx := t.Context()
	var scope string
	if err := pool.QueryRow(ctx, "SELECT scope_id FROM platforms LIMIT 1").Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO users(id,name,password_hash) VALUES('forker','test','unused')"); err != nil {
		t.Fatal(err)
	}
	owner := authorization.WithScopeFilter(ctx, authorization.ScopeFilter{SubjectID: "forker", ScopeIDs: []string{scope}})
	store := NewStore(pool)
	service := NewService(store, nil, nil)
	source, err := store.Start(ctx, StartInput{ScopeID: scope, ActorUserID: "forker", ScopeShared: true, Question: "first", Title: "initial", Collaboration: 4, Links: []string{"https://example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	claim := func(id string) Session {
		t.Helper()
		session, ok, err := store.ClaimRunLease(ctx, id, "worker", time.Minute)
		if !ok || err != nil {
			t.Fatalf("claim: %v %v", ok, err)
		}
		return session
	}
	finish := func(session Session, c Completion) {
		t.Helper()
		if err := store.Finish(session.executionContext(ctx, "worker"), session.ID, c); err != nil {
			t.Fatal(err)
		}
		if err := store.ReleaseRunLease(ctx, session.ID, "worker"); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(id, text string) {
		t.Helper()
		if _, err := store.AppendMessage(ctx, id, AppendMessageInput{Role: "user", Content: text}); err != nil {
			t.Fatal(err)
		}
	}
	first := claim(source.ID)
	evidence, err := store.SaveEvidence(first.executionContext(ctx, "worker"), source.ID, CreateEvidenceInput{RunID: first.activeRun.ID, Capability: "read", CollectedAt: time.Now(), Summary: []byte("{}"), Content: []byte(`{"ready":true}`)})
	if err != nil {
		t.Fatal(err)
	}
	result := successfulTurn("literal " + evidence.ID + " [evidence:" + evidence.ID + "]")
	result.TargetStates = []engine.TargetExecutionState{{ResourceID: "db", Status: "observed", EvidenceIDs: []string{evidence.ID}}}
	event, err := store.AppendEvent(first.executionContext(ctx, "worker"), source.ID, CreateEventInput{Type: "assistant.progress", Payload: map[string]any{"kind": "analysis", "text": "first observation"}})
	if err != nil {
		t.Fatal(err)
	}
	result.Report.EvidenceIDs = []string{evidence.ID}
	result.Events = []CreateEventInput{{Type: "tool.completed", Payload: map[string]any{"tool": "read", "evidence_id": evidence.ID}}}
	finish(first, result)
	chains := store.(CausalChainStore)
	work, ok, err := chains.ClaimCausalChain(ctx, first.activeRun.ID, "chain", time.Minute)
	if err != nil || !ok {
		t.Fatal(err)
	}
	observations := causalObservationInput(ctx, store, source.ID, work.Run)
	if len(observations) != 1 || observations[0]["id"] != fmt.Sprintf("event-%d", event.ID) {
		t.Fatalf("missing analysis: %+v", observations)
	}
	chain := fallbackCausalChain(source.ID, work.Run.ID, "answer", work.Evidence)
	chain.Nodes[0].ObservationIDs = []string{observations[0]["id"]}
	if err = chains.FinishCausalChain(ctx, work.Run.ID, "chain", &chain); err != nil {
		t.Fatal(err)
	}
	ask(source.ID, "second")
	finish(claim(source.ID), successfulTurn("second answer"))
	ask(source.ID, "pending")
	ask(source.ID, "queued")
	original, err := store.Snapshot(owner, source.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	answer := original.Messages[1].ID
	other := authorization.WithScopeFilter(ctx, authorization.ScopeFilter{SubjectID: "other", ScopeIDs: []string{scope}})
	if _, err = service.Fork(other, source.ID, answer); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("shared reader: %v", err)
	}
	if _, err = service.Fork(owner, source.ID, original.Messages[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("user message: %v", err)
	}
	branch, err := service.Fork(owner, source.ID, answer)
	if err != nil {
		t.Fatal(err)
	}
	if branch.ScopeShared || branch.ID == source.ID || branch.Collaboration != 4 || branch.Status != StatusSucceeded {
		t.Fatalf("branch: %+v", branch)
	}
	if err = store.Delete(ctx, source.ID); err != nil {
		t.Fatal(err)
	}
	copy, err := store.Snapshot(owner, branch.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(copy.Runs) != 1 || len(copy.QueuedMessages) != 0 || len(copy.Messages) != 2 || len(copy.Evidence) != 1 || copy.Report == nil || len(copy.Report.EvidenceIDs) != 1 {
		t.Fatalf("snapshot: %+v", copy)
	}
	ref := copy.Evidence[0].ID
	if ref == evidence.ID || copy.Report.EvidenceIDs[0] != ref || copy.Messages[1].ID == answer || !strings.Contains(copy.Messages[1].Content, ref) || len(copy.Messages[0].Links) != 1 {
		t.Fatalf("references: %+v", copy)
	}
	if !strings.Contains(copy.Messages[1].Content, "literal "+evidence.ID) || !strings.Contains(string(copy.Runs[0].TargetStates), ref) || len(copy.CausalChains) != 1 || copy.CausalChains[0].Nodes[0].ObservationIDs[0] != fmt.Sprintf("event-%d", copy.Events[1].ID) {
		t.Fatalf("fork references: %+v", copy)
	}
	if len(copy.Events) != 5 || !strings.Contains(string(copy.Events[2].Payload), ref) || !strings.Contains(string(copy.Events[2].Payload), copy.Runs[0].ID) {
		t.Fatalf("events: %+v", copy.Events)
	}
	if _, err = service.EvidenceDetail(owner, branch.ID, ref); err != nil {
		t.Fatal(err)
	}
	ask(branch.ID, "continue")
	next := claim(branch.ID)
	history, err := store.Messages(next.executionContext(ctx, "worker"), branch.ID, 0)
	if err != nil || len(history) != 3 || history[0].Content != "first" || history[2].Content != "continue" {
		t.Fatalf("history: %+v %v", history, err)
	}
}
