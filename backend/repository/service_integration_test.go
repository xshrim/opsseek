//go:build integration

package repository

import (
	"bytes"
	"context"
	"errors"
	"opsseek/backend/authorization"
	"opsseek/backend/migrations"
	"opsseek/backend/resource"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestBundleUploadLockRejectsConcurrentSessions(t *testing.T) {
	databaseURL := os.Getenv("OPSK_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("OPSK_TEST_DATABASE_URL is required")
	}
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	service := NewServiceWithStorage(StorageConfig{Postgres: pool}, 1, nil)
	release, err := service.LockBundleUpload(context.Background(), "repository-lock-test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.LockBundleUpload(context.Background(), "repository-lock-test"); !errors.Is(err, ErrBundleUploadInProgress) {
		t.Fatalf("second lock error = %v, want ErrBundleUploadInProgress", err)
	}
	release()
	release, err = service.LockBundleUpload(context.Background(), "repository-lock-test")
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	release()
}

func TestBundleDraftLifecycle(t *testing.T) {
	url := os.Getenv("OPSK_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("OPSK_TEST_DATABASE_URL is required")
	}
	ctx := authorization.WithScopeFilter(t.Context(), authorization.ScopeFilter{SubjectID: "alice"})
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = migrations.Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	runGitTest(t, root, "init", "-b", "main")
	runGitTest(t, root, "-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "--allow-empty", "-m", "initial")
	runGitTest(t, root, "bundle", "create", "export.bundle", "main")
	data, err := os.ReadFile(filepath.Join(root, "export.bundle"))
	if err != nil {
		t.Fatal(err)
	}
	service := NewServiceWithStorage(StorageConfig{Postgres: pool}, 1<<20, &bundleTestResources{item: resource.Resource{ID: "wrong", Kind: "Repository", Form: "Bundle"}})
	stage := func() string {
		d, err := service.StageBundle(ctx, "", bytes.NewReader(data))
		if err != nil || d.Preview.DefaultBranch != "main" {
			t.Fatalf("preview: %v %v", d, err)
		}
		return d.ID
	}
	id := stage()
	other := authorization.WithScopeFilter(ctx, authorization.ScopeFilter{SubjectID: "bob"})
	if err := service.CheckBundleDraft(ctx, "", id, "main"); err != nil {
		t.Fatal(err)
	}
	if service.CheckBundleDraft(ctx, "", id, "missing") == nil || service.CheckBundleDraft(other, "", id, "main") == nil || service.CheckBundleDraft(ctx, "wrong", id, "main") == nil {
		t.Fatal("invalid draft probe succeeded")
	}
	if _, _, err = service.ClaimBundle(other, "", id); err == nil {
		t.Fatal("cross-user access")
	}
	if _, err = service.PreviewBundleDraft(ctx, "", id, "main", "", ""); err != nil {
		t.Fatal(err)
	}
	_, finish, err := service.ClaimBundle(ctx, "", id)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = service.ClaimBundle(ctx, "", id); err == nil {
		t.Fatal("duplicate claim")
	}
	finish(false)
	_, finish, err = service.ClaimBundle(ctx, "", id)
	if err != nil {
		t.Fatal(err)
	}
	finish(true)
	if _, _, err = service.ClaimBundle(ctx, "", id); err == nil {
		t.Fatal("reused draft")
	}
	id = stage()
	if err = service.DiscardBundle(ctx, "", id); err != nil {
		t.Fatal(err)
	}
	if _, _, err = service.ClaimBundle(ctx, "", id); err == nil {
		t.Fatal("cancelled draft")
	}
	id = stage()
	if _, err = pool.Exec(ctx, "UPDATE repository_bundle_drafts SET expires_at=now() WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	if _, _, err = service.ClaimBundle(ctx, "", id); err == nil {
		t.Fatal("expired draft")
	}
	if err = service.CleanExpiredDrafts(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM repository_bundle_drafts WHERE id=$1", id).Scan(&count); err != nil || count != 0 {
		t.Fatal("expired draft retained", err)
	}
}
