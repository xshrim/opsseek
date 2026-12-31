//go:build integration

package migrations

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestBundleDraftPreviewMigrationRoundTrip(t *testing.T) {
	pool := integrationPool(t)
	ctx := t.Context()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO repository_bundle_drafts(owner_id,bundle) VALUES('tester','original')`); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"0002_bundle_draft_preview.down.sql", "0002_bundle_draft_preview.sql"} {
		sql, err := migrationFiles.ReadFile("sql/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	var intact bool
	if err := pool.QueryRow(ctx, `SELECT bundle='original' AND validated_preview IS NULL FROM repository_bundle_drafts WHERE owner_id='tester'`).Scan(&intact); err != nil || !intact {
		t.Fatal("draft lost during rollback", err)
	}
}

func TestApplyWaitsForAdvisoryLock(t *testing.T) {
	pool := integrationPool(t)
	blocker, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatalf("acquire blocking connection: %v", err)
	}
	locked := true
	if _, err := blocker.Exec(context.Background(), "SELECT pg_advisory_lock($1)", migrationAdvisoryLockID); err != nil {
		blocker.Release()
		t.Fatalf("acquire blocking advisory lock: %v", err)
	}
	t.Cleanup(func() {
		if locked {
			_, _ = blocker.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", migrationAdvisoryLockID)
		}
		blocker.Release()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- Apply(ctx, pool) }()
	select {
	case err := <-result:
		t.Fatalf("Apply() returned before advisory lock was released: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	var unlocked bool
	if err := blocker.QueryRow(context.Background(), "SELECT pg_advisory_unlock($1)", migrationAdvisoryLockID).Scan(&unlocked); err != nil {
		t.Fatalf("release blocking advisory lock: %v", err)
	}
	if !unlocked {
		t.Fatal("blocking advisory lock was not held")
	}
	locked = false
	blocker.Release()
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("Apply() error = %v", err)
		}
	case <-ctx.Done():
		t.Fatalf("Apply() did not complete after advisory lock release: %v", ctx.Err())
	}
}

func TestAuthorizationCacheMigration(t *testing.T) {
	pool := integrationPool(t)
	ctx := context.Background()
	if err := Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var cacheTable *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('cache_entries')::text").Scan(&cacheTable); err != nil {
		t.Fatal(err)
	}
	if cacheTable == nil {
		t.Fatal("authorization cache table is missing")
	}
	var condition any
	if err := pool.QueryRow(ctx, "SELECT schema #> '{properties,edges,items,properties,condition}' FROM resource_schemas WHERE kind='Workflow'").Scan(&condition); err != nil {
		t.Fatal(err)
	}
	if condition != nil {
		t.Fatalf("workflow condition edge schema remains: %s", condition)
	}
	var nodeTypes []byte
	if err := pool.QueryRow(ctx, "SELECT schema #> '{properties,nodes,items,properties,type,enum}' FROM resource_schemas WHERE kind='Workflow'").Scan(&nodeTypes); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(nodeTypes), `"condition"`) {
		t.Fatalf("workflow condition node remains supported: %s", nodeTypes)
	}
	var before int64
	if err := pool.QueryRow(ctx, "SELECT revision FROM authorization_revision WHERE id=true").Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO users(id,name,password_hash) VALUES('cache-migration-user','before','unused')"); err != nil {
		t.Fatal(err)
	}
	var afterInsert int64
	if err := pool.QueryRow(ctx, "SELECT revision FROM authorization_revision WHERE id=true").Scan(&afterInsert); err != nil {
		t.Fatal(err)
	}
	if afterInsert <= before {
		t.Fatalf("user creation did not invalidate authorization revision: before=%d after=%d", before, afterInsert)
	}
	if _, err := pool.Exec(ctx, "UPDATE users SET name='after' WHERE id='cache-migration-user'"); err != nil {
		t.Fatal(err)
	}
	var afterMetadataUpdate int64
	if err := pool.QueryRow(ctx, "SELECT revision FROM authorization_revision WHERE id=true").Scan(&afterMetadataUpdate); err != nil {
		t.Fatal(err)
	}
	if afterMetadataUpdate != afterInsert {
		t.Fatalf("user display-name update invalidated authorization revision: before=%d after=%d", afterInsert, afterMetadataUpdate)
	}
	if _, err := pool.Exec(ctx, "UPDATE users SET status='disabled' WHERE id='cache-migration-user'"); err != nil {
		t.Fatal(err)
	}
	var afterStatusUpdate int64
	if err := pool.QueryRow(ctx, "SELECT revision FROM authorization_revision WHERE id=true").Scan(&afterStatusUpdate); err != nil {
		t.Fatal(err)
	}
	if afterStatusUpdate <= afterMetadataUpdate {
		t.Fatalf("user status update did not invalidate authorization revision: before=%d after=%d", afterMetadataUpdate, afterStatusUpdate)
	}
}

func TestConcurrentApplyIsIdempotent(t *testing.T) {
	pool := integrationPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := make(chan struct{})
	errorsByRun := make(chan error, 2)
	var wait sync.WaitGroup
	for range 2 {
		wait.Add(1)
		go func() { defer wait.Done(); <-start; errorsByRun <- Apply(ctx, pool) }()
	}
	close(start)
	wait.Wait()
	close(errorsByRun)
	for err := range errorsByRun {
		if err != nil {
			t.Fatalf("concurrent Apply() error = %v", err)
		}
	}
	items, err := load()
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	var applied int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM schema_migrations").Scan(&applied); err != nil {
		t.Fatalf("count applied migrations: %v", err)
	}
	if applied != len(items) {
		t.Fatalf("applied migrations = %d, want %d", applied, len(items))
	}
	var grantedPermissions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM role_permissions permission JOIN roles role ON role.id=permission.role_id WHERE role.name='PlatformAdmin' AND permission.permission=ANY(ARRAY['notification:read','notification:channel:manage','notification:channel:use','notification:rule:manage','notification:delivery:read','notification:test','notification:retry'])`).Scan(&grantedPermissions); err != nil || grantedPermissions != 7 {
		t.Fatalf("PlatformAdmin notification permissions = %d, %v", grantedPermissions, err)
	}
	var checksummed int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM schema_migrations WHERE checksum ~ '^[0-9a-f]{64}$'").Scan(&checksummed); err != nil {
		t.Fatalf("count checksummed migrations: %v", err)
	}
	if checksummed != len(items) {
		t.Fatalf("checksummed migrations = %d, want %d", checksummed, len(items))
	}
	var platforms int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM platforms").Scan(&platforms); err != nil {
		t.Fatalf("count platforms: %v", err)
	}
	if platforms != 1 {
		t.Fatalf("platform count = %d, want 1", platforms)
	}
	var organizationStatusColumns int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name IN ('platforms', 'teams', 'projects') AND column_name = 'status'`).Scan(&organizationStatusColumns); err != nil {
		t.Fatalf("count organization status columns: %v", err)
	}
	if organizationStatusColumns != 0 {
		t.Fatalf("organization status columns = %d, want 0", organizationStatusColumns)
	}
	var identityTables int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name IN ('users', 'sessions')`).Scan(&identityTables); err != nil {
		t.Fatalf("count identity tables: %v", err)
	}
	if identityTables != 2 {
		t.Fatalf("identity tables = %d, want 2", identityTables)
	}
	var resourceCredentialTables int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = 'resource_credentials'`).Scan(&resourceCredentialTables); err != nil {
		t.Fatalf("count resource credential tables: %v", err)
	}
	if resourceCredentialTables != 0 {
		t.Fatalf("resource credential tables = %d, want 0", resourceCredentialTables)
	}
	var resourceCredentialColumns int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'resources' AND column_name IN ('credential_id', 'credential_ciphertext', 'credential_key_version', 'credential_purpose')`).Scan(&resourceCredentialColumns); err != nil {
		t.Fatalf("count resource credential columns: %v", err)
	}
	if resourceCredentialColumns != 3 {
		t.Fatalf("resource credential columns = %d, want 3 embedded columns", resourceCredentialColumns)
	}
	var userCredentialTables int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = 'credentials'`).Scan(&userCredentialTables); err != nil {
		t.Fatalf("count user credential tables: %v", err)
	}
	if userCredentialTables != 0 {
		t.Fatalf("user credential tables = %d, want 0", userCredentialTables)
	}
	var userCredentialColumns int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'users' AND column_name IN ('password_hash', 'password_changed_at', 'must_change_password')`).Scan(&userCredentialColumns); err != nil {
		t.Fatalf("count user credential columns: %v", err)
	}
	if userCredentialColumns != 3 {
		t.Fatalf("embedded user credential columns = %d, want 3", userCredentialColumns)
	}
	var resourceStatusColumns int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'resources' AND column_name = 'status'`).Scan(&resourceStatusColumns); err != nil {
		t.Fatalf("count resource status columns: %v", err)
	}
	if resourceStatusColumns != 1 {
		t.Fatalf("resource status columns = %d, want 1", resourceStatusColumns)
	}
	var notificationCredentialColumns int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'notification_channels' AND column_name = 'credential_id'`).Scan(&notificationCredentialColumns); err != nil {
		t.Fatalf("count notification credential columns: %v", err)
	}
	if notificationCredentialColumns != 0 {
		t.Fatalf("notification credential columns = %d, want 0", notificationCredentialColumns)
	}
}

func TestAuditRetentionIsAppendOnlyAndRecorded(t *testing.T) {
	pool := integrationPool(t)
	ctx := context.Background()
	if err := Apply(ctx, pool); err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	var eventID string
	if err := pool.QueryRow(ctx, `INSERT INTO audit_events (action, result, details, created_at) VALUES ('retention.test', 'success', '{}'::jsonb, now() - interval '90 days') RETURNING id::text`).Scan(&eventID); err != nil {
		t.Fatalf("insert audit event: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE audit_events SET action = 'tampered' WHERE id = $1::text`, eventID); err == nil {
		t.Fatal("UPDATE audit_events succeeded, want append-only rejection")
	}
	var removed int64
	if err := pool.QueryRow(ctx, `SELECT prune_audit_events(now() - interval '60 days', 's3://audit/export-001', 'integration-test')`).Scan(&removed); err != nil {
		t.Fatalf("prune audit events: %v", err)
	}
	if removed != 1 {
		t.Fatalf("prune removed = %d, want 1", removed)
	}
	var runs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_retention_runs WHERE export_reference = 's3://audit/export-001' AND deleted_count = 1`).Scan(&runs); err != nil {
		t.Fatalf("count retention runs: %v", err)
	}
	if runs != 1 {
		t.Fatalf("retention runs = %d, want 1", runs)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM audit_retention_runs`); err == nil {
		t.Fatal("DELETE audit_retention_runs succeeded, want append-only rejection")
	}
}

func TestApplyRejectsChecksumMismatch(t *testing.T) {
	pool := integrationPool(t)
	if err := Apply(context.Background(), pool); err != nil {
		t.Fatalf("initial Apply() error = %v", err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE schema_migrations SET checksum = 'tampered' WHERE version = (SELECT min(version) FROM schema_migrations)`); err != nil {
		t.Fatalf("tamper migration checksum: %v", err)
	}
	err := Apply(context.Background(), pool)
	if err == nil || !strings.Contains(err.Error(), "checksum does not match") {
		t.Fatalf("Apply() error = %v, want checksum mismatch", err)
	}
}

func TestBaselineContainsProjectViewerRole(t *testing.T) {
	pool := integrationPool(t)
	ctx := context.Background()
	if err := Apply(ctx, pool); err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM roles WHERE name = 'ProjectViewer' AND scope_type = 'project'`).Scan(&count); err != nil {
		t.Fatalf("count ProjectViewer roles: %v", err)
	}
	if count != 1 {
		t.Fatalf("ProjectViewer roles = %d, want 1", count)
	}
}

func integrationPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("OPSK_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("OPSK_TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect integration database: %v", err)
	}
	schema := fmt.Sprintf("migration_test_%d", time.Now().UnixNano())
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		adminPool.Close()
		t.Fatalf("create integration schema: %v", err)
	}
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		adminPool.Close()
		t.Fatalf("parse integration database config: %v", err)
	}
	// Keep the test's migration history isolated from an existing public schema.
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		adminPool.Close()
		t.Fatalf("connect integration schema: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = adminPool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
	})
	return pool
}
