package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"io"
	"net/url"
	"opsseek/backend/gitrepo"
	"opsseek/backend/resource"
	repositorytool "opsseek/backend/tool/repository"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func stringConfig(config map[string]any, key string) string {
	value, _ := config[key].(string)
	return strings.TrimSpace(value)
}

type Service struct {
	root      string
	maxBytes  int64
	timeout   time.Duration
	resources interface {
		Get(context.Context, string) (resource.Resource, error)
	}
	mu      sync.Mutex
	storage StorageConfig
}

const bundleUploadLockSeed int64 = 0x4f50534b42554e44

var ErrBundleUploadInProgress = errors.New("bundle upload already in progress")

type BundleUploadPhase string

const (
	BundleUploadPhaseValidating BundleUploadPhase = "validating"
	BundleUploadPhaseMerging    BundleUploadPhase = "merging"
	BundleUploadPhasePreviewing BundleUploadPhase = "previewing"
)

type BundleUploadProgress func(BundleUploadPhase)

type StorageConfig struct {
	Backend, Root, Endpoint, Bucket, Prefix, AccessKey, SecretKey string
	UseSSL                                                        bool
	Postgres                                                      *pgxpool.Pool
	Cache                                                         *repositorytool.BundleCache
	Timeout                                                       time.Duration
}
type UploadResult struct {
	ResourceID     string        `json:"resource_id"`
	StorageKey     string        `json:"storage_key"`
	StorageBackend string        `json:"storage_backend"`
	CommitID       string        `json:"commit_id"`
	DefaultBranch  string        `json:"default_branch"`
	Branches       []string      `json:"branches"`
	ArchivedRefs   []string      `json:"archived_refs,omitempty"`
	Preview        PreviewResult `json:"preview"`
}

type PreviewResult struct {
	ResourceID       string                           `json:"resource_id"`
	DefaultBranch    string                           `json:"default_branch,omitempty"`
	Branches         []repositorytool.BranchRevisions `json:"branches,omitempty"`
	CommitID         string                           `json:"commit_id,omitempty"`
	Entries          []repositorytool.TreeEntry       `json:"entries"`
	EntriesTruncated bool                             `json:"entries_truncated,omitempty"`
}

func uploadPreviewResult(id string, preview repositorytool.Preview) PreviewResult {
	return PreviewResult{
		ResourceID:       id,
		DefaultBranch:    preview.Branch,
		Branches:         preview.Branches,
		CommitID:         preview.CommitID,
		Entries:          preview.Entries,
		EntriesTruncated: preview.EntriesTruncated,
	}
}

func (s *Service) PreviewDraft(ctx context.Context, form, rawURL, branch, commitID, username, password, directory string) (PreviewResult, error) {
	if !strings.EqualFold(strings.TrimSpace(form), "Git") {
		return PreviewResult{}, errors.New("draft preview only supports Git Repository")
	}
	in := repositorytool.ConnectionInput{URL: strings.TrimSpace(rawURL), Branch: strings.TrimSpace(branch), Username: strings.TrimSpace(username), Password: password, TimeoutSeconds: s.timeoutSeconds(), PreviewPath: directory}
	preview, err := repositorytool.PreviewRepository(ctx, in, branch, commitID)
	if err != nil {
		return PreviewResult{}, err
	}
	return PreviewResult{DefaultBranch: preview.Branch, Branches: preview.Branches, CommitID: preview.CommitID, Entries: preview.Entries, EntriesTruncated: preview.EntriesTruncated}, nil
}

func (s *Service) RevisionsDraft(ctx context.Context, form, rawURL, username, password string) ([]repositorytool.BranchRevisions, error) {
	if !strings.EqualFold(strings.TrimSpace(form), "Git") {
		return nil, errors.New("draft revision lookup only supports Git Repository")
	}
	in := repositorytool.ConnectionInput{URL: strings.TrimSpace(rawURL), Username: strings.TrimSpace(username), Password: password, TimeoutSeconds: s.timeoutSeconds()}
	return repositorytool.RepositoryRevisions(ctx, in, 20)
}

func (s *Service) Revisions(ctx context.Context, id string) ([]repositorytool.BranchRevisions, error) {
	item, err := s.resources.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if item.Kind != "Repository" || (!strings.EqualFold(item.Form, "Git") && !strings.EqualFold(item.Form, "Bundle")) {
		return nil, errors.New("resource must be a Git or Bundle Repository")
	}
	in, err := s.repositoryInput(ctx, item)
	if err != nil {
		return nil, err
	}
	return repositorytool.RepositoryRevisions(ctx, in, 20)
}

func repositoryEndpoint(item resource.Resource, branch, commitID string) string {
	if strings.EqualFold(item.Form, "Git") {
		return stringConfig(item.Config, "url") + " [" + branch + "·" + commitID + "]"
	}
	return item.ID + " [" + branch + "·" + commitID + "]"
}

func (s *Service) repositoryInput(ctx context.Context, item resource.Resource) (repositorytool.ConnectionInput, error) {
	if strings.EqualFold(item.Form, "Bundle") {
		return s.bundleInput(item), nil
	}
	in := repositorytool.ConnectionInput{URL: stringConfig(item.Config, "url"), TimeoutSeconds: s.timeoutSeconds()}
	if reader, ok := s.resources.(interface {
		RevealSecret(context.Context, string) ([]byte, error)
	}); ok {
		if raw, err := reader.RevealSecret(ctx, item.ID); err == nil && len(raw) > 0 {
			var credential struct{ Username, Password string }
			if json.Unmarshal(raw, &credential) == nil {
				in.Username, in.Password = credential.Username, credential.Password
			}
		}
	}
	return in, nil
}

func NewService(root string, maxBytes int64, resources interface {
	Get(context.Context, string) (resource.Resource, error)
}) *Service {
	if strings.TrimSpace(root) == "" {
		root = "/var/lib/opsseek/repositories"
	}
	if maxBytes <= 0 {
		maxBytes = 512 << 20
	}
	return &Service{root: root, maxBytes: maxBytes, timeout: 5 * time.Minute, resources: resources, storage: StorageConfig{Backend: "local", Root: root}}
}
func NewServiceWithStorage(cfg StorageConfig, maxBytes int64, resources interface {
	Get(context.Context, string) (resource.Resource, error)
}) *Service {
	if cfg.Root == "" {
		cfg.Root = "/var/lib/opsseek/repositories"
	}
	if cfg.Prefix == "" {
		cfg.Prefix = "repositories"
	}
	if strings.TrimSpace(cfg.Backend) == "" {
		cfg.Backend = "postgres"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Minute
	}
	return &Service{root: cfg.Root, maxBytes: maxBytes, timeout: cfg.Timeout, resources: resources, storage: cfg}
}

func (s *Service) timeoutSeconds() int {
	if s == nil || s.timeout <= 0 {
		return int((5 * time.Minute) / time.Second)
	}
	return int((s.timeout + time.Second - 1) / time.Second)
}

// LockBundleUpload prevents concurrent uploads for the same resource across processes.
func (s *Service) LockBundleUpload(ctx context.Context, id string) (func(), error) {
	if s == nil || s.storage.Postgres == nil {
		return nil, errors.New("PostgreSQL bundle upload lock is not configured")
	}
	conn, err := s.storage.Postgres.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire bundle upload lock connection: %w", err)
	}
	var acquired bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, $2))`, id, bundleUploadLockSeed).Scan(&acquired); err != nil {
		closeBundleUploadLockConnection(conn)
		return nil, fmt.Errorf("acquire bundle upload lock: %w", err)
	}
	if !acquired {
		conn.Release()
		return nil, ErrBundleUploadInProgress
	}
	return func() { releaseBundleUploadLock(conn, id) }, nil
}

func releaseBundleUploadLock(conn *pgxpool.Conn, id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var released bool
	err := conn.QueryRow(ctx, `SELECT pg_advisory_unlock(hashtextextended($1, $2))`, id, bundleUploadLockSeed).Scan(&released)
	if err == nil && released {
		conn.Release()
		return
	}
	closeBundleUploadLockConnection(conn)
}

func closeBundleUploadLockConnection(conn *pgxpool.Conn) {
	raw := conn.Hijack()
	closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer closeCancel()
	_ = raw.Close(closeCtx)
}

func (s *Service) UploadBundle(ctx context.Context, id string, r io.Reader) (UploadResult, error) {
	return s.uploadBundle(ctx, id, r, nil)
}

func (s *Service) UploadBundleWithProgress(ctx context.Context, id string, r io.Reader, progress BundleUploadProgress) (UploadResult, error) {
	return s.uploadBundle(ctx, id, r, progress)
}

func (s *Service) uploadBundle(ctx context.Context, id string, r io.Reader, progress BundleUploadProgress) (UploadResult, error) {
	if s == nil || s.resources == nil {
		return UploadResult{}, errors.New("repository service unavailable")
	}
	if r == nil {
		return UploadResult{}, errors.New("bundle must not be empty")
	}
	item, e := s.resources.Get(ctx, id)
	if e != nil {
		return UploadResult{}, e
	}
	if item.Kind != "Repository" || !strings.EqualFold(item.Form, "Bundle") {
		return UploadResult{}, errors.New("resource must be a Bundle Repository")
	}
	// Bundle storage is a process-wide deployment choice. Resource configuration
	// may retain server-managed metadata, but it must never select the backend.
	backend := strings.ToLower(strings.TrimSpace(s.storage.Backend))
	switch backend {
	case "s3":
		return s.uploadS3(ctx, id, r, item, progress)
	case "postgres":
		return s.uploadPostgres(ctx, id, r, item, progress)
	}
	if err := os.MkdirAll(s.root, 0700); err != nil {
		return UploadResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tmp, e := os.CreateTemp(s.root, "upload-*.bundle")
	if e != nil {
		return UploadResult{}, e
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, e = copyBundle(tmp, r, s.maxBytes); e != nil {
		return UploadResult{}, e
	}
	if e = tmp.Close(); e != nil {
		return UploadResult{}, e
	}
	repoDir := filepath.Join(s.root, id)
	if e = os.MkdirAll(repoDir, 0700); e != nil {
		return UploadResult{}, e
	}
	if _, e = os.Stat(filepath.Join(repoDir, "HEAD")); os.IsNotExist(e) {
		if e = gitrepo.Init(repoDir); e != nil {
			return UploadResult{}, e
		}
	}
	var archived []string
	reportBundleUploadPhase(progress, BundleUploadPhaseValidating)
	if e = gitrepo.ImportBundleWithBeforePublish(ctx, repoDir, tmpName, func() error {
		reportBundleUploadPhase(progress, BundleUploadPhaseMerging)
		archived, e = archiveHeads(ctx, repoDir)
		return e
	}); e != nil {
		return UploadResult{}, e
	}
	branches, e := repoBranches(ctx, repoDir)
	if e != nil {
		return UploadResult{}, e
	}
	branch, commitID, e := latestCommitID(ctx, repoDir, tmpName, item)
	if e != nil {
		return UploadResult{}, e
	}
	if err := s.updateStorageConfig(ctx, id, item, "local", id, branch, commitID); err != nil {
		return UploadResult{}, err
	}
	reportBundleUploadPhase(progress, BundleUploadPhasePreviewing)
	preview, e := repositorytool.PreviewLocalRepository(ctx, repoDir, branch, commitID)
	if e != nil {
		return UploadResult{}, e
	}
	return UploadResult{ResourceID: id, StorageKey: id, StorageBackend: "local", CommitID: commitID, DefaultBranch: branch, Branches: branches, ArchivedRefs: archived, Preview: uploadPreviewResult(id, preview)}, nil
}

// Preview returns the root directory of a persisted Git or Bundle repository.
// Credentials are read server-side and are never returned.
func (s *Service) Preview(ctx context.Context, id string) (PreviewResult, error) {
	return s.PreviewRevision(ctx, id, "", "", "")
}

// PreviewRevision reads a temporary selection without changing resource metadata.
func (s *Service) PreviewRevision(ctx context.Context, id, selectedBranch, selectedCommit, directory string) (PreviewResult, error) {
	if s == nil || s.resources == nil {
		return PreviewResult{}, errors.New("repository service unavailable")
	}
	item, err := s.resources.Get(ctx, id)
	if err != nil {
		return PreviewResult{}, err
	}
	if item.Kind != "Repository" {
		return PreviewResult{}, errors.New("resource must be a Repository")
	}
	if !strings.EqualFold(item.Form, "Git") && !strings.EqualFold(item.Form, "Bundle") {
		return PreviewResult{}, errors.New("unsupported Repository form")
	}
	in, err := s.repositoryInput(ctx, item)
	if err != nil {
		return PreviewResult{}, err
	}
	in.PreviewPath = directory
	if selectedBranch == "" && selectedCommit == "" {
		endpoint := stringConfig(item.Config, "endpoint")
		selectedBranch, selectedCommit = repositorytool.ParseEndpointSelection(item.Form, stringConfig(item.Config, "url"), endpoint)
		if endpoint != "" && selectedBranch == "" {
			return PreviewResult{}, errors.New("invalid Repository branch and commit selection")
		}
		if selectedBranch == "" {
			selectedBranch = stringConfig(item.Config, "default_branch")
		}
	}
	preview, err := repositorytool.PreviewRepository(ctx, in, selectedBranch, selectedCommit)
	if err != nil {
		return PreviewResult{}, err
	}
	return PreviewResult{ResourceID: item.ID, DefaultBranch: preview.Branch, Branches: preview.Branches, CommitID: preview.CommitID, Entries: preview.Entries, EntriesTruncated: preview.EntriesTruncated}, nil
}

func (s *Service) bundleInput(item resource.Resource) repositorytool.ConnectionInput {
	backend := strings.TrimSpace(s.storage.Backend)
	if backend == "" {
		backend = "postgres"
	}
	branch, commitID := repositorytool.ParseEndpointSelection("Bundle", "", stringConfig(item.Config, "endpoint"))
	if branch == "" {
		branch = stringConfig(item.Config, "default_branch")
	}
	return repositorytool.ConnectionInput{
		Branch: branch, PinnedRevision: commitID,
		StorageBackend: backend, StorageKey: stringConfig(item.Config, "storage_key"),
		Path: s.storage.Root, S3Endpoint: s.storage.Endpoint, S3Bucket: s.storage.Bucket, S3Prefix: s.storage.Prefix,
		S3AccessKey: s.storage.AccessKey, S3SecretKey: s.storage.SecretKey, S3UseSSL: s.storage.UseSSL, Postgres: s.storage.Postgres, Cache: s.storage.Cache,
		TimeoutSeconds: s.timeoutSeconds(),
	}
}

func (s *Service) uploadPostgres(ctx context.Context, id string, r io.Reader, item resource.Resource, progress BundleUploadProgress) (UploadResult, error) {
	if s.storage.Postgres == nil {
		return UploadResult{}, errors.New("PostgreSQL repository storage is not configured")
	}
	dir, err := os.MkdirTemp("", "opsseek-postgres-repo-")
	if err != nil {
		return UploadResult{}, err
	}
	defer os.RemoveAll(dir)
	repoDir := filepath.Join(dir, "repo.git")
	if err := os.MkdirAll(repoDir, 0700); err != nil {
		return UploadResult{}, err
	}
	upload := filepath.Join(dir, "upload.bundle")
	f, err := os.OpenFile(upload, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return UploadResult{}, err
	}
	if _, err = copyBundle(f, r, s.maxBytes); err != nil {
		_ = f.Close()
		return UploadResult{}, err
	}
	if err = f.Close(); err != nil {
		return UploadResult{}, err
	}
	var existing []byte
	if err := s.storage.Postgres.QueryRow(ctx, `SELECT bundle FROM repository_bundles WHERE resource_id=$1::text`, id).Scan(&existing); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return UploadResult{}, err
	}
	if len(existing) > 0 {
		old := filepath.Join(dir, "existing.bundle")
		if err := os.WriteFile(old, existing, 0600); err != nil {
			return UploadResult{}, err
		}
		if err := gitrepo.Init(repoDir); err != nil {
			return UploadResult{}, err
		}
		if err := gitrepo.ImportBundle(ctx, repoDir, old, true); err != nil {
			return UploadResult{}, err
		}
	}
	if _, err := os.Stat(filepath.Join(repoDir, "HEAD")); os.IsNotExist(err) {
		if err := gitrepo.Init(repoDir); err != nil {
			return UploadResult{}, err
		}
	}
	var archived []string
	reportBundleUploadPhase(progress, BundleUploadPhaseValidating)
	if err := gitrepo.ImportBundleWithBeforePublish(ctx, repoDir, upload, func() error {
		reportBundleUploadPhase(progress, BundleUploadPhaseMerging)
		archived, err = archiveHeads(ctx, repoDir)
		return err
	}); err != nil {
		return UploadResult{}, err
	}
	branches, err := repoBranches(ctx, repoDir)
	if err != nil {
		return UploadResult{}, err
	}
	branch, commitID, err := latestCommitID(ctx, repoDir, upload, item)
	if err != nil {
		return UploadResult{}, err
	}
	full := filepath.Join(dir, "full.bundle")
	if err := gitrepo.ExportBundle(ctx, repoDir, full); err != nil {
		return UploadResult{}, err
	}
	bundle, err := os.ReadFile(full)
	if err != nil {
		return UploadResult{}, err
	}
	if _, err := s.storage.Postgres.Exec(ctx, `INSERT INTO repository_bundles(resource_id,bundle) VALUES($1::text,$2) ON CONFLICT(resource_id) DO UPDATE SET bundle=EXCLUDED.bundle,updated_at=now()`, id, bundle); err != nil {
		return UploadResult{}, err
	}
	if err := s.updateStorageConfig(ctx, id, item, "postgres", id, branch, commitID); err != nil {
		return UploadResult{}, err
	}
	reportBundleUploadPhase(progress, BundleUploadPhasePreviewing)
	preview, err := repositorytool.PreviewLocalRepository(ctx, repoDir, branch, commitID)
	if err != nil {
		return UploadResult{}, err
	}
	return UploadResult{ResourceID: id, StorageKey: id, StorageBackend: "postgres", CommitID: commitID, DefaultBranch: branch, Branches: branches, ArchivedRefs: archived, Preview: uploadPreviewResult(id, preview)}, nil
}

func (s *Service) updateStorageConfig(ctx context.Context, id string, item resource.Resource, backend, key, branch, commitID string) error {
	updater, ok := s.resources.(interface {
		Update(context.Context, string, resource.UpdateInput) (resource.Resource, error)
	})
	if !ok {
		return errors.New("repository resource storage metadata cannot be updated")
	}
	cfg := storageConfig(item, backend, key, branch, commitID)
	if _, err := updater.Update(ctx, id, resource.UpdateInput{Config: &cfg}); err != nil {
		return fmt.Errorf("update repository storage metadata: %w", err)
	}
	return nil
}

func storageConfig(item resource.Resource, backend, key, branch, commitID string) map[string]any {
	cfg := make(map[string]any, len(item.Config)+2)
	for name, value := range item.Config {
		cfg[name] = value
	}
	delete(cfg, "path")
	delete(cfg, "s3_endpoint")
	delete(cfg, "s3_bucket")
	delete(cfg, "s3_prefix")
	cfg["storage_backend"] = backend
	cfg["storage_key"] = key
	// Upload imports objects; an existing selection changes only when the resource is saved.
	if stringConfig(item.Config, "endpoint") == "" {
		cfg["default_branch"] = branch
		cfg["endpoint"] = repositoryEndpoint(item, branch, commitID)
	}
	return cfg
}

func (s *Service) uploadS3(ctx context.Context, id string, r io.Reader, item resource.Resource, progress BundleUploadProgress) (UploadResult, error) {
	cfg := s.storage
	client, err := s3Client(cfg)
	if err != nil {
		return UploadResult{}, err
	}
	if err := client.MakeBucket(ctx, cfg.Bucket, minio.MakeBucketOptions{}); err != nil {
		var exists minio.ErrorResponse
		if !errors.As(err, &exists) || (exists.Code != "BucketAlreadyOwnedByYou" && exists.Code != "BucketAlreadyExists") {
			return UploadResult{}, fmt.Errorf("create repository bucket: %w", err)
		}
	}
	dir, err := os.MkdirTemp("", "opsseek-s3-repo-")
	if err != nil {
		return UploadResult{}, err
	}
	defer os.RemoveAll(dir)
	repoDir := filepath.Join(dir, "repo.git")
	if err = os.MkdirAll(repoDir, 0700); err != nil {
		return UploadResult{}, err
	}
	key := objectKey(cfg.Prefix, id)
	existing := filepath.Join(dir, "existing.bundle")
	if _, err := client.StatObject(ctx, cfg.Bucket, key, minio.StatObjectOptions{}); err == nil {
		obj, err := client.GetObject(ctx, cfg.Bucket, key, minio.GetObjectOptions{})
		if err != nil {
			return UploadResult{}, fmt.Errorf("read existing repository bundle: %w", err)
		}
		f, err := os.Create(existing)
		if err != nil {
			_ = obj.Close()
			return UploadResult{}, err
		}
		_, copyErr := io.Copy(f, obj)
		closeFileErr := f.Close()
		closeObjectErr := obj.Close()
		if copyErr != nil {
			return UploadResult{}, fmt.Errorf("read existing repository bundle: %w", copyErr)
		}
		if closeFileErr != nil {
			return UploadResult{}, closeFileErr
		}
		if closeObjectErr != nil {
			return UploadResult{}, closeObjectErr
		}
		if err := gitrepo.Init(repoDir); err != nil {
			return UploadResult{}, err
		}
		if err := gitrepo.ImportBundle(ctx, repoDir, existing, true); err != nil {
			return UploadResult{}, err
		}
	} else {
		response := minio.ToErrorResponse(err)
		if response.Code != "NoSuchKey" && response.Code != "NoSuchObject" {
			return UploadResult{}, fmt.Errorf("check existing repository bundle: %w", err)
		}
	}
	upload := filepath.Join(dir, "upload.bundle")
	f, e := os.Create(upload)
	if e != nil {
		return UploadResult{}, e
	}
	if _, e = copyBundle(f, r, s.maxBytes); e != nil {
		_ = f.Close()
		return UploadResult{}, e
	}
	if e = f.Close(); e != nil {
		return UploadResult{}, e
	}
	if _, e = os.Stat(filepath.Join(repoDir, "HEAD")); os.IsNotExist(e) {
		if e = gitrepo.Init(repoDir); e != nil {
			return UploadResult{}, e
		}
	}
	var archived []string
	reportBundleUploadPhase(progress, BundleUploadPhaseValidating)
	if e = gitrepo.ImportBundleWithBeforePublish(ctx, repoDir, upload, func() error {
		reportBundleUploadPhase(progress, BundleUploadPhaseMerging)
		archived, e = archiveHeads(ctx, repoDir)
		return e
	}); e != nil {
		return UploadResult{}, e
	}
	branches, e := repoBranches(ctx, repoDir)
	if e != nil {
		return UploadResult{}, e
	}
	branch, commitID, e := latestCommitID(ctx, repoDir, upload, item)
	if e != nil {
		return UploadResult{}, e
	}
	full := filepath.Join(dir, "full.bundle")
	if e = gitrepo.ExportBundle(ctx, repoDir, full); e != nil {
		return UploadResult{}, e
	}
	stat, e := os.Stat(full)
	if e != nil {
		return UploadResult{}, e
	}
	fh, e := os.Open(full)
	if e != nil {
		return UploadResult{}, e
	}
	_, e = client.PutObject(ctx, cfg.Bucket, key, fh, stat.Size(), minio.PutObjectOptions{ContentType: "application/x-git-bundle"})
	_ = fh.Close()
	if e != nil {
		return UploadResult{}, e
	}
	if err := s.updateStorageConfig(ctx, id, item, "s3", key, branch, commitID); err != nil {
		return UploadResult{}, err
	}
	reportBundleUploadPhase(progress, BundleUploadPhasePreviewing)
	preview, e := repositorytool.PreviewLocalRepository(ctx, repoDir, branch, commitID)
	if e != nil {
		return UploadResult{}, e
	}
	return UploadResult{ResourceID: id, StorageKey: key, StorageBackend: "s3", CommitID: commitID, DefaultBranch: branch, Branches: branches, ArchivedRefs: archived, Preview: uploadPreviewResult(id, preview)}, nil
}

func reportBundleUploadPhase(progress BundleUploadProgress, phase BundleUploadPhase) {
	if progress != nil {
		progress(phase)
	}
}

func copyBundle(dst io.Writer, src io.Reader, maxBytes int64) (int64, error) {
	if maxBytes <= 0 {
		return 0, errors.New("bundle upload limit is not configured")
	}
	written, err := io.Copy(dst, io.LimitReader(src, maxBytes+1))
	if err != nil {
		return written, err
	}
	if written <= 0 || written > maxBytes {
		return written, fmt.Errorf("bundle size must be between 1 and %d bytes", maxBytes)
	}
	return written, nil
}

func latestCommitID(ctx context.Context, dir, bundle string, item resource.Resource) (string, string, error) {
	header, err := gitrepo.BundleHeader(bundle)
	if err != nil {
		return "", "", err
	}
	var branches []string
	for _, ref := range header.Refs {
		if ref.Name().IsBranch() {
			branches = append(branches, ref.Name().Short())
		}
	}
	if len(branches) == 0 {
		return "", "", errors.New("bundle contains no branches")
	}
	revisions, err := repositorytool.RepositoryRevisions(ctx, repositorytool.ConnectionInput{Path: dir}, 1)
	if err != nil {
		return "", "", err
	}
	branch := stringConfig(item.Config, "default_branch")
	if !containsBranch(branches, branch) {
		branch = ""
		for _, r := range revisions {
			if containsBranch(branches, r.Branch) {
				branch = r.Branch
				break
			}
		}
	}
	for _, r := range revisions {
		if r.Branch == branch && len(r.Commits) > 0 {
			repository, err := git.PlainOpen(dir)
			if err != nil {
				return "", "", err
			}
			ref, err := repository.Reference(plumbing.NewBranchReferenceName(branch), true)
			if err != nil {
				return "", "", err
			}
			return branch, ref.Hash().String(), nil
		}
	}
	return "", "", errors.New("bundle contains no branch commit")
}

func containsBranch(branches []string, candidate string) bool {
	for _, branch := range branches {
		if branch == candidate {
			return true
		}
	}
	return false
}
func objectKey(prefix, id string) string {
	return strings.Trim(prefix, "/") + "/" + id + "/repository.bundle"
}

func s3Client(cfg StorageConfig) (*minio.Client, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" || strings.TrimSpace(cfg.Bucket) == "" {
		return nil, errors.New("S3 endpoint and bucket are required")
	}
	endpoint := strings.TrimSpace(cfg.Endpoint)
	secure := cfg.UseSSL
	if parsed, err := url.Parse(endpoint); err == nil && parsed.Host != "" {
		endpoint = parsed.Host
		if parsed.Scheme == "https" {
			secure = true
		}
	}
	return minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""), Secure: secure, BucketLookup: minio.BucketLookupPath})
}

func archiveHeads(ctx context.Context, dir string) ([]string, error) {
	r, err := git.PlainOpen(dir)
	if err != nil {
		return nil, err
	}
	refs, err := r.Branches()
	if err != nil {
		return nil, err
	}
	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	archived := []string{}
	err = refs.ForEach(func(ref *plumbing.Reference) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := "refs/opsseek/archive/" + stamp + "/" + ref.Name().Short()
		if err := r.Storer.SetReference(plumbing.NewHashReference(plumbing.ReferenceName(name), ref.Hash())); err != nil {
			return err
		}
		archived = append(archived, name)
		return nil
	})
	return archived, err
}

func repoBranches(ctx context.Context, dir string) ([]string, error) {
	return repositorytool.Branches(ctx, repositorytool.ConnectionInput{Path: dir})
}
