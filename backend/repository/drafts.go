package repository

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"opsseek/backend/authorization"
	"opsseek/backend/gitrepo"
	"opsseek/backend/resource"
	repositorytool "opsseek/backend/tool/repository"
)

type BundleDraft struct {
	ID      string        `json:"id"`
	Preview PreviewResult `json:"preview"`
}

var errDraft = errors.New("bundle draft unavailable or expired")

func (s *Service) draftTarget(ctx context.Context, target string) (resource.Resource, error) {
	if authorization.ActorID(ctx) == "" || s.storage.Postgres == nil {
		return resource.Resource{}, errDraft
	}
	if target == "" {
		return resource.Resource{}, nil
	}
	item, err := s.resources.Get(ctx, target)
	if err != nil || item.Kind != "Repository" || item.Form != "Bundle" {
		return resource.Resource{}, errDraft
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
		return errDraft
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
		return PreviewResult{}, errDraft
	}
	return s.previewBundleBytes(ctx, item, id, data, branch, commit, directory)
}

func (s *Service) ClaimBundle(ctx context.Context, target, id string) (io.ReadCloser, func(bool), error) {
	if _, err := s.draftTarget(ctx, target); err != nil {
		return nil, nil, err
	}
	var data []byte
	if err := s.storage.Postgres.QueryRow(ctx, `UPDATE repository_bundle_drafts SET claimed=true`+draftMatch+` AND expires_at>now() RETURNING bundle`, id, authorization.ActorID(ctx), target).Scan(&data); err != nil {
		return nil, nil, errDraft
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
