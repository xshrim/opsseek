package skill

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/authorization"
	"opsseek/backend/capability"
)

type Store interface {
	Import(context.Context, string, string, string, []packageImport) ([]Version, error)
	GetVersion(context.Context, string) (Version, error)
	GetVersions(context.Context, []string) ([]Version, error)
	ListVersions(context.Context, string) ([]Version, error)
	ReadFile(context.Context, string, string) (PackageFile, error)
	UpdateVersion(context.Context, string, string, string, *string, *Package) (Version, error)
	PublishVersion(context.Context, string, string, string, string) (Version, error)
	DisableVersion(context.Context, string, string) (Version, error)
	DeleteSkill(context.Context, string) error
	UpdateSkill(context.Context, string, SkillPatch) (Skill, error)
	InstallBuiltins(context.Context, []Package) (int, error)
}
type SkillReader interface {
	GetSkill(context.Context, string) (Skill, error)
	ListSkills(context.Context, string) ([]Skill, error)
}

type PagedSkillReader interface {
	ListSkillsPage(context.Context, string, string, []string, int, int) (SkillPage, error)
}

type builtinSkillFinder interface {
	FindBuiltin(context.Context, string, string) (Skill, error)
}
type store struct {
	pool    *pgxpool.Pool
	buildID string
}

func NewStore(pool *pgxpool.Pool) Store { return &store{pool: pool} }

// Each replica resolves built-ins against its own build during rolling deployments.
func NewCatalog(pool *pgxpool.Pool, packages ...Package) SkillReader {
	return &store{pool: pool, buildID: builtinBuildID(packages)}
}

func builtinBuildID(packages []Package) string {
	hashes := make([]string, 0, len(packages))
	for _, pkg := range packages {
		hashes = append(hashes, pkg.SHA256)
	}
	slices.Sort(hashes)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(hashes, ":"))))
}

// Use the same effective version for directory metadata, filtering and runtime resolution.
const skillCatalog = `WITH catalog AS (
 SELECT s.id,s.scope_id,s.source,COALESCE(b.name,s.name) AS name,
 COALESCE(b.description,s.description) AS description,COALESCE(b.tags,s.tags) AS tags,
 s.maintainer,s.status,s.created_at,s.updated_at,s.created_by,s.updated_by,
 v.document,CASE WHEN v.status='published' THEN v.id ELSE '' END AS default_id
 FROM skills s
 LEFT JOIN builtin_skill_catalog b ON b.skill_id=s.id AND b.build_id=$2
 LEFT JOIN LATERAL (
 SELECT id,document,status FROM skill_versions
 WHERE skill_id=s.id AND deleted_at IS NULL AND (s.source<>'built-in' OR id=b.version_id)
 ORDER BY (status='published') DESC,version DESC LIMIT 1
 ) v ON true
 WHERE s.deleted_at IS NULL AND (s.source<>'built-in' OR v.id IS NOT NULL)
) `
const skillSelect = `SELECT s.id,s.scope_id,s.name,s.description,
 COALESCE(s.document #>> '{frontmatter,metadata,objects}',''),
 COALESCE(s.document #>> '{frontmatter,metadata,version}',''),s.source,s.default_id,
 s.tags,s.maintainer,s.status,s.created_at,s.updated_at,COALESCE(s.created_by,''),COALESCE(s.updated_by,''),
 (SELECT count(*) FROM capability_references('skill',s.id,NULL)) FROM catalog s`

type rowScanner interface{ Scan(...any) error }

func scanSkill(row rowScanner) (Skill, error) {
	var s Skill
	var tags []byte
	err := row.Scan(&s.ID, &s.ScopeID, &s.Name, &s.Description, &s.ApplicableObjects, &s.SkillVersion, &s.Source, &s.DefaultVersionID, &tags, &s.Maintainer, &s.Status, &s.CreatedAt, &s.UpdatedAt, &s.CreatedBy, &s.UpdatedBy, &s.ReferenceCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return Skill{}, ErrNotFound
	}
	if err != nil {
		return Skill{}, fmt.Errorf("read skill: %w", err)
	}
	if err = json.Unmarshal(tags, &s.Tags); err != nil {
		return Skill{}, fmt.Errorf("decode skill tags: %w", err)
	}
	return s, nil
}
func (s *store) FindVisibleSkill(ctx context.Context, scopeID, id string) (Skill, error) {
	var item Skill
	err := s.pool.QueryRow(ctx, skillCatalog+`SELECT id,status,source,default_id FROM catalog s WHERE id=$1 AND resource_scope_contains(s.scope_id,$3)`, id, s.buildID, scopeID).Scan(&item.ID, &item.Status, &item.Source, &item.DefaultVersionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Skill{}, authorization.ErrForbidden
	}
	return item, err
}
func (s *store) GetSkill(ctx context.Context, id string) (Skill, error) {
	return scanSkill(s.pool.QueryRow(ctx, skillCatalog+skillSelect+` WHERE s.id=$1::text`, id, s.buildID))
}
func (s *store) ListSkills(ctx context.Context, scopeID string) ([]Skill, error) {
	rows, err := s.pool.Query(ctx, skillCatalog+skillSelect+` WHERE resource_scope_contains(s.scope_id,$1::text) ORDER BY s.name,s.id`, scopeID, s.buildID)
	if err != nil {
		return nil, fmt.Errorf("list skills: %w", err)
	}
	defer rows.Close()
	items := []Skill{}
	for rows.Next() {
		item, err := scanSkill(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) ListSkillsPage(ctx context.Context, scopeID, query string, tags []string, page, pageSize int) (SkillPage, error) {
	paged := page != 0 || pageSize != 0
	if paged && (page < 1 || pageSize < 1 || pageSize > 200) {
		return SkillPage{}, invalid("page must be positive and page_size must be between 1 and 200")
	}
	where := ` WHERE resource_scope_contains(s.scope_id,$1::text)`
	args := []any{scopeID, s.buildID}
	for _, term := range strings.Fields(query) {
		args = append(args, "%"+term+"%")
		position := fmt.Sprint(len(args))
		where += ` AND (s.id ILIKE $` + position + ` OR s.name ILIKE $` + position + ` OR s.description ILIKE $` + position + ` OR s.tags::text ILIKE $` + position + ` OR s.document::text ILIKE $` + position + `)`
	}
	if len(tags) > 0 {
		args = append(args, tags)
		where += ` AND s.tags ?| $` + fmt.Sprint(len(args)) + `::text[]`
	}
	var total int64
	if err := s.pool.QueryRow(ctx, skillCatalog+`SELECT count(*) FROM catalog s`+where, args...).Scan(&total); err != nil {
		return SkillPage{}, fmt.Errorf("count skills: %w", err)
	}
	queryText := skillCatalog + skillSelect + where + ` ORDER BY s.name,s.id`
	queryArgs := args
	if paged {
		queryText += fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(queryArgs)+1, len(queryArgs)+2)
		queryArgs = append(queryArgs, pageSize, (page-1)*pageSize)
	}
	rows, err := s.pool.Query(ctx, queryText, queryArgs...)
	if err != nil {
		return SkillPage{}, fmt.Errorf("list skills page: %w", err)
	}
	defer rows.Close()
	items := make([]Skill, 0)
	for rows.Next() {
		item, scanErr := scanSkill(rows)
		if scanErr != nil {
			return SkillPage{}, scanErr
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return SkillPage{}, err
	}
	if page == 0 {
		page, pageSize = 1, len(items)
	}
	return SkillPage{Items: items, Page: page, PageSize: pageSize, Total: total}, nil
}

// FindBuiltin resolves a platform package visible from an execution scope.
// It intentionally does not require the caller to manage the platform scope.
func (s *store) FindBuiltin(ctx context.Context, scopeID, id string) (Skill, error) {
	return scanSkill(s.pool.QueryRow(ctx, skillCatalog+skillSelect+` WHERE s.source='built-in' AND s.status='active' AND lower(s.id)=lower($1)
	 AND resource_scope_contains(s.scope_id,$3::text)`, id, s.buildID, scopeID))
}

// Import creates all selected directories/versions atomically. Locking the
// destination scope serializes conflicting multi-package imports without deadlocks.
func (s *store) Import(ctx context.Context, scopeID, actorID, origin string, imports []packageImport) ([]Version, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin skill import: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "skill-import:"+scopeID); err != nil {
		return nil, err
	}
	if err = capability.Lock(ctx, tx); err != nil {
		return nil, err
	}
	results := make([]Version, 0, len(imports))
	for _, input := range imports {
		tags, err := json.Marshal(normalizeSkillValues(skillMetadataValues(input.Package.Document.FrontMatter.Metadata["tags"])))
		if err != nil {
			return nil, fmt.Errorf("encode skill tags: %w", err)
		}
		id := input.SkillID
		existing := id != ""
		fm := input.Package.Document.FrontMatter
		if id == "" {
			if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "skill-id:"+strings.ToLower(fm.Name)); err != nil {
				return nil, err
			}
			var exists bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM skills WHERE deleted_at IS NULL AND lower(id)=lower($1))`, fm.Name).Scan(&exists); err != nil {
				return nil, err
			}
			if exists {
				return nil, fmt.Errorf("%w: a skill with this ID already exists", ErrConflict)
			}
			source := input.Source
			if source == "" {
				source = "imported"
			}
			displayName := strings.TrimSpace(fm.Metadata["display"])
			if displayName == "" {
				displayName = fm.Name
			}
			status := input.Status
			if status == "" {
				status = "active"
			}
			err = tx.QueryRow(ctx, `INSERT INTO skills(id,scope_id,name,description,source,maintainer,tags,status,created_by,updated_by)
				VALUES($1,$2::text,$3,$4,$5,$6,$7::jsonb,$8,NULLIF($9,'')::text,NULLIF($9,'')::text) RETURNING id::text`, fm.Name, scopeID, displayName, fm.Description, source, actorID, tags, status, actorID).Scan(&id)
		} else {
			var source, owner string
			err = tx.QueryRow(ctx, `SELECT source,scope_id::text FROM skills WHERE id=$1::text AND deleted_at IS NULL FOR UPDATE`, id).Scan(&source, &owner)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, ErrNotFound
			}
			if err == nil && (source == "built-in" || owner != scopeID) {
				return nil, authorization.ErrForbidden
			}
			if err == nil {
				displayName := strings.TrimSpace(fm.Metadata["display"])
				if displayName == "" {
					displayName = fm.Name
				}
				if _, err = tx.Exec(ctx, `UPDATE skills SET name=$2,tags=$3::jsonb,updated_by=NULLIF($4,'')::text,updated_at=now() WHERE id=$1::text
AND NOT EXISTS(SELECT 1 FROM skill_versions WHERE skill_id=$1::text AND deleted_at IS NULL AND status='published')`, id, displayName, tags, actorID); err != nil {
					return nil, mapStoreError(err)
				}
			}
		}
		if err != nil {
			return nil, mapStoreError(err)
		}
		sourceVersionID := input.SourceVersionID
		if existing {
			sourceVersionID, err = nextSkillDraftSource(ctx, tx, id, sourceVersionID)
			if err != nil {
				return nil, err
			}
		}
		version, err := insertPackage(ctx, tx, id, actorID, origin, sourceVersionID, input.ReleaseNote, input.Package)
		if err != nil {
			return nil, err
		}
		results = append(results, version)
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit skill import: %w", err)
	}
	return results, nil
}

func latestPublishedVersionID(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, skillID string) (string, error) {
	var id string
	err := q.QueryRow(ctx, `SELECT id::text FROM skill_versions
WHERE skill_id=$1::text AND deleted_at IS NULL AND status='published'
ORDER BY version DESC LIMIT 1`, skillID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return id, nil
}

func nextSkillDraftSource(ctx context.Context, tx pgx.Tx, skillID, requestedSourceVersionID string) (string, error) {
	var hasDraft bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM skill_versions
WHERE skill_id=$1::text AND deleted_at IS NULL AND status='draft')`, skillID).Scan(&hasDraft); err != nil {
		return "", err
	}
	if hasDraft {
		return "", invalid("skill already has a draft version; publish or delete it before creating another")
	}
	latest, err := latestPublishedVersionID(ctx, tx, skillID)
	if err != nil {
		return "", err
	}
	if latest == "" {
		if strings.TrimSpace(requestedSourceVersionID) != "" {
			return "", invalid("initial skill version cannot have a source version")
		}
		return "", nil
	}
	if requested := strings.TrimSpace(requestedSourceVersionID); requested != "" && requested != latest {
		return "", invalid("new skill version must be based on the current published version")
	}
	return latest, nil
}

// InstallBuiltins publishes embedded platform skills atomically. A user skill
// with the same name is a configuration conflict, never an overwrite.
func (s *store) InstallBuiltins(ctx context.Context, packages []Package) (int, error) {
	if len(packages) == 0 {
		return 0, invalid("built-in skill package list is empty")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin built-in skill install: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('skill-builtin-install'))`); err != nil {
		return 0, err
	}
	if err = capability.Lock(ctx, tx); err != nil {
		return 0, err
	}
	var scopeID string
	if err = tx.QueryRow(ctx, `SELECT id::text FROM scopes WHERE scope_type='platform' AND status='active' ORDER BY created_at,id LIMIT 1`).Scan(&scopeID); err != nil {
		return 0, fmt.Errorf("find platform scope for built-in skills: %w", err)
	}
	buildID := builtinBuildID(packages)
	installed := 0
	for _, pkg := range packages {
		if pkg.HasErrors() || strings.TrimSpace(pkg.Document.Body) == "" {
			return 0, invalid("invalid built-in skill package: " + pkg.Root)
		}
		id := pkg.Document.FrontMatter.Name
		name := strings.TrimSpace(pkg.Document.FrontMatter.Metadata["display"])
		if name == "" {
			name = id
		}
		tags, err := json.Marshal(normalizeSkillValues(skillMetadataValues(pkg.Document.FrontMatter.Metadata["tags"])))
		if err != nil {
			return 0, fmt.Errorf("encode built-in skill tags: %w", err)
		}
		if !strings.HasSuffix(id, "-builtin") {
			return 0, invalid("built-in skill IDs must use the -builtin suffix")
		}
		var skillID, source, existingScopeID string
		err = tx.QueryRow(ctx, `SELECT id::text,source,scope_id::text FROM skills WHERE lower(id)=lower($1) AND deleted_at IS NULL FOR UPDATE`, id).Scan(&skillID, &source, &existingScopeID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `INSERT INTO skills(id,scope_id,name,description,source,maintainer,tags,created_by,updated_by)
 VALUES($1,$2::text,$3,$4,'built-in','',$5::jsonb,NULL,NULL) RETURNING id::text`, id, scopeID, name, pkg.Document.FrontMatter.Description, tags).Scan(&skillID)
			source = "built-in"
			existingScopeID = scopeID
		}
		if err != nil {
			return 0, mapStoreError(err)
		}
		if source != "built-in" || existingScopeID != scopeID {
			return 0, invalid("built-in skill name conflicts with user skill: " + name)
		}
		var versionID string
		err = tx.QueryRow(ctx, `SELECT id::text FROM skill_versions WHERE skill_id=$1::text AND builtin_source_sha256=$2 AND deleted_at IS NULL AND status='published' ORDER BY version DESC LIMIT 1`, skillID, pkg.SHA256).Scan(&versionID)
		if errors.Is(err, pgx.ErrNoRows) {
			versionID, err = installBuiltinPackage(ctx, tx, skillID, pkg)
			if err != nil {
				return 0, err
			}
			if _, err = tx.Exec(ctx, `UPDATE skills SET name=$2,description=$3,tags=$4,updated_at=now() WHERE id=$1`, skillID, name, pkg.Document.FrontMatter.Description, tags); err != nil {
				return 0, mapStoreError(err)
			}
			if _, err = tx.Exec(ctx, `UPDATE builtin_skill_catalog SET name=$2,description=$3,tags=$4 WHERE version_id=$1`, versionID, name, pkg.Document.FrontMatter.Description, tags); err != nil {
				return 0, mapStoreError(err)
			}
			installed++
		} else if err != nil {
			return 0, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO builtin_skill_catalog(build_id,skill_id,version_id,name,description,tags)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT (build_id,skill_id) DO UPDATE SET version_id=EXCLUDED.version_id,name=EXCLUDED.name,description=EXCLUDED.description,tags=EXCLUDED.tags`, buildID, skillID, versionID, name, pkg.Document.FrontMatter.Description, tags); err != nil {
			return 0, mapStoreError(err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit built-in skill install: %w", err)
	}
	return installed, nil
}

func installBuiltinPackage(ctx context.Context, tx pgx.Tx, skillID string, pkg Package) (string, error) {
	sourceHash := pkg.SHA256
	declared, err := packageSkillVersion(pkg)
	if err != nil {
		return "", err
	}
	var id, label string
	var referenced bool
	err = tx.QueryRow(ctx, `SELECT id,document #>> '{frontmatter,metadata,version}',
        EXISTS(SELECT 1 FROM capability_references('skill',v.skill_id,v.id))
        FROM skill_versions v WHERE skill_id=$1 AND deleted_at IS NULL AND status='published'
        ORDER BY version DESC LIMIT 1 FOR UPDATE`, skillID).Scan(&id, &label, &referenced)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if id != "" {
		current, err := parseSkillVersion(label)
		if err != nil {
			return "", err
		}
		if !declared.greaterThan(current) && (referenced || declared != current) {
			if referenced {
				if current[2] == ^uint64(0) {
					return "", invalid("skill patch version overflow")
				}
				current[2]++
			}
			value := fmt.Sprintf("%d.%d.%d", current[0], current[1], current[2])
			pkg, err = rewritePackage(pkg, ImportSelection{Version: &value}, false)
			if err != nil {
				return "", err
			}
		}
		if !referenced {
			if _, err = tx.Exec(ctx, `SELECT set_config('opsseek.installing_builtin',$1,true)`, id); err != nil {
				return "", err
			}
			if _, err = tx.Exec(ctx, `UPDATE skill_versions SET document=$2,content_sha256=$3,issues=$4,builtin_source_sha256=$5 WHERE id=$1`, id, pkg.Document, pkg.SHA256, pkg.Issues, sourceHash); err != nil {
				return "", mapStoreError(err)
			}
			return id, replacePackageFiles(ctx, tx, id, pkg.Files)
		}
	}
	version, err := insertPackage(ctx, tx, skillID, "", "builtin", "", "", pkg)
	if err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `UPDATE skill_versions SET status='published',published_at=now(),builtin_source_sha256=$2 WHERE id=$1`, version.ID, sourceHash); err != nil {
		return "", mapStoreError(err)
	}
	return version.ID, nil
}

func replacePackageFiles(ctx context.Context, tx pgx.Tx, versionID string, files []PackageFile) error {
	paths := make([]string, 0, len(files))
	for _, file := range files {
		paths = append(paths, file.Path)
		if _, err := tx.Exec(ctx, `INSERT INTO skill_files(version_id,path,size,sha256,content) VALUES($1::text,$2,$3,$4,$5)
ON CONFLICT (version_id,path) DO UPDATE SET size=EXCLUDED.size,sha256=EXCLUDED.sha256,content=EXCLUDED.content`, versionID, file.Path, file.Size, file.SHA256, file.Content); err != nil {
			return mapStoreError(err)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM skill_files WHERE version_id=$1::text AND NOT (path = ANY($2::text[]))`, versionID, paths); err != nil {
		return mapStoreError(err)
	}
	return nil
}

func insertPackage(ctx context.Context, tx pgx.Tx, id, actorID, origin, sourceVersionID, releaseNote string, p Package) (Version, error) {
	document, err := json.Marshal(p.Document)
	if err != nil {
		return Version{}, err
	}
	issues, err := json.Marshal(p.Issues)
	if err != nil {
		return Version{}, err
	}
	var versionID string
	err = tx.QueryRow(ctx, `INSERT INTO skill_versions(skill_id,source_version_id,version,document,content_sha256,origin,release_note,issues,created_by,updated_by)
	  SELECT $1::text,NULLIF($2,'')::text,COALESCE(max(version),0)+1,$3::jsonb,$4,$5,$6,$7::jsonb,NULLIF($8,'')::text,NULLIF($8,'')::text
  FROM skill_versions WHERE skill_id=$1::text RETURNING id::text`, id, sourceVersionID, document, p.SHA256, origin, releaseNote, issues, actorID).Scan(&versionID)
	if err != nil {
		return Version{}, mapStoreError(err)
	}
	for _, file := range p.Files {
		if _, err = tx.Exec(ctx, `INSERT INTO skill_files(version_id,path,size,sha256,content) VALUES($1::text,$2,$3,$4,$5)`, versionID, file.Path, file.Size, file.SHA256, file.Content); err != nil {
			return Version{}, mapStoreError(err)
		}
	}
	return getVersion(ctx, tx, versionID)
}

const versionSelect = `SELECT v.id::text,v.skill_id::text,COALESCE(v.source_version_id::text,''),v.version,v.document,v.content_sha256,v.origin,v.release_note,v.issues,v.status,v.created_by::text,v.updated_by::text,v.published_by::text,v.created_at,v.published_at FROM skill_versions v`

func scanVersion(row rowScanner) (Version, error) {
	var v Version
	var document, issues []byte
	err := row.Scan(&v.ID, &v.SkillID, &v.SourceVersionID, &v.Version, &document, &v.ContentSHA256, &v.Origin, &v.ReleaseNote, &issues, &v.Status, &v.CreatedBy, &v.UpdatedBy, &v.PublishedBy, &v.CreatedAt, &v.PublishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, ErrNotFound
	}
	if err != nil {
		return Version{}, fmt.Errorf("read skill version: %w", err)
	}
	if err = json.Unmarshal(document, &v.Document); err != nil {
		return Version{}, fmt.Errorf("decode skill document: %w", err)
	}
	if err = json.Unmarshal(issues, &v.Issues); err != nil {
		return Version{}, fmt.Errorf("decode skill issues: %w", err)
	}
	v.Files = []PackageFile{}
	return v, nil
}

type versionQuery interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func getVersion(ctx context.Context, q versionQuery, id string) (Version, error) {
	v, err := scanVersion(q.QueryRow(ctx, versionSelect+` WHERE v.id=$1::text AND v.deleted_at IS NULL`, id))
	if err != nil {
		return Version{}, err
	}
	rows, err := q.Query(ctx, `SELECT path,size,sha256 FROM skill_files WHERE version_id=$1::text ORDER BY path`, id)
	if err != nil {
		return Version{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var f PackageFile
		if err = rows.Scan(&f.Path, &f.Size, &f.SHA256); err != nil {
			return Version{}, err
		}
		v.Files = append(v.Files, f)
	}
	return v, rows.Err()
}
func (s *store) GetVersion(ctx context.Context, id string) (Version, error) {
	return getVersion(ctx, s.pool, id)
}

func (s *store) GetVersions(ctx context.Context, ids []string) ([]Version, error) {
	if len(ids) == 0 {
		return []Version{}, nil
	}
	rows, err := s.pool.Query(ctx, versionSelect+` WHERE v.id=ANY($1::text[]) AND v.deleted_at IS NULL`, ids)
	if err != nil {
		return nil, fmt.Errorf("list skill versions: %w", err)
	}
	defer rows.Close()
	items := make([]Version, 0, len(ids))
	for rows.Next() {
		item, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func listVersions(ctx context.Context, q versionQuery, id string) ([]Version, error) {
	rows, err := q.Query(ctx, versionSelect+` WHERE v.skill_id=$1::text AND v.deleted_at IS NULL ORDER BY v.version DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Version{}
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, rows.Err()
}
func (s *store) ListVersions(ctx context.Context, id string) ([]Version, error) {
	return listVersions(ctx, s.pool, id)
}
func (s *store) ReadFile(ctx context.Context, id, name string) (PackageFile, error) {
	var f PackageFile
	err := s.pool.QueryRow(ctx, `SELECT path,size,sha256,content FROM skill_files WHERE version_id=$1::text AND path=$2`, id, name).Scan(&f.Path, &f.Size, &f.SHA256, &f.Content)
	if errors.Is(err, pgx.ErrNoRows) {
		return PackageFile{}, ErrNotFound
	}
	if err != nil {
		return PackageFile{}, fmt.Errorf("read skill file: %w", err)
	}
	return f, nil
}
func (s *store) UpdateVersion(ctx context.Context, id, versionID, sourceVersionID string, releaseNote *string, p *Package) (Version, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Version{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = capability.Lock(ctx, tx); err != nil {
		return Version{}, err
	}
	var source string
	err = tx.QueryRow(ctx, `SELECT s.source FROM skills s
WHERE s.id=$1::text AND s.deleted_at IS NULL FOR UPDATE`, id).Scan(&source)
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, ErrNotFound
	}
	if err != nil {
		return Version{}, mapStoreError(err)
	}
	if source == "built-in" {
		return Version{}, authorization.ErrForbidden
	}
	current, err := s.editableDraft(ctx, tx, id, versionID)
	if err != nil {
		return Version{}, err
	}
	if sourceVersionID != current.SourceVersionID {
		return Version{}, invalid("draft skill version source cannot change")
	}
	if _, err = tx.Exec(ctx, `SELECT assert_capability_mutable('skill',$1::text,$2::text)`, id, versionID); err != nil {
		return Version{}, capability.Error(err)
	}
	if p == nil {
		if _, err = tx.Exec(ctx, `UPDATE skill_versions SET release_note=$2,updated_by=NULLIF($3,'')::text WHERE id=$1`, versionID, releaseNote, authorization.ActorID(ctx)); err != nil {
			return Version{}, mapStoreError(err)
		}
		current.ReleaseNote = *releaseNote
		return current, tx.Commit(ctx)
	}
	document, err := json.Marshal(p.Document)
	if err != nil {
		return Version{}, err
	}
	issues, err := json.Marshal(p.Issues)
	if err != nil {
		return Version{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE skill_versions
SET source_version_id=NULLIF($3,'')::text, document=$4::jsonb, content_sha256=$5, release_note=COALESCE($6,release_note), issues=$7::jsonb,updated_by=NULLIF($8,'')::text
WHERE id=$2::text AND skill_id=$1::text`, id, versionID, sourceVersionID, document, p.SHA256, releaseNote, issues, authorization.ActorID(ctx)); err != nil {
		return Version{}, mapStoreError(err)
	}
	if err = replacePackageFiles(ctx, tx, versionID, p.Files); err != nil {
		return Version{}, err
	}
	tags, err := json.Marshal(normalizeSkillValues(skillMetadataValues(p.Document.FrontMatter.Metadata["tags"])))
	if err != nil {
		return Version{}, fmt.Errorf("encode skill tags: %w", err)
	}
	if _, err = tx.Exec(ctx, `UPDATE skills SET description=$2,tags=$3::jsonb,updated_by=NULLIF($4,'')::text,updated_at=now() WHERE id=$1::text
AND NOT EXISTS(SELECT 1 FROM skill_versions WHERE skill_id=$1::text AND deleted_at IS NULL AND status='published')`, id, p.Document.FrontMatter.Description, tags, authorization.ActorID(ctx)); err != nil {
		return Version{}, mapStoreError(err)
	}
	v, err := getVersion(ctx, tx, versionID)
	if err != nil {
		return Version{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Version{}, err
	}
	return v, nil
}

func (s *store) editableDraft(ctx context.Context, tx pgx.Tx, skillID, versionID string) (Version, error) {
	current, err := getVersion(ctx, tx, versionID)
	if err != nil {
		return Version{}, err
	}
	if current.SkillID != skillID {
		return Version{}, ErrNotFound
	}
	if current.Status != "draft" {
		return Version{}, invalid("only the latest draft skill version may be edited or published")
	}
	var latestVersionID string
	if err = tx.QueryRow(ctx, `SELECT id::text FROM skill_versions
WHERE skill_id=$1::text AND deleted_at IS NULL ORDER BY version DESC LIMIT 1`, skillID).Scan(&latestVersionID); err != nil {
		return Version{}, err
	}
	if latestVersionID != versionID {
		return Version{}, invalid("only the latest draft skill version may be edited or published")
	}
	latestPublished, err := latestPublishedVersionID(ctx, tx, skillID)
	if err != nil {
		return Version{}, err
	}
	// A first draft produced by Copy may name a version from another skill
	// as provenance. The new skill has no published version of its own yet.
	if latestPublished != "" && current.SourceVersionID != latestPublished {
		return Version{}, invalid("draft skill version is not based on the current published version")
	}
	return current, nil
}

func (s *store) PublishVersion(ctx context.Context, id, versionID, releaseNote, actorID string) (Version, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Version{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = capability.Lock(ctx, tx); err != nil {
		return Version{}, err
	}
	var source string
	err = tx.QueryRow(ctx, `SELECT source FROM skills WHERE id=$1::text AND deleted_at IS NULL FOR UPDATE`, id).Scan(&source)
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, ErrNotFound
	}
	if err != nil {
		return Version{}, err
	}
	if source == "built-in" {
		return Version{}, authorization.ErrForbidden
	}
	v, err := s.editableDraft(ctx, tx, id, versionID)
	if err != nil {
		return Version{}, err
	}
	if strings.TrimSpace(v.Document.Body) == "" {
		return Version{}, invalid("skill instructions are empty")
	}
	candidate, err := requiredSkillVersion(v.Document)
	if err != nil {
		return Version{}, err
	}
	versions, err := listVersions(ctx, tx, id)
	if err != nil {
		return Version{}, err
	}
	for _, previous := range versions {
		if previous.ID == v.ID || previous.Status == "draft" {
			continue
		}
		published, err := requiredSkillVersion(previous.Document)
		if err != nil {
			return Version{}, err
		}
		if !candidate.greaterThan(published) {
			return Version{}, invalid("新版本号必须高于所有已发布和已停用的版本号")
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE skill_versions SET release_note=$2,status='published',published_at=COALESCE(published_at,now()),published_by=NULLIF($3,'')::text,updated_by=NULLIF($3,'')::text WHERE id=$1::text`, versionID, releaseNote, actorID); err != nil {
		return Version{}, mapStoreError(err)
	}
	tags, err := json.Marshal(normalizeSkillValues(skillMetadataValues(v.Document.FrontMatter.Metadata["tags"])))
	if err != nil {
		return Version{}, fmt.Errorf("encode skill tags: %w", err)
	}
	if _, err = tx.Exec(ctx, `UPDATE skills SET description=$2,tags=$3::jsonb,updated_by=NULLIF($4,'')::text,updated_at=now() WHERE id=$1::text`, id, v.Document.FrontMatter.Description, tags, authorization.ActorID(ctx)); err != nil {
		return Version{}, mapStoreError(err)
	}
	v, err = getVersion(ctx, tx, versionID)
	if err != nil {
		return Version{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Version{}, err
	}
	return v, nil
}
func (s *store) DisableVersion(ctx context.Context, id, versionID string) (Version, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE skill_versions v SET status='disabled',updated_by=NULLIF($3,'')::text FROM skills s
 WHERE v.id=$1::text AND v.skill_id=$2::text AND s.id=v.skill_id AND s.source<>'built-in' AND s.deleted_at IS NULL`, versionID, id, authorization.ActorID(ctx))
	if err != nil {
		return Version{}, mapStoreError(err)
	}
	if tag.RowsAffected() == 0 {
		return Version{}, ErrNotFound
	}
	return s.GetVersion(ctx, versionID)
}
func (s *store) DeleteSkill(ctx context.Context, id string) error {
	return s.DeleteVersion(ctx, id, "")
}
func (s *store) UpdateSkill(ctx context.Context, id string, patch SkillPatch) (Skill, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Skill{}, err
	}
	defer tx.Rollback(ctx)
	if err = capability.Lock(ctx, tx); err != nil {
		return Skill{}, err
	}
	if patch.Status != nil {
		var currentStatus string
		if err = tx.QueryRow(ctx, `SELECT status FROM skills WHERE id=$1::text AND deleted_at IS NULL FOR UPDATE`, id).Scan(&currentStatus); err != nil {
			return Skill{}, mapStoreError(err)
		}
		if *patch.Status == "disabled" && currentStatus != "disabled" {
			var referenced bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM capability_reference_sources WHERE target_kind='skill' AND object_id=$1::text AND kind<>'execution')`, id).Scan(&referenced); err != nil {
				return Skill{}, err
			}
			if referenced {
				return Skill{}, &capability.ReferencedError{}
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE skills SET status=$2,updated_by=NULLIF($3,'')::text,updated_at=now() WHERE id=$1::text AND deleted_at IS NULL`, id, *patch.Status, authorization.ActorID(ctx)); err != nil {
			return Skill{}, mapStoreError(err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return Skill{}, err
	}
	return s.GetSkill(ctx, id)
}
func mapStoreError(err error) error {
	if mapped := capability.Error(err); mapped != err {
		return mapped
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23503", "23514", "22P02":
			return invalid("skill references invalid or unavailable data")
		case "23505":
			if pgErr.ConstraintName == "skill_versions_label_unique" {
				return ErrVersionConflict
			}
			return fmt.Errorf("%w: %s", ErrConflict, pgErr.Message)
		}
	}
	return fmt.Errorf("store skill data: %w", err)
}
