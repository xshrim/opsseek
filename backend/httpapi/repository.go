package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"io"
	"net/http"
	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	repositorysvc "opsseek/backend/repository"
	"opsseek/backend/resource"
	repositorytool "opsseek/backend/tool/repository"
	"strings"
	"time"
)

type repositoryBundleService interface {
	UploadBundle(ctx context.Context, id string, r io.Reader) (repositorysvc.UploadResult, error)
	Preview(ctx context.Context, id string) (repositorysvc.PreviewResult, error)
	PreviewRevision(ctx context.Context, id, branch, commitID, directory string) (repositorysvc.PreviewResult, error)
	PreviewDraft(ctx context.Context, form, url, branch, commitID, username, password, directory string) (repositorysvc.PreviewResult, error)
	Revisions(ctx context.Context, id string) ([]repositorytool.BranchRevisions, error)
	RevisionsDraft(ctx context.Context, form, url, username, password string) ([]repositorytool.BranchRevisions, error)
}

type repositoryBundleUploadLocker interface {
	LockBundleUpload(context.Context, string) (func(), error)
}

type repositoryBundleProgressService interface {
	UploadBundleWithProgress(context.Context, string, io.Reader, repositorysvc.BundleUploadProgress) (repositorysvc.UploadResult, error)
}

type repositoryBundleResourceService interface {
	Create(context.Context, resource.CreateInput) (resource.Resource, error)
	Delete(context.Context, string) error
}

type repositoryPreviewRequest struct {
	Form      string `json:"form"`
	URL       string `json:"url"`
	Branch    string `json:"branch"`
	CommitID  string `json:"commit_id"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	Directory string `json:"directory"`
}

type repositoryBundleUploadEvent struct {
	Phase  repositorysvc.BundleUploadPhase `json:"phase,omitempty"`
	Result any                             `json:"result,omitempty"`
	Error  *errorDetail                    `json:"error,omitempty"`
}

type repositoryBundleUploadStream struct {
	writer     http.ResponseWriter
	request    *http.Request
	started    bool
	statusCode int
}

func wantsBundleUploadStream(request *http.Request, service repositoryBundleService) bool {
	_, supportsProgress := service.(repositoryBundleProgressService)
	return supportsProgress && strings.Contains(request.Header.Get("Accept"), "application/x-ndjson")
}

func (s *repositoryBundleUploadStream) write(event repositoryBundleUploadEvent) {
	if !s.started {
		s.writer.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		s.writer.Header().Set("Cache-Control", "no-cache")
		s.writer.Header().Set("X-Accel-Buffering", "no")
		s.writer.WriteHeader(s.statusCode)
		s.started = true
	}
	_ = json.NewEncoder(s.writer).Encode(event)
	_ = http.NewResponseController(s.writer).Flush()
}

func (s *repositoryBundleUploadStream) fail(code string, err error) {
	message := publicErrorMessage(fmt.Sprint(err))
	if message == "" {
		message = "Bundle upload failed"
	}
	s.write(repositoryBundleUploadEvent{Error: &errorDetail{
		Code:      errorMessageCodes[code],
		Type:      code,
		Message:   message,
		RequestID: middleware.GetReqID(s.request.Context()),
	}})
}

func uploadBundleResponse(
	w http.ResponseWriter,
	r *http.Request,
	service repositoryBundleService,
	id string,
	bundle io.Reader,
	result func(repositorysvc.UploadResult) any,
) (repositorysvc.UploadResult, error, *repositoryBundleUploadStream) {
	progressService, stream := service.(repositoryBundleProgressService)
	if !stream || !wantsBundleUploadStream(r, service) {
		out, err := service.UploadBundle(r.Context(), id, bundle)
		return out, err, nil
	}
	writer := &repositoryBundleUploadStream{writer: w, request: r, statusCode: http.StatusCreated}
	out, err := progressService.UploadBundleWithProgress(r.Context(), id, bundle, func(phase repositorysvc.BundleUploadPhase) {
		writer.write(repositoryBundleUploadEvent{Phase: phase})
	})
	if err != nil {
		return repositorysvc.UploadResult{}, err, writer
	}
	writer.write(repositoryBundleUploadEvent{Result: result(out)})
	return out, nil, writer
}

func registerRepositoryRoutes(router chi.Router, service repositoryBundleService, resources repositoryBundleResourceService, auditor audit.Logger, require func(authorization.Permission) func(http.Handler) http.Handler, maxBundleBytes int64) {
	if service == nil {
		return
	}
	if maxBundleBytes <= 0 {
		maxBundleBytes = 512 << 20
	}
	h := func(w http.ResponseWriter, r *http.Request) {
		if locker, ok := service.(repositoryBundleUploadLocker); ok {
			release, err := locker.LockBundleUpload(r.Context(), chi.URLParam(r, "resourceID"))
			if errors.Is(err, repositorysvc.ErrBundleUploadInProgress) {
				writeError(w, r, http.StatusConflict, "bundle_upload_in_progress", "Another upload for this repository is already in progress")
				return
			}
			if err != nil {
				writeInternalError(w, r, "lock repository bundle upload", err)
				return
			}
			defer release()
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBundleBytes+repositoryBundleMultipartOverhead)
		reader, err := r.MultipartReader()
		if err != nil {
			writeError(w, r, 400, "invalid_upload", "请使用 multipart 上传 Bundle 文件")
			return
		}
		var bundle io.ReadCloser
		var finish func(bool)
		saved := false
		defer func() {
			if finish != nil {
				finish(saved)
			}
		}()
		for {
			part, partErr := reader.NextPart()
			if errors.Is(partErr, io.EOF) {
				break
			}
			if partErr != nil {
				writeError(w, r, 400, "invalid_upload", partErr.Error())
				return
			}
			if part.FormName() == "draft_id" {
				bundle, finish, err = claimDraft(r, service, part)
				if err != nil {
					writeError(w, r, 400, "invalid_draft", err.Error())
					return
				}
				break
			}
			if part.FormName() == "bundle" && part.FileName() != "" {
				bundle = part
				break
			}
			_ = part.Close()
		}
		if bundle == nil {
			writeError(w, r, 400, "bundle_required", "bundle must not be empty")
			return
		}
		defer bundle.Close()
		out, err, stream := uploadBundleResponse(w, r, service, chi.URLParam(r, "resourceID"), bundle, func(out repositorysvc.UploadResult) any {
			return out
		})
		saved = err == nil
		if stream != nil {
			if err != nil {
				stream.fail("bundle_upload_failed", err)
			}
			return
		}
		if err != nil {
			writeError(w, r, 400, "bundle_upload_failed", fmt.Sprint(err))
			return
		}
		writeJSON(w, 201, out)
	}
	recordCreation := func(r *http.Request, created resource.Resource) {
		if auditor != nil {
			user := currentUser(r)
			_ = auditor.Record(r.Context(), audit.Event{ActorUserID: user.ID, Action: "resource.create", TargetType: "resource", TargetID: created.ID, ScopeID: created.ScopeID, Result: "success", RequestID: middleware.GetReqID(r.Context()), ClientIP: requestClientIP(r)})
		}
	}
	createAndUpload := func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBundleBytes+repositoryBundleMultipartOverhead)
		reader, err := r.MultipartReader()
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_upload", "请使用 multipart 上传 Bundle 文件")
			return
		}
		var body createResourceRequest
		var hasResource bool
		var draftID string
		var bundle io.ReadCloser
		var finish func(bool)
		saved := false
		defer func() {
			if finish != nil {
				finish(saved)
			}
		}()
		for {
			part, partErr := reader.NextPart()
			if errors.Is(partErr, io.EOF) {
				break
			}
			if partErr != nil {
				writeError(w, r, http.StatusBadRequest, "invalid_upload", partErr.Error())
				return
			}
			switch {
			case part.FormName() == "resource":
				if hasResource {
					_ = part.Close()
					writeError(w, r, http.StatusBadRequest, "invalid_upload", "resource must be provided once")
					return
				}
				data, readErr := io.ReadAll(io.LimitReader(part, 64<<10+1))
				_ = part.Close()
				if readErr != nil || len(data) > 64<<10 || json.Unmarshal(data, &body) != nil {
					writeError(w, r, http.StatusBadRequest, "invalid_upload", "resource must be valid JSON smaller than 64 KiB")
					return
				}
				hasResource = true
			case part.FormName() == "draft_id" && hasResource:
				id, readErr := io.ReadAll(io.LimitReader(part, 64))
				if readErr != nil || len(id) == 0 {
					writeError(w, r, 400, "invalid_draft", repositorysvc.ErrDraft.Error())
					return
				}
				draftID = string(id)
			case part.FormName() == "bundle" && part.FileName() != "":
				if !hasResource {
					_ = part.Close()
					writeError(w, r, http.StatusBadRequest, "invalid_upload", "resource must precede bundle")
					return
				}
				bundle = part
				break
			default:
				_ = part.Close()
			}
			if bundle != nil || draftID != "" {
				break
			}
		}
		if body.Kind != "Repository" || !strings.EqualFold(body.Form, "Bundle") {
			writeError(w, r, http.StatusBadRequest, "invalid_upload", "resource must be a Bundle Repository")
			return
		}
		if draftID != "" {
			if publisher, ok := service.(bundleDraftPublisher); ok {
				created, out, publishErr := publisher.CreateFromDraft(r.Context(), draftID, resourceCreateInput(body))
				if publishErr == nil {
					recordCreation(r, created)
					result := bundleCreateResult{describeResource(created), out}
					w.Header().Set("Location", r.URL.Path+"/"+created.ID)
					if wantsBundleUploadStream(r, service) {
						writer := repositoryBundleUploadStream{writer: w, request: r, statusCode: http.StatusCreated}
						writer.write(repositoryBundleUploadEvent{Result: result})
					} else {
						writeJSON(w, http.StatusCreated, result)
					}
					return
				}
				if !errors.Is(publishErr, repositorysvc.ErrImportRequired) {
					if errors.Is(publishErr, repositorysvc.ErrDraft) {
						writeError(w, r, 400, "invalid_draft", publishErr.Error())
					} else {
						writeResourceError(w, r, publishErr)
					}
					return
				}
			}
			drafts, ok := service.(bundleDraftService)
			if !ok {
				writeError(w, r, 400, "invalid_draft", repositorysvc.ErrDraft.Error())
				return
			}
			bundle, finish, err = drafts.ClaimBundle(r.Context(), "", draftID)
			if err != nil {
				writeError(w, r, 400, "invalid_draft", err.Error())
				return
			}
		}
		if bundle == nil {
			writeError(w, r, http.StatusBadRequest, "bundle_required", "bundle must not be empty")
			return
		}
		defer bundle.Close()
		created, err := resources.Create(r.Context(), resourceCreateInput(body))
		if err != nil {
			writeResourceError(w, r, err)
			return
		}
		response := func(out repositorysvc.UploadResult) any {
			return bundleCreateResult{Resource: describeResource(created), Upload: out}
		}
		out, err, stream := uploadBundleResponse(w, r, service, created.ID, bundle, response)
		saved = err == nil
		if stream != nil {
			if err != nil {
				rollbackCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				rollbackErr := resources.Delete(rollbackCtx, created.ID)
				cancel()
				if rollbackErr != nil {
					stream.fail("internal_error", fmt.Errorf("upload: %w; rollback: %v", err, rollbackErr))
					return
				}
				stream.fail("bundle_upload_failed", err)
			}
			if err == nil {
				recordCreation(r, created)
			}
			return
		}
		if err != nil {
			rollbackCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			rollbackErr := resources.Delete(rollbackCtx, created.ID)
			cancel()
			if rollbackErr != nil {
				writeInternalError(w, r, "rollback failed Bundle resource", fmt.Errorf("upload: %w; rollback: %v", err, rollbackErr))
				return
			}
			writeError(w, r, http.StatusBadRequest, "bundle_upload_failed", fmt.Sprint(err))
			return
		}
		recordCreation(r, created)
		w.Header().Set("Location", r.URL.Path+"/"+created.ID)
		writeJSON(w, http.StatusCreated, response(out))
	}
	if require == nil {
		require = func(authorization.Permission) func(http.Handler) http.Handler {
			return func(next http.Handler) http.Handler { return next }
		}
	}
	if drafts, ok := service.(bundleDraftService); ok {
		registerBundleDrafts(router.With(require(authorization.ResourceCreate)), "/repository/drafts", drafts, maxBundleBytes)
		registerBundleDrafts(router.With(require(authorization.ResourceUpdate)), "/resources/{resourceID}/drafts", drafts, maxBundleBytes)
	}

	if resources != nil {
		router.With(require(authorization.ResourceCreate)).Post("/repository/bundles", createAndUpload)
	}
	router.With(require(authorization.ResourceCreate)).Post("/repository/revisions", func(w http.ResponseWriter, r *http.Request) {
		var body repositoryPreviewRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
			writeError(w, r, 400, "invalid_repository_preview", err.Error())
			return
		}
		out, err := service.RevisionsDraft(r.Context(), body.Form, body.URL, body.Username, body.Password)
		if err != nil {
			writeError(w, r, 400, "repository_preview_failed", fmt.Sprint(err))
			return
		}
		writeJSON(w, http.StatusOK, out)
	})
	router.With(require(authorization.ResourceCreate)).Post("/repository/preview", func(w http.ResponseWriter, r *http.Request) {
		var body repositoryPreviewRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
			writeError(w, r, 400, "invalid_repository_preview", err.Error())
			return
		}
		out, err := service.PreviewDraft(r.Context(), body.Form, body.URL, body.Branch, body.CommitID, body.Username, body.Password, body.Directory)
		if err != nil {
			writeError(w, r, 400, "repository_preview_failed", fmt.Sprint(err))
			return
		}
		writeJSON(w, http.StatusOK, out)
	})
	router.With(require(authorization.ResourceUpdate)).Post("/resources/{resourceID}/bundle", h)
	router.With(require(authorization.ResourceRead)).Get("/resources/{resourceID}/repository/tree", func(w http.ResponseWriter, r *http.Request) {
		out, err := service.PreviewRevision(r.Context(), chi.URLParam(r, "resourceID"), r.URL.Query().Get("branch"), r.URL.Query().Get("commit_id"), r.URL.Query().Get("directory"))
		if err != nil {
			writeError(w, r, 400, "repository_preview_failed", fmt.Sprint(err))
			return
		}
		writeJSON(w, http.StatusOK, out)
	})
	router.With(require(authorization.ResourceRead)).Get("/resources/{resourceID}/repository/revisions", func(w http.ResponseWriter, r *http.Request) {
		out, err := service.Revisions(r.Context(), chi.URLParam(r, "resourceID"))
		if err != nil {
			writeError(w, r, 400, "repository_preview_failed", fmt.Sprint(err))
			return
		}
		writeJSON(w, http.StatusOK, out)
	})
}

type bundleDraftPublisher interface {
	CreateFromDraft(context.Context, string, resource.CreateInput) (resource.Resource, repositorysvc.UploadResult, error)
}

type bundleCreateResult struct {
	Resource resourceResponse           `json:"resource"`
	Upload   repositorysvc.UploadResult `json:"upload"`
}

type bundleDraftService interface {
	StageBundle(context.Context, string, io.Reader) (repositorysvc.BundleDraft, error)
	PreviewBundleDraft(context.Context, string, string, string, string, string) (repositorysvc.PreviewResult, error)
	ClaimBundle(context.Context, string, string) (io.ReadCloser, func(bool), error)
	DiscardBundle(context.Context, string, string) error
}

func claimDraft(r *http.Request, service repositoryBundleService, part io.Reader) (io.ReadCloser, func(bool), error) {
	drafts, ok := service.(bundleDraftService)
	if !ok {
		return nil, nil, errors.New("bundle drafts unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(part, 64))
	if err != nil {
		return nil, nil, err
	}
	return drafts.ClaimBundle(r.Context(), chi.URLParam(r, "resourceID"), string(data))
}
func registerBundleDrafts(router chi.Router, path string, drafts bundleDraftService, maxBytes int64) {
	router.Post(path+"/bundle", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes+repositoryBundleMultipartOverhead)
		reader, err := r.MultipartReader()
		if err != nil {
			writeError(w, r, 400, "invalid_upload", "multipart upload required")
			return
		}
		part, err := reader.NextPart()
		if err != nil || part.FormName() != "bundle" || part.FileName() == "" {
			writeError(w, r, 400, "invalid_upload", "bundle required")
			return
		}
		defer part.Close()
		draft, err := drafts.StageBundle(r.Context(), chi.URLParam(r, "resourceID"), part)
		if err != nil {
			writeError(w, r, 400, "invalid_bundle", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, draft)
	})
	router.Get(path+"/{draftID}", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		preview, err := drafts.PreviewBundleDraft(r.Context(), chi.URLParam(r, "resourceID"), chi.URLParam(r, "draftID"), q.Get("branch"), q.Get("commit_id"), q.Get("directory"))
		if err != nil {
			writeError(w, r, 400, "invalid_draft", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, preview)
	})
	router.Delete(path+"/{draftID}", func(w http.ResponseWriter, r *http.Request) {
		if err := drafts.DiscardBundle(r.Context(), chi.URLParam(r, "resourceID"), chi.URLParam(r, "draftID")); err != nil {
			writeError(w, r, 400, "invalid_draft", "cannot discard draft")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
