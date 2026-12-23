package skill

import (
	"time"

	"opsseek/backend/pagination"
)

const Kind = "Skill"

type Skill struct {
	ReferenceCount    int       `json:"reference_count"`
	ID                string    `json:"id"`
	ScopeID           string    `json:"scope_id"`
	Name              string    `json:"name"`
	Description       string    `json:"description"`
	ApplicableObjects string    `json:"objects"`
	SkillVersion      string    `json:"version"`
	Source            string    `json:"source"`
	DefaultVersionID  string    `json:"default_version_id"`
	Tags              []string  `json:"tags"`
	Maintainer        string    `json:"maintainer"`
	Status            string    `json:"status"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
	CreatedBy         string    `json:"created_by,omitempty"`
	UpdatedBy         string    `json:"updated_by,omitempty"`
}

type SkillPage = pagination.PageEnvelope[Skill]

// SkillPatch changes management metadata only. Portable skill content remains
// inside the versioned SKILL.md package.
type SkillPatch struct {
	Status *string
}

// FrontMatter contains portable Agent Skills fields, never Scope or grants.
// Fields preserves extensions; the original SKILL.md is the source of truth.
type FrontMatter struct {
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	License       string            `json:"license,omitempty"`
	Compatibility string            `json:"compatibility,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	AllowedTools  *string           `json:"allowed_tools,omitempty"`
	Fields        map[string]any    `json:"fields"`
}

type ParsedDocument struct {
	FrontMatter   FrontMatter `json:"frontmatter"`
	Body          string      `json:"body"`
	ContentSHA256 string      `json:"content_sha256"`
}

type Version struct {
	ID              string         `json:"id"`
	SkillID         string         `json:"skill_id"`
	SourceVersionID string         `json:"source_version_id,omitempty"`
	Version         int            `json:"version"`
	Document        ParsedDocument `json:"document"`
	ContentSHA256   string         `json:"content_sha256"`
	Origin          string         `json:"origin"`
	ReleaseNote     string         `json:"release_note,omitempty"`
	Issues          []PackageIssue `json:"issues"`
	Files           []PackageFile  `json:"files"`
	Status          string         `json:"status"`
	CreatedBy       *string        `json:"created_by,omitempty"`
	UpdatedBy       *string        `json:"updated_by,omitempty"`
	PublishedBy     *string        `json:"published_by,omitempty"`
	CreatedAt       time.Time      `json:"created_at"`
	PublishedAt     *time.Time     `json:"published_at,omitempty"`
}

type VersionPatch struct {
	SkillID, VersionID, SourceVersionID string
	ReleaseNote                         *string
	Files                               []FileInput
}

type CreateVersionInput struct {
	SkillID         string
	VersionID       string
	SourceVersionID string
	ReleaseNote     string
	Files           []FileInput
	CreatedBy       string
}

type FileInput struct {
	Path    string `json:"path"`
	Content []byte `json:"content"`
}

type ImportSelection struct {
	Root              string   `json:"root"`
	SkillID           string   `json:"skill_id,omitempty"`
	Status            string   `json:"status,omitempty"`
	Name              *string  `json:"name,omitempty"`
	Description       *string  `json:"description,omitempty"`
	License           *string  `json:"license,omitempty"`
	Compatibility     *string  `json:"compatibility,omitempty"`
	AllowedTools      *string  `json:"allowed_tools,omitempty"`
	Version           *string  `json:"version,omitempty"`
	ApplicableObjects []string `json:"objects,omitempty"`
	Tags              []string `json:"tags,omitempty"`
}

type ImportInput struct {
	ScopeID    string
	Filename   string
	Content    []byte
	Selections []ImportSelection
}

type packageImport struct {
	Package         Package
	SkillID         string
	Source          string
	SourceVersionID string
	ReleaseNote     string
	Status          string
}

type Default struct {
	ScopeID        string    `json:"scope_id"`
	SkillID        string    `json:"skill_id"`
	SkillVersionID string    `json:"skill_version_id"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	CreatedBy      string    `json:"created_by,omitempty"`
	UpdatedBy      string    `json:"updated_by,omitempty"`
}
