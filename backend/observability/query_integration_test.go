//go:build integration

package observability_test

import (
	"testing"
	"time"

	"opsseek/backend/authorization"
	"opsseek/backend/internal/testdb"
	"opsseek/backend/observability"
)

func TestListAcceptsChannelModelAndEngineFilters(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	var scopeID string
	if err := pool.QueryRow(ctx, `SELECT id FROM scopes WHERE scope_type='platform'`).Scan(&scopeID); err != nil {
		t.Fatal(err)
	}
	query := observability.NewQuery(pool)
	filter := authorization.ScopeFilter{ScopeIDs: []string{scopeID}}
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	end := start.Add(time.Second)
	for _, created := range []time.Time{start.Add(-time.Microsecond), start, end.Add(-time.Microsecond), end} {
		if _, err := pool.Exec(ctx, `INSERT INTO diagnosis_sessions (scope_id, status, scope_shared, created_at) VALUES ($1,'succeeded',true,$2)`, scopeID, created); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		window observability.ListFilter
		count  int
	}{
		{observability.ListFilter{From: &start, To: &end}, 2},
		{observability.ListFilter{Recent: 5 * time.Minute}, 4},
		{observability.ListFilter{Recent: 5 * time.Second}, 0},
	} {
		page, err := query.List(ctx, filter, "actor", tc.window, 1, 30)
		if err != nil || len(page.Items) != tc.count || page.Summary.Total != int64(tc.count) {
			t.Fatalf("window %+v: got %+v, err %v", tc.window, page, err)
		}
	}
	for number := 1; number <= 2; number++ {
		page, err := query.List(ctx, filter, "actor", observability.ListFilter{}, number, 2)
		if err != nil || len(page.Items) != 2 || page.HasMore != (number == 1) || (number == 1 && (page.Next == nil || *page.Next != "2")) || (number == 2 && page.Next != nil) {
			t.Fatalf("page %d: %+v, err %v", number, page, err)
		}
	}
	for _, listFilter := range []observability.ListFilter{
		{ScopeID: scopeID},
		{ScopeID: scopeID, Channel: "provider"},
		{ScopeID: scopeID, Model: "model"},
		{ScopeID: scopeID, Engine: "diagnosis"},
		{ScopeID: scopeID, Channel: "provider", Model: "model", Engine: "diagnosis"},
	} {
		page, err := query.List(ctx, filter, "actor", listFilter, 1, 30)
		if err != nil {
			t.Fatalf("List(%+v): %v", listFilter, err)
		}
		if page.Total == nil || page.Summary.Total != *page.Total {
			t.Fatalf("summary total = %d, page total = %v", page.Summary.Total, page.Total)
		}
		if page.Summary.Succeeded+page.Summary.Failed+page.Summary.Active > page.Summary.Total {
			t.Fatalf("summary status counts exceed total: %+v", page.Summary)
		}
		if page.Summary.AverageDurationMS < 0 {
			t.Fatalf("average duration is negative: %+v", page.Summary)
		}
	}
}
