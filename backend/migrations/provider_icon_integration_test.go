//go:build integration

package migrations

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"opsseek/backend/llm"
)

func TestProviderTypeIconMigration(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	migrate := func(name string) {
		t.Helper()
		sql, err := migrationFiles.ReadFile("sql/0013_provider_type_icon" + name + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	migrate(".down")
	const config = `{"provider_type":"openai","base_url":"https://example.test","models":[{"name":"test","status":"active","tags":["text","stream","tool_calling"]}]}`
	var scope string
	err := pool.QueryRow(ctx, `INSERT INTO providers(id,scope_id,name,config)
 SELECT 'channel',id,'test',$1::jsonb || '{"icon":"custom"}'::jsonb FROM scopes WHERE scope_type='platform'
 RETURNING scope_id`, config).Scan(&scope)
	if err != nil {
		t.Fatal(err)
	}
	migrate("")
	var intact bool
	if err := pool.QueryRow(ctx, `SELECT config=$1::jsonb FROM providers WHERE id='channel'`, config).Scan(&intact); err != nil || !intact {
		t.Fatalf("unexpected config after migration: %v", err)
	}
	_, err = pool.Exec(ctx, `UPDATE providers SET config=config || '{"icon":null}'::jsonb WHERE id='channel'`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "providers_no_custom_icon" {
		t.Fatalf("unexpected constraint result: %v", err)
	}
	service := llm.NewService(llm.NewStore(pool), llm.NewProviderStore(pool))
	for _, purpose := range []llm.Purpose{llm.PurposeDiagnosis, llm.PurposeInspection} {
		items, err := service.Available(ctx, scope, purpose)
		if err != nil || len(items) != 1 || items[0].ProviderType != "openai" {
			t.Fatalf("%s available providers: %+v %v", purpose, items, err)
		}
	}
}
