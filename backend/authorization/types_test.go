package authorization

import (
	"context"
	"testing"
)

func TestCapabilityAllowedFailsClosedForMissingExecutionPermission(t *testing.T) {
	ctx := WithCapabilityFilter(context.Background(), ScopeFilter{
		Permission: SkillExecute,
		ScopeIDs:   []string{"scope-1"},
	})
	if CapabilityAllowed(ctx, ExpertUse, "scope-1") {
		t.Fatal("missing execution permission was allowed")
	}
	if !CapabilityAllowed(ctx, SkillExecute, "scope-1") {
		t.Fatal("configured execution permission was denied")
	}
}
