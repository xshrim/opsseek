package engine

import (
	"fmt"
	"sync"
	"testing"
)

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
	args := map[string]any{"resource_ref": "target_1", "status": "complete", "evidence_ids": []any{"two-ok"}}
	if _, err := finish.Invoke(t.Context(), args); err == nil {
		t.Fatal("accepted evidence from a different target")
	}
	args["evidence_ids"] = []any{"one-ok"}
	if _, err := finish.Invoke(t.Context(), args); err == nil {
		t.Fatal("accepted completion despite an unresolved tool failure")
	}
	coverage.observe(ToolObservation{ResourceID: "one", EvidenceID: "one-retry", ToolName: "read", Arguments: map[string]any{"attachment": "other"}, CallSequence: 4, Status: StatusSucceeded})
	args["evidence_ids"] = []any{"one-ok", "one-retry"}
	if _, err := finish.Invoke(t.Context(), args); err != nil {
		t.Fatal(err)
	}
	if got := coverage.snapshot(false, true)[0]; got.Status != "succeeded" || len(got.EvidenceIDs) != 2 {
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
	coverage.markLoaded("unread")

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
	coverage.markLoaded("target")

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
