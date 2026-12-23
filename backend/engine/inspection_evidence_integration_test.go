//go:build integration

package engine

import (
	"testing"
	"time"

	"opsseek/backend/authorization"
	"opsseek/backend/internal/testdb"
)

func TestInspectionEvidenceRequiresMatchingAuthorizedObservation(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	var scope, id string
	if err := pool.QueryRow(ctx, `SELECT scope_id FROM platforms LIMIT 1`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO resources(scope_id,kind,schema_version,name,config) VALUES($1,'PostgreSQL',1,'inspection-test','{}') RETURNING id`, scope).Scan(&id); err != nil {
		t.Fatal(err)
	}
	s := NewPostgresStore(pool)
	req := Request{ExecutionID: "inspection-test", ScopeID: scope, ActorID: "actor", Purpose: PurposeInspection}
	if err := s.EnsureExecution(ctx, req); err != nil {
		t.Fatal(err)
	}
	eid, err := s.SaveExecutionEvidence(ctx, req.ExecutionID, scope, ToolObservation{ResourceID: id, Type: "resource", Status: StatusSucceeded, ToolName: "query", CollectedAt: time.Now(), Result: ToolResult{Output: map[string]any{"status": "ok"}}})
	if err != nil {
		t.Fatal(err)
	}
	refs := []EvidenceReference{{ID: eid, ExecutionID: req.ExecutionID, ResourceID: id}}
	if _, err = s.InspectionEvidence(ctx, scope, refs); err == nil {
		t.Fatal("missing permission accepted")
	}
	ctx = authorization.WithResourceUseFilter(ctx, authorization.ResourceFilter{ResourceIDs: []string{id}})
	got, err := s.InspectionEvidence(ctx, scope, refs)
	if err != nil || len(got) != 1 || got[0].Summary == "" {
		t.Fatalf("load summaries: %+v %v", got, err)
	}
	refs[0].ResourceID = ""
	if _, err = s.InspectionEvidence(ctx, scope, refs); err != nil {
		t.Fatal(err)
	}
	denied := authorization.WithResourceUseFilter(ctx, authorization.ResourceFilter{ResourceIDs: []string{"other"}})
	if _, err = s.InspectionEvidence(denied, scope, refs); err == nil {
		t.Fatal("revoked access accepted")
	}
	refs[0].ExecutionID = "other"
	if _, err = s.InspectionEvidence(ctx, scope, refs); err == nil {
		t.Fatal("wrong execution accepted")
	}
}
