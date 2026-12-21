package observability

import "testing"

func TestInvestigationGroup(t *testing.T) {
	t.Parallel()
	if got := investigationGroup("diagnosis:run-1:2:investigation_3:1"); got != "diagnosis:run-1:2:investigations" {
		t.Fatalf("group = %q", got)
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
