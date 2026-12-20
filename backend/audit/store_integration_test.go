//go:build integration

package audit_test

import (
	"testing"
	"time"

	"opsseek/backend/audit"
	"opsseek/backend/internal/testdb"
	"opsseek/backend/pagination"
)

func TestAuditCursorWithIdenticalTimestamps(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	var scope string
	if err := pool.QueryRow(ctx, `SELECT id FROM scopes WHERE scope_type='platform'`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	service := audit.NewService(audit.NewStore(pool))
	at := time.Now().UTC().Truncate(time.Second)
	for _, id := range []string{"", "", "", scope} {
		if err := service.Record(ctx, audit.Event{Action: "pagination.test", ScopeID: id, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := service.List(ctx, nil, 2, nil)
	if err != nil || len(first) != 2 {
		t.Fatalf("first=%v err=%v", first, err)
	}
	last := first[1]
	second, err := service.List(ctx, nil, 2, &pagination.Position{CreatedAt: last.CreatedAt, ID: last.ID})
	if err != nil || len(second) != 1 || second[0].ID >= last.ID {
		t.Fatalf("second=%v err=%v", second, err)
	}
	all, err := service.List(ctx, []string{scope}, 5, nil)
	if err != nil || len(all) != 4 {
		t.Fatalf("visible=%v err=%v", all, err)
	}
}
