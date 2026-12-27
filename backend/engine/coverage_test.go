package engine

import (
	"fmt"
	"sync"
	"testing"
)

func TestSharedResourceRequiresAllBindings(t *testing.T) {
	req := Request{Context: ContextRequest{ResourceIDs: []string{"db"}, BindingOptions: BindingOptions{"db": {{Locator: map[string]any{"database": "orders"}}, {Locator: map[string]any{"database": "billing"}}}}, DynamicResources: true, RequireCoverage: true}}
	runtime := Runtime{resolver: fakeRuntimeContextResolver{resolved: ResolvedContext{Resources: []ContextResource{{ID: "db", Kind: "PostgreSQL"}}}}}
	closeContext, err := runtime.setupDynamicContext(t.Context(), &req)
	if err != nil {
		t.Fatal(err)
	}
	defer closeContext()
	load, finish := req.InternalTools[1], req.InternalTools[2]
	for i := 1; i <= 2; i++ {
		key := fmt.Sprintf("target_%d", i)
		args := map[string]any{"targets": []string{key}}
		if _, err = load.Invoke(t.Context(), args); err != nil {
			t.Fatal(err)
		}
		args["status"] = "complete"
		if _, err = finish.Invoke(t.Context(), args); err == nil {
			t.Fatal("accepted evidence from another binding")
		}
		req.Context.coverage.observe(ToolObservation{Target: key, ResourceID: "db", EvidenceID: fmt.Sprint(i), Status: StatusSucceeded, ToolName: "read"})
		if _, err = finish.Invoke(t.Context(), args); err != nil {
			t.Fatal(err)
		}
		states := req.Context.coverage.snapshot(false, true)
		if len(states) != 1 || len(states[0].Targets) != 2 || (states[0].Status == "succeeded") != (i == 2) || len(states[0].EvidenceIDs) != i {
			t.Fatalf("binding %d: %+v", i, states)
		}
	}
}

func TestDelegatedEvidenceCountsOnlyForDiagnosticTracking(t *testing.T) {
	for _, strict := range []bool{false, true} {
		coverage := newExecutionCoverage()
		coverage.add("db", "target_1")
		request := Request{Context: ContextRequest{coverage: coverage, TrackTargetStates: true, RequireCoverage: strict}}
		lifecycle := newExecutionLifecycle(t.Context(), &Runtime{}, &request)
		ShareDelegatedEvidence(lifecycle.ctx, []EvidenceReference{{Type: "tool", Target: "target_1", ResourceID: "db", ID: "e1", Status: StatusSucceeded}})
		state := coverage.snapshot(false, strict)[0]
		if strict && state.Status != "not_checked" || !strict && (state.Status != "observed" || state.ToolCalls != 1 || len(state.EvidenceIDs) != 1) {
			t.Fatalf("strict=%v state=%+v", strict, state)
		}
	}
}

func TestCoverageRequiresExplicitCompletionAndMatchingEvidence(t *testing.T) {
	coverage := newExecutionCoverage()
	coverage.add("one", "target_1")
	coverage.add("two", "target_2")
	coverage.observe(ToolObservation{Target: "target_1", ResourceID: "one", EvidenceID: "one-ok", ToolName: "read", CallSequence: 1, Status: StatusSucceeded})
	coverage.observe(ToolObservation{Target: "target_2", ResourceID: "two", EvidenceID: "two-ok", ToolName: "read", CallSequence: 2, Status: StatusSucceeded})
	coverage.observe(ToolObservation{Target: "target_1", ResourceID: "one", EvidenceID: "one-timeout", ToolName: "read", Arguments: map[string]any{"attachment": "other"}, CallSequence: 3, Status: StatusFailed})
	if coverage.snapshot(false, true)[0].Status != "failed" {
		t.Fatal("a tool call was mistaken for a completed target")
	}
	finish := coverage.finishTool()
	args := map[string]any{"targets": []string{"target_1"}, "status": "complete"}
	if _, err := finish.Invoke(t.Context(), args); err == nil {
		t.Fatal("accepted completion despite an unresolved tool failure")
	}
	coverage.observe(ToolObservation{Target: "target_1", ResourceID: "one", EvidenceID: "one-retry", ToolName: "read", Arguments: map[string]any{"attachment": "other"}, CallSequence: 4, Status: StatusSucceeded})

	if _, err := finish.Invoke(t.Context(), args); err != nil {
		t.Fatal(err)
	}
	if got := coverage.snapshot(false, true)[0]; got.Status != "succeeded" || len(got.EvidenceIDs) != 2 || got.EvidenceIDs[0] != "one-ok" || got.EvidenceIDs[1] != "one-retry" {
		t.Fatalf("unexpected coverage result: %+v", got)
	}
}

func TestCoverageSnapshotCanReportObservedTargetsWithoutCompletenessRequirement(t *testing.T) {
	coverage := newExecutionCoverage()
	coverage.add("observed", "target_1")
	coverage.add("unread", "target_2")
	coverage.observe(ToolObservation{
		Target: "target_1", ResourceID: "observed",
		EvidenceID: "evidence-1",
		ToolName:   "read_status",
		Status:     StatusSucceeded,
	})
	coverage.loaded("target_2", true)

	states := coverage.snapshot(false, false)
	if len(states) != 2 {
		t.Fatalf("snapshot has %d targets, want 2", len(states))
	}
	if states[0].Status != "observed" || len(states[0].EvidenceIDs) != 1 {
		t.Fatalf("observed target state = %+v", states[0])
	}
	if states[1].Status != "context_loaded" {
		t.Fatalf("unread target state = %+v, want context_loaded", states[1])
	}
}

func TestStrictCoverageRejectsLoadedContextWithoutCompletedCheck(t *testing.T) {
	coverage := newExecutionCoverage()
	coverage.add("target", "target_1")
	coverage.loaded("target_1", true)

	state := coverage.snapshot(false, true)[0]
	if state.Status != "failed" || state.ErrorCode != "outcome_not_recorded" {
		t.Fatalf("strict target state = %+v, want failed without explicit completion", state)
	}
}

func TestCoverageCanRegisterTargetsWhileRecordingObservations(t *testing.T) {
	coverage := newExecutionCoverage()
	var workers sync.WaitGroup
	for index := range 32 {
		workers.Go(func() {
			resourceID := fmt.Sprintf("resource-%d", index)
			coverage.add(resourceID, fmt.Sprintf("target_%d", index+1))
			coverage.observe(ToolObservation{
				Target: fmt.Sprintf("target_%d", index+1), ResourceID: resourceID,
				EvidenceID: fmt.Sprintf("evidence-%d", index),
				ToolName:   "read_status",
				Status:     StatusSucceeded,
			})
		})
	}
	workers.Wait()

	states := coverage.snapshot(false, false)
	if len(states) != 32 {
		t.Fatalf("snapshot has %d targets, want 32", len(states))
	}
	for _, state := range states {
		if state.Status != "observed" || len(state.EvidenceIDs) != 1 {
			t.Fatalf("unexpected concurrent target state: %+v", state)
		}
	}
}

func TestFinishCheckNeedsOwnCompleteObservation(t *testing.T) {
	for _, obs := range []ToolObservation{{Target: "target_2", ResourceID: "two", EvidenceID: "e", Status: StatusSucceeded}, {Target: "target_1", ResourceID: "one", Status: StatusSucceeded}, {Target: "target_1", ResourceID: "one", EvidenceID: "e", Status: StatusSucceeded, Result: ToolResult{Truncated: true}}} {
		c := newExecutionCoverage()
		c.add("one", "target_1")
		c.add("two", "target_2")
		c.observe(obs)
		finish := c.finishTool()
		if _, err := finish.Invoke(t.Context(), map[string]any{"targets": []string{"target_1"}, "status": "complete"}); err == nil {
			t.Fatalf("accepted %+v", obs)
		}
	}
}
