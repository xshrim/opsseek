package engine

import (
	"fmt"
	"sync"
	"testing"
)

func TestSharedResourceKeepsObservedBinding(t *testing.T) {
	c := newExecutionCoverage()
	c.add("db", "target_1")
	c.add("db", "target_2")
	c.observe(ToolObservation{ResourceID: "db", Target: "target_2", EvidenceID: "e", Status: StatusSucceeded})
	if states := c.snapshot(false); len(states) != 1 || states[0].Status != "observed" || len(states[0].EvidenceIDs) != 1 {
		t.Fatal(states)
	}
}

func TestDelegatedObservation(t *testing.T) {
	coverage := newExecutionCoverage()
	coverage.add("db", "target_1")
	request := Request{Context: ContextRequest{coverage: coverage, TrackTargetStates: true}}
	lifecycle := newExecutionLifecycle(t.Context(), &Runtime{}, &request)
	ShareDelegatedEvidence(lifecycle.ctx, []EvidenceReference{{Type: "tool", Target: "target_1", ResourceID: "db", ID: "e1", Status: StatusSucceeded}})
	if state := coverage.snapshot(false)[0]; state.Status != "observed" || state.ToolCalls != 1 || len(state.EvidenceIDs) != 1 {
		t.Fatal(state)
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

	states := coverage.snapshot(false)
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

	states := coverage.snapshot(false)
	if len(states) != 32 {
		t.Fatalf("snapshot has %d targets, want 32", len(states))
	}
	for _, state := range states {
		if state.Status != "observed" || len(state.EvidenceIDs) != 1 {
			t.Fatalf("unexpected concurrent target state: %+v", state)
		}
	}
}
