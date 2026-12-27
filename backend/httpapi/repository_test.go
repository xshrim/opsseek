package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	repositorysvc "opsseek/backend/repository"
	"opsseek/backend/resource"
	repositorytool "opsseek/backend/tool/repository"
)

type repositoryUploadStub struct {
	lockErr      error
	uploadErr    error
	uploadResult repositorysvc.UploadResult
	uploadCalled bool
	bundle       []byte
	phases       []repositorysvc.BundleUploadPhase
}

func (s *repositoryUploadStub) LockBundleUpload(context.Context, string) (func(), error) {
	return func() {}, s.lockErr
}

func (s *repositoryUploadStub) UploadBundle(_ context.Context, _ string, reader io.Reader) (repositorysvc.UploadResult, error) {
	s.uploadCalled = true
	s.bundle, _ = io.ReadAll(reader)
	return s.uploadResult, s.uploadErr
}

func (s *repositoryUploadStub) UploadBundleWithProgress(_ context.Context, _ string, reader io.Reader, progress repositorysvc.BundleUploadProgress) (repositorysvc.UploadResult, error) {
	for _, phase := range s.phases {
		progress(phase)
	}
	return s.UploadBundle(context.Background(), "", reader)
}

type repositoryBundleResourceStub struct {
	created resource.CreateInput
	item    resource.Resource
	deleted []string
}

func (s *repositoryBundleResourceStub) Create(_ context.Context, input resource.CreateInput) (resource.Resource, error) {
	s.created = input
	if s.item.ID == "" {
		s.item = resource.Resource{ID: "new-repository-id", ScopeID: input.ScopeID, Kind: input.Kind, Form: input.Form, Name: input.Name, Labels: input.Labels, Config: input.Config}
	}
	return s.item, nil
}

func (s *repositoryBundleResourceStub) Delete(_ context.Context, id string) error {
	s.deleted = append(s.deleted, id)
	return nil
}

func (*repositoryUploadStub) Preview(context.Context, string) (repositorysvc.PreviewResult, error) {
	return repositorysvc.PreviewResult{}, nil
}

func (*repositoryUploadStub) PreviewRevision(context.Context, string, string, string, string) (repositorysvc.PreviewResult, error) {
	return repositorysvc.PreviewResult{}, nil
}

func (*repositoryUploadStub) PreviewDraft(context.Context, string, string, string, string, string, string, string) (repositorysvc.PreviewResult, error) {
	return repositorysvc.PreviewResult{}, nil
}

func (*repositoryUploadStub) Revisions(context.Context, string) ([]repositorytool.BranchRevisions, error) {
	return nil, nil
}

func (*repositoryUploadStub) RevisionsDraft(context.Context, string, string, string, string) ([]repositorytool.BranchRevisions, error) {
	return nil, nil
}

func TestBundleUploadRejectsConcurrentUploadBeforeReadingMultipart(t *testing.T) {
	service := &repositoryUploadStub{lockErr: repositorysvc.ErrBundleUploadInProgress}
	router := chi.NewRouter()
	registerRepositoryRoutes(router, service, nil, nil, nil, 1<<20)
	request := httptest.NewRequest(http.MethodPost, "/resources/repository-id/bundle", nil)
	request.Header.Set("Content-Type", "multipart/form-data; boundary=missing")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusConflict {
		t.Fatalf("POST bundle response = %d, want %d", response.Code, http.StatusConflict)
	}
	if service.uploadCalled {
		t.Fatal("concurrent upload reached UploadBundle")
	}
	if !errors.Is(service.lockErr, repositorysvc.ErrBundleUploadInProgress) || !strings.Contains(response.Body.String(), "bundle_upload_in_progress") {
		t.Fatalf("concurrent upload response = %s", response.Body.String())
	}
}

func TestBundleUploadStreamsMultipartBody(t *testing.T) {
	service := &repositoryUploadStub{}
	router := chi.NewRouter()
	registerRepositoryRoutes(router, service, nil, nil, nil, 1<<20)

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("bundle", "repository.bundle")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("bundle-body")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/resources/repository-id/bundle", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("POST bundle response = %d, want %d: %s", response.Code, http.StatusCreated, response.Body.String())
	}
	if !service.uploadCalled || string(service.bundle) != "bundle-body" {
		t.Fatalf("streamed bundle = %q, called = %t", service.bundle, service.uploadCalled)
	}
}

func TestBundleUploadStreamsProcessingPhases(t *testing.T) {
	service := &repositoryUploadStub{
		uploadResult: repositorysvc.UploadResult{ResourceID: "repository-id", CommitID: "commit"},
		phases: []repositorysvc.BundleUploadPhase{
			repositorysvc.BundleUploadPhaseValidating,
			repositorysvc.BundleUploadPhaseMerging,
			repositorysvc.BundleUploadPhasePreviewing,
		},
	}
	router := chi.NewRouter()
	registerRepositoryRoutes(router, service, nil, nil, nil, 1<<20)

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("bundle", "repository.bundle")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("bundle-body")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/resources/repository-id/bundle", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Accept", "application/x-ndjson")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("POST bundle response = %d, want %d: %s", response.Code, http.StatusCreated, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); !strings.Contains(got, "application/x-ndjson") {
		t.Fatalf("Content-Type = %q", got)
	}
	var events []struct {
		Phase  string                      `json:"phase"`
		Result *repositorysvc.UploadResult `json:"result"`
	}
	for _, line := range strings.Split(strings.TrimSpace(response.Body.String()), "\n") {
		var event struct {
			Phase  string                      `json:"phase"`
			Result *repositorysvc.UploadResult `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("decode event %q: %v", line, err)
		}
		events = append(events, event)
	}
	if len(events) != 4 || events[0].Phase != "validating" || events[1].Phase != "merging" || events[2].Phase != "previewing" || events[3].Result == nil || events[3].Result.CommitID != "commit" {
		t.Fatalf("stream events = %#v", events)
	}
}

func TestCreateAndUploadBundleCreatesResourceOnlyAfterSuccessfulUpload(t *testing.T) {
	service := &repositoryUploadStub{uploadResult: repositorysvc.UploadResult{ResourceID: "new-repository-id", CommitID: "commit"}}
	resources := &repositoryBundleResourceStub{}
	router := chi.NewRouter()
	registerRepositoryRoutes(router, service, resources, nil, nil, 1<<20)

	request := bundleCreateRequest(t, `{"scope_id":"scope-id","kind":"Repository","form":"Bundle","name":"repository","labels":{},"config":{}}`)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if !strings.Contains(response.Body.String(), `"connection_test":true`) {
		t.Fatalf("connection test unavailable: %s", response.Body.String())
	}
	if response.Code != http.StatusCreated {
		t.Fatalf("POST bundle create response = %d, want %d: %s", response.Code, http.StatusCreated, response.Body.String())
	}
	if !service.uploadCalled || resources.created.Name != "repository" || len(resources.deleted) != 0 {
		t.Fatalf("create/upload = upload %t, resource %#v, deleted %#v", service.uploadCalled, resources.created, resources.deleted)
	}
}

func TestCreateAndUploadBundleRollsBackCreatedResourceOnUploadFailure(t *testing.T) {
	service := &repositoryUploadStub{uploadErr: errors.New("invalid bundle")}
	resources := &repositoryBundleResourceStub{}
	router := chi.NewRouter()
	registerRepositoryRoutes(router, service, resources, nil, nil, 1<<20)

	request := bundleCreateRequest(t, `{"scope_id":"scope-id","kind":"Repository","form":"Bundle","name":"repository","labels":{},"config":{}}`)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("POST bundle create response = %d, want %d: %s", response.Code, http.StatusBadRequest, response.Body.String())
	}
	if !service.uploadCalled || len(resources.deleted) != 1 || resources.deleted[0] != "new-repository-id" {
		t.Fatalf("rollback = upload %t, deleted %#v", service.uploadCalled, resources.deleted)
	}
}

func bundleCreateRequest(t *testing.T, metadata string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("resource", metadata); err != nil {
		t.Fatal(err)
	}
	part, err := writer.CreateFormFile("bundle", "repository.bundle")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("bundle-body")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/repository/bundles", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	return request
}
