//go:build integration

package migrations

import "testing"

func TestRemoveDependencyRequiredRoundTrip(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".down", ""} {
		b, err := migrationFiles.ReadFile("sql/0016_remove_dependency_required" + suffix + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(b)); err != nil {
			t.Fatal(err)
		}
		var flag, direction bool
		err = pool.QueryRow(ctx, `SELECT bool_or(column_name='required'), bool_or(column_name='direction')
FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='application_dependencies'`).Scan(&flag, &direction)
		if err != nil || flag != (suffix == ".down") || !direction {
			t.Fatalf("migration %q: required=%t direction=%t err=%v", suffix, flag, direction, err)
		}
	}
}

func TestDependencyDirectionMigrationRoundTrip(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".down", ""} {
		b, err := migrationFiles.ReadFile("sql/0015_dependency_direction" + suffix + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(b)); err != nil {
			t.Fatal(err)
		}
		var n int
		err = pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
WHERE table_schema=current_schema() AND table_name IN ('application_dependencies','application_relations')
AND column_name='direction' AND column_default LIKE '%forward%' AND is_nullable='NO'`).Scan(&n)
		if err != nil || suffix == "" && n != 2 || suffix != "" && n != 0 {
			t.Fatalf("migration %q: %d, %v", suffix, n, err)
		}
	}
}
