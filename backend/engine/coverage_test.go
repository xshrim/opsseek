package engine

import (
	"fmt"
	"sync"
	"testing"
)

func TestSharedResourceRequiresAllBindings(t *testing.T) {
	req := Request{Context: ContextRequest{ResourceIDs: []string{"db"}, BindingOptions: BindingOptions{"db": {{"database": "orders"}, {"database": "billing"}}}, DynamicResources: true, RequireCoverage: true}}
	runtime := Runtime{resolver: fakeRuntimeContextResolver{resolved: ResolvedContext{Resources: []ContextResource{{ID: "db", Kind: "PostgreSQL"}}}}}
	closeContext, err := runtime.setupDynamicContext(t.Context(), &req)
	if err != nil {
		t.Fatal(err)
	}
	defer closeContext()
	load, finish := req.InternalTools[0], req.InternalTools[1]
	args := map[string]any{"resource_ref": "target_1"}
	if _, err = load.Invoke(t.Context(), args); err == nil {
		t.Fatal("ambiguous load")
	}
	for i := 1; i <= 2; i++ {
		args["binding"] = i
		if _, err = load.Invoke(t.Context(), args); err != nil {
			t.Fatal(err)
		}
		req.Context.coverage.observe(ToolObservation{ResourceID: "db", EvidenceID: fmt.Sprint(i), Status: StatusSucceeded, ToolName: "read"})
		_, err = finish.Invoke(t.Context(), map[string]any{"resource_ref": "target_1", "status": "complete"})
		if (err == nil) != (i == 2) {
			t.Fatalf("binding %d completion %v", i, err)
		}
	}
}

func TestCoverageRequiresExplicitCompletionAndMatchingEvidence(t *testing.T) {
	coverage := newExecutionCoverage()
	coverage.add("one", "target_1")
	coverage.add("two", "target_2")
	coverage.observe(ToolObservation{ResourceID: "one", EvidenceID: "one-ok", ToolName: "read", CallSequence: 1, Status: StatusSucceeded})
	coverage.observe(ToolObservation{ResourceID: "two", EvidenceID: "two-ok", ToolName: "read", CallSequence: 2, Status: StatusSucceeded})
	coverage.observe(ToolObservation{ResourceID: "one", EvidenceID: "one-timeout", ToolName: "read", Arguments: map[string]any{"attachment": "other"}, CallSequence: 3, Status: StatusFailed})
	if coverage.snapshot(false, true)[0].Status != "failed" {
		t.Fatal("a tool call was mistaken for a completed target")
	}
	finish := coverage.finishTool(map[string]string{"target_1": "one", "target_2": "two"})
	args := map[string]any{"resource_ref": "target_1", "status": "complete"}
	if _, err := finish.Invoke(t.Context(), args); err == nil {
		t.Fatal("accepted completion despite an unresolved tool failure")
	}
	coverage.observe(ToolObservation{ResourceID: "one", EvidenceID: "one-retry", ToolName: "read", Arguments: map[string]any{"attachment": "other"}, CallSequence: 4, Status: StatusSucceeded})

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
		ResourceID: "observed",
		EvidenceID: "evidence-1",
		ToolName:   "read_status",
		Status:     StatusSucceeded,
	})
	coverage.selectBinding("unread", 1)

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
	coverage.selectBinding("target", 1)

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
				ResourceID: resourceID,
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
	for _, obs := range []ToolObservation{{ResourceID: "two", EvidenceID: "e", Status: StatusSucceeded}, {ResourceID: "one", Status: StatusSucceeded}, {ResourceID: "one", EvidenceID: "e", Status: StatusSucceeded, Result: ToolResult{Truncated: true}}} {
		c := newExecutionCoverage()
		c.add("one", "target_1")
		c.add("two", "target_2")
		c.observe(obs)
		finish := c.finishTool(map[string]string{"target_1": "one"})
		if _, err := finish.Invoke(t.Context(), map[string]any{"resource_ref": "target_1", "status": "complete"}); err == nil {
			t.Fatalf("accepted %+v", obs)
		}
	}
}
