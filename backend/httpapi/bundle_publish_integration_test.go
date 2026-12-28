//go:build integration

package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/internal/testdb"
	"opsseek/backend/repository"
	"opsseek/backend/resource"
	repositorytool "opsseek/backend/tool/repository"
)

func TestBundlePublishTiming(t *testing.T) {
	path := os.Getenv("OPSK_TEST_BUNDLE")
	if path == "" {
		root := t.TempDir()
		path = filepath.Join(root, "test.bundle")
		for _, args := range [][]string{{"init", "-b", "main"}, {"-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "--allow-empty", "-m", "initial"}, {"bundle", "create", path, "main"}} {
			cmd := exec.Command("git", args...)
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git: %v %s", err, out)
			}
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pool := testdb.Pool(t)
	var scope, user string
	if err = pool.QueryRow(t.Context(), "SELECT id FROM scopes WHERE scope_type='platform'").Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(t.Context(), "INSERT INTO users(id,name,password_hash) VALUES(gen_random_uuid()::text,'tester','unused') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	ctx := authorization.WithResourceFilter(t.Context(), authorization.ResourceFilter{SubjectID: user, ScopeIDs: []string{scope}})
	resources := resource.NewService(resource.NewStore(pool), nil)
	cache := repositorytool.NewBundleCache(t.TempDir(), 1<<30)
	svc := repository.NewServiceWithStorage(repository.StorageConfig{Postgres: pool, Cache: cache}, 512<<20, resources)
	router := chi.NewRouter()
	registerRepositoryRoutes(router, svc, resources, nil, nil, 512<<20)
	draft, err := svc.StageBundle(ctx, "", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err = w.WriteField("resource", fmt.Sprintf(`{"scope_id":%q,"kind":"Repository","form":"Bundle","name":"bench","config":{}}`, scope)); err != nil {
		t.Fatal(err)
	}
	if err = w.WriteField("draft_id", draft.ID); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(ctx, "POST", "/repository/bundles", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp := httptest.NewRecorder()
	start := time.Now()
	router.ServeHTTP(resp, req)
	t.Logf("%d bytes, create: %s", len(data), time.Since(start))
	if resp.Code != 201 {
		t.Fatal(resp.Code, resp.Body.String())
	}
	var result bundleCreateResult
	if err = json.Unmarshal(resp.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	u := result.Upload
	if u.ResourceID == "" || u.ResourceID != u.Preview.ResourceID || u.CommitID != draft.Preview.CommitID || u.DefaultBranch != draft.Preview.DefaultBranch || len(u.Branches) == 0 {
		t.Fatalf("unexpected upload: %+v", u)
	}
	var stored []byte
	var updated time.Time
	if err = pool.QueryRow(ctx, "SELECT bundle, updated_at FROM repository_bundles WHERE resource_id=$1", u.ResourceID).Scan(&stored, &updated); err != nil || !bytes.Equal(stored, data) {
		t.Fatal("original bundle not preserved", err)
	}
	_, release, ok := cache.Open("postgres\x00"+u.ResourceID, updated.UTC().Format(time.RFC3339Nano))
	release()
	if !ok {
		t.Fatal("draft cache not promoted")
	}
	cold := repository.NewServiceWithStorage(repository.StorageConfig{Postgres: pool}, 512<<20, resources)
	preview, err := cold.Preview(ctx, u.ResourceID)
	if err != nil || preview.CommitID != u.CommitID {
		t.Fatal("cold read", err, preview.CommitID)
	}
	if os.Getenv("OPSK_TEST_BUNDLE") != "" {
		return
	}
	deltaPath := filepath.Join(filepath.Dir(path), "delta.bundle")
	for _, args := range [][]string{{"-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "--allow-empty", "-m", "next"}, {"bundle", "create", deltaPath, u.CommitID + "..main"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = filepath.Dir(path)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git: %v %s", err, out)
		}
	}
	delta, err := os.ReadFile(deltaPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.StageBundle(ctx, "", bytes.NewReader(delta)); err == nil {
		t.Fatal("accepted incremental draft without base")
	}
	merged, err := svc.UploadBundle(ctx, u.ResourceID, bytes.NewReader(delta))
	if err != nil || merged.CommitID == u.CommitID {
		t.Fatal("incremental update", err)
	}
	if _, err = svc.PreviewRevision(ctx, u.ResourceID, "main", merged.CommitID, ""); err != nil {
		t.Fatal("read merged commit", err)
	}
	input := resource.CreateInput{ScopeID: scope, Kind: "Repository", Form: "Bundle", Name: "retry"}
	next, err := svc.StageBundle(ctx, "", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	other := authorization.WithScopeFilter(ctx, authorization.ScopeFilter{SubjectID: "other", ScopeIDs: []string{scope}})
	if _, _, err = svc.CreateFromDraft(other, next.ID, input); !errors.Is(err, repository.ErrDraft) {
		t.Fatal("other owner", err)
	}
	if _, _, err = svc.CreateFromDraft(ctx, "not-a-uuid", input); !errors.Is(err, repository.ErrDraft) {
		t.Fatal("invalid id", err)
	}
	if _, err = pool.Exec(ctx, "ALTER TABLE repository_bundles ADD CONSTRAINT fail_publish CHECK (false) NOT VALID"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = svc.CreateFromDraft(ctx, next.ID, input); err == nil {
		t.Fatal("expected insert failure")
	}
	if _, err = pool.Exec(ctx, "ALTER TABLE repository_bundles DROP CONSTRAINT fail_publish"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM resources WHERE name='retry'").Scan(&count); err != nil || count != 0 {
		t.Fatal("partial create", count, err)
	}
	var wg sync.WaitGroup
	var outcomes [2]error
	for i := range outcomes {
		wg.Go(func() {
			attempt := input
			attempt.Name = fmt.Sprintf("retry%d", i)
			_, _, outcomes[i] = cold.CreateFromDraft(ctx, next.ID, attempt)
		})
	}
	wg.Wait()
	if outcomes[0] != nil {
		outcomes[0], outcomes[1] = outcomes[1], outcomes[0]
	}
	if outcomes[0] != nil || !errors.Is(outcomes[1], repository.ErrDraft) {
		t.Fatalf("concurrent retry: %v", outcomes)
	}
	for _, tc := range []struct {
		set  string
		want error
	}{
		{"claimed=true", repository.ErrDraft},
		{"expires_at=now()", repository.ErrDraft},
		{"resource_id='other'", repository.ErrDraft},
		{"validated_preview=NULL", repository.ErrImportRequired},
	} {
		d, err := svc.StageBundle(ctx, "", bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, "UPDATE repository_bundle_drafts SET "+tc.set+" WHERE id=$1", d.ID); err != nil {
			t.Fatal(err)
		}
		if _, _, err = svc.CreateFromDraft(ctx, d.ID, input); !errors.Is(err, tc.want) {
			t.Fatalf("%s: %v", tc.set, err)
		}
	}
}
