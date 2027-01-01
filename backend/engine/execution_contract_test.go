package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"opsseek/backend/authorization"
)

type versionFixture struct {
	plan  ExecutionPlan
	group ExpertGroup
	err   error
}

func (v versionFixture) ResolvePlan(context.Context, string, string, string) (ExecutionPlan, error) {
	return v.plan, v.err
}
func (v versionFixture) Resolve(context.Context, string, string) (Expert, error) {
	return Expert{ExpertID: "expert", ExpertVersionID: "v1"}, v.err
}
func (v versionFixture) ResolveVersion(ctx context.Context, scope, id, _ string) (Expert, error) {
	return v.Resolve(ctx, scope, id)
}
func (v versionFixture) ResolveGroup(context.Context, string, string) (ExpertGroup, error) {
	return v.group, v.err
}

func TestCapabilityPinsCheckPublishedIdentity(t *testing.T) {
	fixture := versionFixture{plan: ExecutionPlan{SourceSkillID: "skill", SourceVersionID: "v1"}, group: ExpertGroup{GroupID: "group", ExpertGroupVersionID: "gv1", Members: []ExpertGroupMember{{Expert: Expert{ExpertID: "member"}}}}}
	r := CapabilityResolver{Plans: fixture, Experts: fixture}
	for _, selection := range []CapabilityVersions{
		{SkillID: "other"}, {SkillID: "skill", SkillVersionID: "v2"}, {SkillVersionID: "v1"},
		{ExpertID: "other"}, {ExpertID: "expert", ExpertVersionID: "v2"},
		{ExpertGroupID: "group"}, {ExpertGroupID: "group", ExpertGroupVersionID: "gv1"},
		{ExpertID: "expert", ExpertGroupID: "group"},
	} {
		if _, err := r.Pin(t.Context(), "scope", selection); !errors.Is(err, ErrCapabilityVersion) {
			t.Fatalf("accepted %+v: %v", selection, err)
		}
	}
	fixture.group.Members[0].Expert.ExpertVersionID = "member-v1"
	pins, err := r.Pin(t.Context(), "scope", CapabilityVersions{SkillID: "skill", ExpertGroupID: "group"})
	if err != nil || pins.SkillVersionID != "v1" || pins.ExpertGroupVersionID != "gv1" {
		t.Fatalf("pins %+v: %v", pins, err)
	}
	r.Experts = versionFixture{err: authorization.ErrForbidden}
	if _, err := r.Pin(t.Context(), "scope", CapabilityVersions{ExpertID: "expert"}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("permission error lost: %v", err)
	}
}

func TestEvidenceSummarySeparatesCandidateObservations(t *testing.T) {
	r := Result{ExecutionID: "parent", Evidence: []EvidenceReference{
		{ID: "k", Type: "knowledge", Status: StatusSucceeded, ResourceID: "db", KnowledgeBaseID: "kb"},
		{ID: "p", Status: StatusSucceeded, ResourceID: "db", Partial: true},
		{ID: "f", Status: StatusFailed, ResourceID: "db"},
		{ID: "other", Status: StatusSucceeded, ResourceID: "outside"},
	}}
	s := r.AssessEvidence([]string{"db", "unchecked"})
	if !s.HasKnowledge || s.HasResource || !s.Incomplete || len(s.Targets) != 2 || s.Targets["unchecked"] != (TargetEvidence{}) || s.Targets["db"] != (TargetEvidence{Partial: 1, Failed: 1}) {
		t.Fatalf("summary %+v", s)
	}
	if !r.AssessEvidence(nil).HasResource || r.AssessEvidence([]string{}).HasResource {
		t.Fatal("dynamic and empty selections mixed")
	}
	child := EvidenceReference{ID: "a", Status: StatusSucceeded, ResourceID: "db", ExecutionID: "child"}
	r.Evidence = append(r.Evidence, child, child)
	s = r.AssessEvidence([]string{"db"})
	if !s.HasResource || len(s.IDs) != 5 || s.Targets["db"].Complete != 1 || s.Targets["db"].ExecutionID != "child" {
		t.Fatalf("duplicate child %+v", s)
	}
	child.ID, child.ExecutionID = "b", "second"
	r.Evidence = append(r.Evidence, child)
	if got := r.AssessEvidence(nil).Targets["db"]; got.ExecutionID != "parent" || got.Complete != 2 {
		t.Fatalf("mixed sources %+v", got)
	}
}

func TestInterruptionPrecedenceAndUsage(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, code := range []string{"event_sink", "evidence_access", "evidence_storage", "forbidden", "execution_queue_timeout"} {
		stop := (Result{Status: StatusCancelled, ErrorCode: code}).Interruption(ctx, context.Canceled)
		if stop.AllowPartial || stop.Cancelled {
			t.Fatalf("unsafe recovery %+v", stop)
		}
	}
	if stop := (Result{ErrorCode: "timeout", Status: StatusCancelled}).Interruption(ctx, context.Canceled); !stop.Timeout || !stop.AllowPartial || stop.Cancelled {
		t.Fatalf("timeout %+v", stop)
	}
	if stop := (Result{ErrorCode: "provider_timeout"}).Interruption(t.Context(), context.DeadlineExceeded); stop.Code != "provider_timeout" || !stop.AllowPartial {
		t.Fatalf("provider timeout %+v", stop)
	}
	for _, status := range []Status{StatusCancelled, StatusFailed, StatusSucceeded} {
		ev := (Result{Status: status, TotalTokens: 42, Estimated: true, ToolCallCount: 2}).terminalEvent()
		if ev.TerminalStatus() != status || ev.Payload["total_tokens"] != int64(42) || ev.Payload["estimated"] != true || ev.Payload["tool_call_count"] != 2 {
			t.Fatalf("terminal %+v", ev)
		}
	}
}

func TestLiveAndReplayedActionProgress(t *testing.T) {
	e := Event{Type: "knowledge.requested", Payload: map[string]any{"call_sequence": int64(2), "purpose": "核实 token=secretvalue"}}
	e.normalizeProgress()
	step := ProgressStep{Type: e.Type}
	p := ProgressPayload{CallSequence: 2, Purpose: "核实 token=secretvalue"}
	if !p.Project(&step) || step.CallID != "2" || step.CallID != e.Payload["call_id"] || step.Text != e.Payload["purpose"] || strings.Contains(step.Text, "secretvalue") {
		t.Fatalf("step %+v event %+v", step, e)
	}
	if (Event{Type: "tool.failed", Status: StatusFailed}).TerminalStatus() != "" {
		t.Fatal("a failed action ended the entire execution")
	}
}

func TestRemainingBudgetDoesNotResetExhaustedLimit(t *testing.T) {
	b := Budget{MaxTokens: 100, MaxToolCalls: 5, MaxIterations: 10}
	if left, ok := b.Remaining(ExecutionTotals{TotalTokens: 20, ToolCallCount: 2}); !ok || left.MaxTokens != 80 || left.MaxToolCalls != 3 || left.MaxIterations != 10 {
		t.Fatalf("remaining %+v", left)
	}
	for _, usage := range []ExecutionTotals{{TotalTokens: 100}, {ToolCallCount: 6}} {
		if _, ok := b.Remaining(usage); ok {
			t.Fatal("restarted exhausted execution")
		}
		if left, ok := (Budget{}).Remaining(usage); !ok || left != (Budget{}) {
			t.Fatal("changed unspecified limits")
		}
	}
}

func TestKnowledgeCannotSatisfyResourceCoverage(t *testing.T) {
	c := newExecutionCoverage()
	c.add("db", "target_1")
	c.observe(ToolObservation{Target: "target_1", ResourceID: "db", Type: "knowledge", KnowledgeBaseID: "kb", Status: StatusSucceeded, EvidenceID: "knowledge"})
	if state := c.snapshot(false)[0]; state.Status != "not_checked" || state.ToolCalls != 0 {
		t.Fatalf("knowledge counted as check: %+v", state)
	}
}
