package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/health"
	"opsseek/backend/identity"
	"opsseek/backend/skill"
)

type packageAPIStub struct {
	skillService
	previews int
	readErr  error
}

type draftVersionAPIStub struct {
	skillService
	updated skill.VersionPatch
}

type patchSkillAPIStub struct {
	skillService
	patch skill.SkillPatch
}

type publishSkillAPIStub struct {
	skillService
	actorID, skillID, versionID, note string
}

func (s *publishSkillAPIStub) Publish(_ context.Context, actorID, skillID, versionID, note string) (skill.Version, error) {
	s.actorID, s.skillID, s.versionID, s.note = actorID, skillID, versionID, note
	return skill.Version{ID: versionID, SkillID: skillID, Status: "published"}, nil
}

func TestPublishSkillRecordsAuthenticatedPublisher(t *testing.T) {
	stub := &publishSkillAPIStub{}
	router := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), health.NewService("test", time.Second, nil), testBuild, Options{
		BasePath: "/", Identity: &stubIdentityService{user: identity.User{ID: handlerTestUUID, Status: identity.StatusActive}},
		Authorization: &stubAuthorizationService{filter: authorization.ScopeFilter{ScopeIDs: []string{"scope"}}}, Skills: stub,
	}, nil, nil)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/skills/skill/versions/version/publish", strings.NewReader(`{"release_note":"更新巡检规则"}`))
	request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.actorID != handlerTestUUID || stub.skillID != "skill" || stub.versionID != "version" || stub.note != "更新巡检规则" {
		t.Fatalf("status=%d publisher=%+v response=%s", response.Code, stub, response.Body)
	}
}

func (s *patchSkillAPIStub) Update(_ context.Context, id string, patch skill.SkillPatch) (skill.Skill, error) {
	s.patch = patch
	return skill.Skill{ID: id, ScopeID: "scope", Name: "demo-skill", Status: *patch.Status}, nil
}

func (s *draftVersionAPIStub) UpdateVersion(_ context.Context, _ string, input skill.VersionPatch) (skill.Version, error) {
	s.updated = input
	return skill.Version{ID: input.VersionID, SkillID: input.SkillID, Status: "draft"}, nil
}

func TestSkillImportRoutesRequireManagePermission(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		filter := authorization.ScopeFilter{}
		if allowed {
			filter.ScopeIDs = []string{"scope"}
		}
		stub := &packageAPIStub{}
		router := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), health.NewService("test", time.Second, nil), testBuild, Options{
			BasePath: "/", Identity: &stubIdentityService{user: identity.User{ID: handlerTestUUID, Status: identity.StatusActive}}, Authorization: &stubAuthorizationService{filter: filter}, Skills: stub,
		}, nil, nil)
		r := skillUploadRequest(t, []byte("---\nname: demo\ndescription: Test\n---\nInspect evidence."), "")
		r.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		want := 403
		if allowed {
			want = 200
		}
		if w.Code != want {
			t.Fatalf("allowed=%v status=%d body=%s", allowed, w.Code, w.Body)
		}
		if !allowed && stub.previews != 0 {
			t.Fatal("called service without management permission")
		}
	}
}

func (s *packageAPIStub) Preview(_ context.Context, input skill.ImportInput) ([]skill.Package, error) {
	s.previews++
	return skill.ParsePackages(input.Filename, input.Content)
}
func (s *packageAPIStub) ReadFile(context.Context, string, string) (skill.PackageFile, error) {
	return skill.PackageFile{Path: "unsafe.html", Content: []byte("<script>alert(1)</script>")}, s.readErr
}

func skillUploadRequest(t *testing.T, content []byte, selections string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	f, err := w.CreateFormFile("file", "SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write(content); err != nil {
		t.Fatal(err)
	}
	if selections != "" {
		if err = w.WriteField("selections", selections); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/skills/import/preview?scope_id=scope", &body)
	r.Header.Set("Content-Type", w.FormDataContentType())
	return r.WithContext(authorization.WithScopeFilter(r.Context(), authorization.ScopeFilter{ScopeIDs: []string{"scope"}}))
}

func TestSkillUploadValidation(t *testing.T) {
	for _, tc := range []struct {
		name, selection string
		content         []byte
		status          int
	}{
		{"valid", "", []byte("---\nname: demo\ndescription: Test\n---\nInspect evidence."), 200},
		{"broken document reported per candidate", "", []byte("invalid"), 200},
		{"invalid selections", "not-json", []byte("content"), 400},
		{"empty file", "", nil, 400},
		{"too large", "", make([]byte, skill.MaxImportBytes+1), 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := &packageAPIStub{}
			handler := requestBodyLimit(maxRequestBodyBytes, 0)(http.HandlerFunc(aiHandler{skills: stub}.previewSkillImport))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, skillUploadRequest(t, tc.content, tc.selection))
			if response.Code != tc.status {
				t.Fatalf("status %d: %s", response.Code, response.Body)
			}
		})
	}
}

func TestExtractSkillImportReturnsPackageFiles(t *testing.T) {
	stub := &packageAPIStub{}
	w := httptest.NewRecorder()
	aiHandler{skills: stub}.extractSkillImport(w, skillUploadRequest(t, []byte("---\nname: demo\ndescription: Test\n---\nInspect evidence."), ""))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var response struct {
		Item extractedSkillPackage `json:"item"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Item.Files) != 1 || response.Item.Files[0].Path != "SKILL.md" || !bytes.Contains(response.Item.Files[0].Content, []byte("name: demo")) {
		t.Fatalf("unexpected extracted package: %#v", response.Item)
	}
}

type unreadableBody struct{ t *testing.T }

func (b unreadableBody) Read([]byte) (int, error) {
	b.t.Fatal("read unauthorized upload")
	return 0, io.EOF
}
func (unreadableBody) Close() error { return nil }

func TestSkillUploadDeniesBeforeReading(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/skills/import/preview?scope_id=other", nil)
	r.Body = unreadableBody{t}
	r = r.WithContext(authorization.WithScopeFilter(r.Context(), authorization.ScopeFilter{ScopeIDs: []string{"scope"}}))
	w := httptest.NewRecorder()
	aiHandler{skills: &packageAPIStub{}}.previewSkillImport(w, r)
	if w.Code != 403 {
		t.Fatalf("status %d", w.Code)
	}
}

func TestSkillUploadBypassesOnlyOrdinaryBodyLimit(t *testing.T) {
	r := skillUploadRequest(t, []byte(strings.Repeat("x", 3<<20)), "")
	w := httptest.NewRecorder()
	h := requestBodyLimit(maxRequestBodyBytes, 0)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		input, ok := readSkillUpload(w, r)
		if ok && len(input.Content) != 3<<20 {
			t.Fatal("truncated upload")
		}
	}))
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
}

func TestSkillFilesAreDownloadsNotExecutableHTML(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
	}{{nil, 200}, {skill.ErrNotFound, 404}, {authorization.ErrForbidden, 403}} {
		router := chi.NewRouter()
		router.Get("/skill-versions/{versionID}/file", aiHandler{skills: &packageAPIStub{readErr: tc.err}}.readSkillFile)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/skill-versions/id/file?path=unsafe.html", nil))
		if w.Code != tc.status {
			t.Fatalf("status %d: %s", w.Code, w.Body)
		}
		if tc.status == 200 && (w.Header().Get("Content-Type") != "application/octet-stream" || w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment")) {
			t.Fatalf("unsafe headers: %+v", w.Header())
		}
	}
}

func TestUpdateDraftSkillVersionPassesFilesAndMetadata(t *testing.T) {
	stub := &draftVersionAPIStub{}
	body, err := json.Marshal(createSkillVersionRequest{SourceVersionID: "source", ReleaseNote: "补充边界", Files: []skill.FileInput{{Path: "SKILL.md", Content: []byte("---\nname: demo\ndescription: Test\n---\nBody")}}})
	if err != nil {
		t.Fatal(err)
	}
	route := chi.NewRouteContext()
	route.URLParams.Add("skillID", "skill")
	route.URLParams.Add("versionID", "version")
	request := httptest.NewRequest(http.MethodPatch, "/skills/skill/versions/version", bytes.NewReader(body)).WithContext(context.WithValue(context.Background(), chi.RouteCtxKey, route))
	response := httptest.NewRecorder()
	aiHandler{skills: stub}.updateVersion(response, request)
	if response.Code != http.StatusOK || stub.updated.SkillID != "skill" || stub.updated.VersionID != "version" || stub.updated.SourceVersionID != "source" || *stub.updated.ReleaseNote != "补充边界" || len(stub.updated.Files) != 1 {
		t.Fatalf("status=%d updated=%#v body=%s", response.Code, stub.updated, response.Body)
	}
}

func TestUpdateSkillPassesPlatformMetadata(t *testing.T) {
	stub := &patchSkillAPIStub{}
	body := bytes.NewBufferString(`{"status":"active"}`)
	route := chi.NewRouteContext()
	route.URLParams.Add("skillID", "skill")
	request := httptest.NewRequest(http.MethodPatch, "/skills/skill", body).WithContext(context.WithValue(context.Background(), chi.RouteCtxKey, route))
	response := httptest.NewRecorder()
	aiHandler{skills: stub}.updateSkill(response, request)
	if response.Code != http.StatusOK || stub.patch.Status == nil || *stub.patch.Status != "active" {
		t.Fatalf("status=%d patch=%#v body=%s", response.Code, stub.patch, response.Body)
	}
}
