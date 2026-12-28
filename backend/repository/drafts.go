package repository

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"opsseek/backend/authorization"
	"opsseek/backend/gitrepo"
	"opsseek/backend/resource"
	repositorytool "opsseek/backend/tool/repository"
)

type BundleDraft struct {
	ID      string        `json:"id"`
	Preview PreviewResult `json:"preview"`
}

var ErrDraft = errors.New("bundle draft unavailable or expired")

// ErrImportRequired selects the regular upload path for non-Postgres storage and legacy drafts.
var ErrImportRequired = errors.New("bundle requires import")

// CreateFromDraft publishes a verified standalone Bundle in the same transaction as its resource.
func (s *Service) CreateFromDraft(ctx context.Context, id string, input resource.CreateInput) (resource.Resource, UploadResult, error) {
	resources, ok := s.resources.(interface {
		WithTx(pgx.Tx) *resource.Service
	})
	if !ok || !strings.EqualFold(s.storage.Backend, "postgres") {
		return resource.Resource{}, UploadResult{}, ErrImportRequired
	}
	owner := authorization.ActorID(ctx)
	if owner == "" || s.storage.Postgres == nil || input.Kind != "Repository" || !strings.EqualFold(input.Form, "Bundle") {
		return resource.Resource{}, UploadResult{}, ErrDraft
	}
	var draftID pgtype.UUID
	if err := draftID.Scan(id); err != nil {
		return resource.Resource{}, UploadResult{}, ErrDraft
	}
	id = draftID.String()
	var created resource.Resource
	var preview *PreviewResult
	var version time.Time
	err := pgx.BeginFunc(ctx, s.storage.Postgres, func(tx pgx.Tx) error {
		// Serialize consumption without transferring the bytea to the application.
		if err := tx.QueryRow(ctx, `SELECT validated_preview FROM repository_bundle_drafts
			WHERE id=$1::uuid AND owner_id=$2 AND resource_id IS NULL AND NOT claimed
			AND expires_at>now() AND octet_length(bundle)<=$3::bigint FOR UPDATE`, id, owner, s.maxBytes).Scan(&preview); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrDraft
			}
			return err
		}
		if preview == nil {
			return ErrImportRequired
		}
		if preview.DefaultBranch == "" || preview.CommitID == "" {
			return ErrDraft
		}
		rs := resources.WithTx(tx)
		item, err := rs.Create(ctx, input)
		if err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `WITH draft AS (
			DELETE FROM repository_bundle_drafts WHERE id=$1::uuid RETURNING bundle
		) INSERT INTO repository_bundles(resource_id,bundle) SELECT $2::text,bundle FROM draft
		RETURNING updated_at`, id, item.ID).Scan(&version); err != nil {
			return err
		}
		cfg := storageConfig(item, "postgres", item.ID, preview.DefaultBranch, preview.CommitID)
		created, err = rs.Update(ctx, item.ID, resource.UpdateInput{Config: &cfg})
		return err
	})
	if err != nil {
		return resource.Resource{}, UploadResult{}, err
	}
	s.storage.Cache.PromotePostgresDraft(id, created.ID, version)
	preview.ResourceID = created.ID
	branches := make([]string, 0, len(preview.Branches))
	for _, branch := range preview.Branches {
		branches = append(branches, branch.Branch)
	}
	sort.Strings(branches)
	return created, UploadResult{ResourceID: created.ID, StorageKey: created.ID, StorageBackend: "postgres",
		CommitID: preview.CommitID, DefaultBranch: preview.DefaultBranch, Branches: branches, Preview: *preview}, nil
}

func (s *Service) draftTarget(ctx context.Context, target string) (resource.Resource, error) {
	if authorization.ActorID(ctx) == "" || s.storage.Postgres == nil {
		return resource.Resource{}, ErrDraft
	}
	if target == "" {
		return resource.Resource{}, nil
	}
	item, err := s.resources.Get(ctx, target)
	if err != nil || item.Kind != "Repository" || item.Form != "Bundle" {
		return resource.Resource{}, ErrDraft
	}
	return item, nil
}

func (s *Service) StageBundle(ctx context.Context, target string, r io.Reader) (BundleDraft, error) {
	item, err := s.draftTarget(ctx, target)
	if err != nil {
		return BundleDraft{}, err
	}
	var data bytes.Buffer
	if _, err = copyBundle(&data, r, s.maxBytes); err != nil {
		return BundleDraft{}, err
	}
	var d BundleDraft
	err = s.storage.Postgres.QueryRow(ctx, `INSERT INTO repository_bundle_drafts(owner_id,resource_id,bundle) VALUES($1,NULLIF($2,''),$3) RETURNING id::text`, authorization.ActorID(ctx), target, data.Bytes()).Scan(&d.ID)
	if err != nil {
		return BundleDraft{}, err
	}
	d.Preview, err = s.previewBundleBytes(ctx, item, d.ID, data.Bytes(), "", "", "")
	if err == nil && target == "" {
		// Only a successful import into an empty repository proves the draft is self-contained.
		_, err = s.storage.Postgres.Exec(ctx, `UPDATE repository_bundle_drafts SET validated_preview=$2 WHERE id=$1`, d.ID, d.Preview)
	}
	if err != nil {
		s.DiscardBundle(ctx, target, d.ID)
	}
	return d, err
}

func (s *Service) previewBundleBytes(ctx context.Context, item resource.Resource, id string, data []byte, branch, commit, directory string) (PreviewResult, error) {
	root, release, err := s.storage.Cache.Materialize(ctx, "draft", id, func(root string) error {
		if err := gitrepo.Init(root); err != nil {
			return err
		}
		dir, err := os.MkdirTemp("", "opsseek-draft-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		file := filepath.Join(dir, "upload.bundle")
		if stringConfig(item.Config, "storage_key") != "" {
			// Incremental bundles depend on the existing repository. Never import into a shared cache entry.
			base, cleanup, err := repositorytool.Prepare(ctx, s.bundleInput(item))
			if err != nil {
				return err
			}
			defer cleanup()
			if err = gitrepo.ExportBundle(ctx, base.Path, file); err != nil {
				return err
			}
			if err = gitrepo.ImportBundle(ctx, root, file, true); err != nil {
				return err
			}
		}
		if err = os.WriteFile(file, data, 0600); err != nil {
			return err
		}
		if err = gitrepo.ImportBundle(ctx, root, file, true); err != nil {
			return err
		}
		if branch == "" && commit == "" {
			branch, commit, err = latestCommitID(ctx, root, file, item)
		}
		return err
	})
	if err != nil {
		return PreviewResult{}, err
	}
	defer release()
	preview, err := repositorytool.PreviewRepository(ctx, repositorytool.ConnectionInput{Path: root, PreviewPath: directory, TimeoutSeconds: s.timeoutSeconds()}, branch, commit)
	return uploadPreviewResult(item.ID, preview), err
}

const draftMatch = ` WHERE id=$1::uuid AND owner_id=$2 AND resource_id IS NOT DISTINCT FROM NULLIF($3,'') AND NOT claimed`

func (s *Service) CheckBundleDraft(ctx context.Context, target, id, branch string) error {
	if _, err := s.draftTarget(ctx, target); err != nil {
		return err
	}
	var header []byte
	if err := s.storage.Postgres.QueryRow(ctx, `SELECT substring(bundle from 1 for 1048576) FROM repository_bundle_drafts`+draftMatch+` AND expires_at>now()`, id, authorization.ActorID(ctx), target).Scan(&header); err != nil {
		return ErrDraft
	}
	return gitrepo.CheckBundleBranch(bytes.NewReader(header), branch)
}

func (s *Service) PreviewBundleDraft(ctx context.Context, target, id, branch, commit, directory string) (PreviewResult, error) {
	item, err := s.draftTarget(ctx, target)
	if err != nil {
		return PreviewResult{}, err
	}
	var data []byte
	if err = s.storage.Postgres.QueryRow(ctx, `SELECT bundle FROM repository_bundle_drafts`+draftMatch+` AND expires_at>now()`, id, authorization.ActorID(ctx), target).Scan(&data); err != nil {
		return PreviewResult{}, ErrDraft
	}
	return s.previewBundleBytes(ctx, item, id, data, branch, commit, directory)
}

func (s *Service) ClaimBundle(ctx context.Context, target, id string) (io.ReadCloser, func(bool), error) {
	if _, err := s.draftTarget(ctx, target); err != nil {
		return nil, nil, err
	}
	var data []byte
	if err := s.storage.Postgres.QueryRow(ctx, `UPDATE repository_bundle_drafts SET claimed=true`+draftMatch+` AND expires_at>now() RETURNING bundle`, id, authorization.ActorID(ctx), target).Scan(&data); err != nil {
		return nil, nil, ErrDraft
	}
	return io.NopCloser(bytes.NewReader(data)), func(saved bool) {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		query := `UPDATE repository_bundle_drafts SET claimed=false WHERE id=$1 AND claimed`
		if saved {
			query = `DELETE FROM repository_bundle_drafts WHERE id=$1 AND claimed`
		}
		_, _ = s.storage.Postgres.Exec(cleanup, query, id)
	}, nil
}

func (s *Service) DiscardBundle(ctx context.Context, target, id string) error {
	_, err := s.storage.Postgres.Exec(ctx, `DELETE FROM repository_bundle_drafts`+draftMatch, id, authorization.ActorID(ctx), target)
	return err
}

func (s *Service) CleanExpiredDrafts(ctx context.Context) error {
	_, err := s.storage.Postgres.Exec(ctx, `DELETE FROM repository_bundle_drafts WHERE expires_at<=now()`)
	return err
}
