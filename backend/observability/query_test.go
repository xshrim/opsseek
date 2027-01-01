package observability

import (
	"testing"
	"time"
)

func TestModelDecision(t *testing.T) {
	t.Parallel()
	states := map[string]*traceStepState{}
	outputs := map[string]*traceStepState{}
	add := func(executionID, typ string, sequence int64, iteration int, payload map[string]any) string {
		payload["iteration"] = iteration
		key, parent := traceStepKey(executionID, typ, payload)
		target := states
		if eventKind(typ) == "assistant" {
			target = outputs
		}
		if target[key] == nil {
			target[key] = &traceStepState{step: TraceStep{ID: key, ParentID: parent, Kind: "model", Metadata: map[string]any{}}}
		}
		updateTraceStep(target[key], typ, "running", time.Unix(sequence, 0), sequence, payload)
		return key
	}
	id := add("a", "model.started", 1, 1, map[string]any{"model_name": "model-a"})
	add("a", "model.input", 2, 1, map[string]any{"content": "request"})
	add("a", "model.failed", 3, 1, map[string]any{"error": "timeout"})
	add("a", "assistant.completed", 4, 1, map[string]any{"text": "partial", "duration_ms": float64(10)})
	next := add("a", "assistant.delta", 5, 2, map[string]any{"text": "first "})
	add("a", "assistant.delta", 6, 2, map[string]any{"text": "second"})
	other := add("b", "assistant.completed", 1, 1, map[string]any{"model_name": "model-b", "text": "answer"})
	mergeModelOutputs(states, outputs)
	model := states[id]
	if len(states) != 3 || model.step.Name != "model-a" || model.step.Input != "request" || model.step.Output != "partial" ||
		model.step.Status != "failed" || model.step.Error != "timeout" || *model.step.DurationMS != 2000 ||
		model.step.Sequence != 4 || model.lastSequence != 4 {
		t.Fatalf("late output changed the call or was lost: %+v", model)
	}
	if step := states[next].step; step.Name != "模型决策" || step.Output != "first second" || step.ParentID != "a:execution" {
		t.Fatalf("streaming decision = %+v", step)
	}
	if step := states[other].step; step.Name != "model-b" || step.Output != "answer" || step.Status != "succeeded" {
		t.Fatalf("output-only decision = %+v", step)
	}
}

func TestInvestigationGroup(t *testing.T) {
	t.Parallel()
	if got := investigationGroup("diagnosis:run-1:2:investigation_3:1"); got != "diagnosis:run-1:2:investigations" {
		t.Fatalf("group = %q", got)
	}
	if got := investigationGroup("inspection:run-1:2:investigation_1:1"); got != "inspection:run-1:2:investigations" {
		t.Fatal(got)
	}
	if got := investigationGroup("diagnosis:run-1:2:main:1"); got != "" {
		t.Fatalf("main execution was grouped: %q", got)
	}
}

func TestTraceStepKeyHierarchy(t *testing.T) {
	t.Parallel()
	payload := map[string]any{"iteration": float64(2), "call_id": "call-1", "tool": "query"}
	toolID, parentID := traceStepKey("exec-1", "tool.requested", payload)
	if toolID != "exec-1:tool:call-1" || parentID != "exec-1:model:2" {
		t.Fatalf("tool hierarchy = %q, %q", toolID, parentID)
	}
	rootID, rootParent := traceStepKey("exec-1", "execution.started", nil)
	if rootID != "exec-1:execution" || rootParent != "" {
		t.Fatalf("execution hierarchy = %q, %q", rootID, rootParent)
	}
}

func TestEventTerminalStatus(t *testing.T) {
	t.Parallel()
	for _, item := range []struct {
		typ, status, want string
	}{
		{typ: "assistant.completed", status: "running", want: "succeeded"},
		{typ: "tool.failed", status: "failed", want: "failed"},
		{typ: "execution.cancelled", status: "cancelled", want: "cancelled"},
	} {
		if got := eventTerminalStatus(item.typ, item.status); got != item.want {
			t.Fatalf("%s = %q, want %q", item.typ, got, item.want)
		}
	}
}
