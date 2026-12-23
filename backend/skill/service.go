package skill

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"gopkg.in/yaml.v3"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/resource"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type ResourceReader interface {
	Get(context.Context, string) (resource.Resource, error)
	GetMetadataMany(context.Context, []string) ([]resource.Resource, error)
}
type Service struct {
	store     Store
	resources ResourceReader
	catalog   SkillReader
}

func NewService(store Store, catalog SkillReader, resources ResourceReader) *Service {
	return &Service{store: store, catalog: catalog, resources: resources}
}
func (s *Service) ListSkills(ctx context.Context, scopeID string) ([]Skill, error) {
	scopeID = strings.TrimSpace(scopeID)
	if s.catalog == nil || scopeID == "" || !allowsScope(ctx, scopeID) {
		return nil, authorization.ErrForbidden
	}
	return s.catalog.ListSkills(ctx, scopeID)
}

func (s *Service) ListSkillsPage(ctx context.Context, scopeID, query string, tags []string, page, pageSize int) (SkillPage, error) {
	scopeID = strings.TrimSpace(scopeID)
	if s.catalog == nil || scopeID == "" || !allowsScope(ctx, scopeID) {
		return SkillPage{}, authorization.ErrForbidden
	}
	catalog, ok := s.catalog.(PagedSkillReader)
	if !ok {
		return SkillPage{}, invalid("paged skill catalog is unavailable")
	}
	return catalog.ListSkillsPage(ctx, scopeID, query, tags, page, pageSize)
}
func (s *Service) Preview(ctx context.Context, input ImportInput) ([]Package, error) {
	if input.ScopeID == "" || !allowsScope(ctx, input.ScopeID) {
		return nil, authorization.ErrForbidden
	}
	return ParsePackages(input.Filename, input.Content)
}
func (s *Service) Import(ctx context.Context, actorID string, input ImportInput) ([]Version, error) {
	candidates, err := s.Preview(ctx, input)
	if err != nil {
		return nil, err
	}
	if len(input.Selections) == 0 || len(input.Selections) > MaxImportSkills {
		return nil, invalid("select between 1 and 64 skills")
	}
	selected := make([]packageImport, 0, len(input.Selections))
	roots := map[string]bool{}
	targets := map[string]bool{}
	for _, selection := range input.Selections {
		i := slices.IndexFunc(candidates, func(p Package) bool { return p.Root == selection.Root })
		if i < 0 || roots[selection.Root] {
			return nil, invalid("invalid or repeated skill selection")
		}
		roots[selection.Root] = true
		p := candidates[i]
		if p.HasErrors() {
			return nil, invalid("selected skill has validation errors: " + selection.Root)
		}
		if err := validateUserSkillName(p.Document.FrontMatter.Name); err != nil {
			return nil, err
		}
		if selection.SkillID != "" {
			item, err := s.mutableSkill(ctx, selection.SkillID)
			if err != nil {
				return nil, err
			}
			if item.ScopeID != input.ScopeID {
				return nil, authorization.ErrForbidden
			}
			if targets[item.ID] {
				return nil, invalid("cannot update a skill twice in one import")
			}
			targets[item.ID] = true
		}
		p, err = applyImportSelection(p, selection)
		if err != nil {
			return nil, err
		}
		if _, err = packageSkillVersion(p); err != nil {
			return nil, err
		}
		status := strings.TrimSpace(selection.Status)
		if status != "" && status != "active" && status != "disabled" {
			return nil, invalid("skill status must be active or disabled")
		}
		selected = append(selected, packageImport{Package: p, SkillID: selection.SkillID, Status: status})
	}
	return s.store.Import(ctx, input.ScopeID, actorID, path.Base(input.Filename), selected)
}

func applyImportSelection(pkg Package, selection ImportSelection) (Package, error) {
	files := make(map[string][]byte, len(pkg.Files))
	for _, file := range pkg.Files {
		files[file.Path] = file.Content
	}
	raw, ok := files["SKILL.md"]
	if !ok {
		return Package{}, invalid("selected skill does not contain SKILL.md")
	}
	document, err := ParseDocument(raw)
	if err != nil {
		return Package{}, err
	}
	fields := document.FrontMatter.Fields
	metadata := map[string]any{}
	if existing, ok := fields["metadata"].(map[string]any); ok {
		for key, value := range existing {
			metadata[key] = value
		}
	}
	if selection.ApplicableObjects != nil {
		metadata["objects"] = strings.Join(normalizeSkillValues(selection.ApplicableObjects), ", ")
	}
	if selection.Tags != nil {
		metadata["tags"] = strings.Join(normalizeSkillValues(selection.Tags), ", ")
	}
	if selection.Name != nil {
		if displayName := strings.TrimSpace(*selection.Name); displayName != "" {
			metadata["display"] = displayName
		} else {
			delete(metadata, "display")
		}
	}
	if selection.Description != nil {
		fields["description"] = strings.TrimSpace(*selection.Description)
	}
	if selection.Compatibility != nil {
		fields["compatibility"] = strings.TrimSpace(*selection.Compatibility)
	} else if _, exists := fields["compatibility"]; !exists {
		fields["compatibility"] = ""
	}
	if selection.License != nil {
		fields["license"] = strings.TrimSpace(*selection.License)
	} else if _, exists := fields["license"]; !exists {
		fields["license"] = "MIT"
	}
	if selection.AllowedTools != nil {
		fields["allowed-tools"] = strings.TrimSpace(*selection.AllowedTools)
	} else if _, exists := fields["allowed-tools"]; !exists {
		fields["allowed-tools"] = ""
	}
	if selection.Version != nil {
		metadata["version"] = strings.TrimSpace(*selection.Version)
	}
	if len(metadata) > 0 {
		fields["metadata"] = metadata
	} else {
		delete(fields, "metadata")
	}
	encoded, err := yaml.Marshal(fields)
	if err != nil {
		return Package{}, invalid("unable to encode SKILL.md fields")
	}
	updated := []byte("---\n" + string(encoded) + "---\n" + document.Body)
	files["SKILL.md"] = updated
	rooted := make(map[string][]byte, len(files))
	for name, content := range files {
		rooted[path.Join(pkg.Root, name)] = content
	}
	packages, err := packagesFromFiles(rooted)
	if err != nil {
		return Package{}, err
	}
	if len(packages) != 1 {
		return Package{}, invalid("selected skill package is invalid")
	}
	return packages[0], nil
}

func skillMetadataValues(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；'
	})
}

func normalizeSkillValues(values []string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}

var skillVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

type skillVersion [3]uint64

func parseSkillVersion(value string) (skillVersion, error) {
	value = strings.TrimSpace(value)
	match := skillVersionPattern.FindStringSubmatch(value)
	if match == nil {
		return skillVersion{}, invalid("metadata.version must use MAJOR.MINOR.PATCH, for example 1.2.3")
	}
	var version skillVersion
	for index := range version {
		part, err := strconv.ParseUint(match[index+1], 10, 64)
		if err != nil {
			return skillVersion{}, invalid("metadata.version contains an unsupported number")
		}
		version[index] = part
	}
	return version, nil
}

func packageSkillVersion(p Package) (skillVersion, error) {
	return parseSkillVersion(p.Document.FrontMatter.Metadata["version"])
}

func requiredSkillVersion(document ParsedDocument) (skillVersion, error) {
	return parseSkillVersion(document.FrontMatter.Metadata["version"])
}

func (v skillVersion) greaterThan(other skillVersion) bool {
	for index := range v {
		if v[index] != other[index] {
			return v[index] > other[index]
		}
	}
	return false
}

func publishedSkillVersion(version Version) (skillVersion, error) {
	value := strings.TrimSpace(version.Document.FrontMatter.Metadata["version"])
	if value == "" {
		return skillVersion{0, 0, uint64(version.Version)}, nil
	}
	return parseSkillVersion(value)
}

func (s *Service) CreateVersion(ctx context.Context, actorID string, input CreateVersionInput) (Version, error) {
	item, err := s.mutableSkill(ctx, input.SkillID)
	if err != nil {
		return Version{}, err
	}
	p, err := packageFromInput(input.Files)
	if err != nil {
		return Version{}, err
	}
	if p.Document.FrontMatter.Name != item.ID {
		return Version{}, invalid("skill name is immutable; copy the skill to create a new name")
	}
	if err = validateUserSkillName(p.Document.FrontMatter.Name); err != nil {
		return Version{}, err
	}
	if _, err = packageSkillVersion(p); err != nil {
		return Version{}, err
	}
	input.SourceVersionID = strings.TrimSpace(input.SourceVersionID)
	if input.SourceVersionID != "" {
		base, err := s.GetVersion(ctx, input.SourceVersionID)
		if err != nil {
			return Version{}, err
		}
		if base.SkillID != item.ID {
			return Version{}, invalid("source version must belong to the skill")
		}
	}
	versions, err := s.store.Import(ctx, item.ScopeID, actorID, "editor", []packageImport{{Package: p, SkillID: item.ID, SourceVersionID: input.SourceVersionID, ReleaseNote: strings.TrimSpace(input.ReleaseNote)}})
	if err != nil {
		return Version{}, err
	}
	return versions[0], nil
}
func (s *Service) UpdateVersion(ctx context.Context, actorID string, input VersionPatch) (Version, error) {
	item, err := s.mutableSkill(ctx, input.SkillID)
	if err != nil {
		return Version{}, err
	}
	if strings.TrimSpace(input.VersionID) == "" {
		return Version{}, invalid("version_id is required")
	}
	input.SourceVersionID = strings.TrimSpace(input.SourceVersionID)
	if input.SourceVersionID == strings.TrimSpace(input.VersionID) {
		return Version{}, invalid("a draft version cannot reference itself")
	}
	current, err := s.GetVersion(ctx, input.VersionID)
	if err != nil {
		return Version{}, err
	}
	if current.SkillID != item.ID {
		return Version{}, ErrNotFound
	}
	if current.Status != "draft" {
		return Version{}, invalid("only draft skill versions may be edited")
	}
	if input.SourceVersionID != "" && input.SourceVersionID != current.SourceVersionID {
		return Version{}, invalid("draft skill version source cannot change")
	}
	input.SourceVersionID = current.SourceVersionID
	if input.ReleaseNote != nil {
		v := strings.TrimSpace(*input.ReleaseNote)
		input.ReleaseNote = &v
	}
	if input.Files == nil {
		if input.ReleaseNote == nil {
			return Version{}, invalid("no changes supplied")
		}
		return s.store.UpdateVersion(ctx, item.ID, input.VersionID, input.SourceVersionID, input.ReleaseNote, nil)
	}
	p, err := packageFromInput(input.Files)
	if err != nil {
		return Version{}, err
	}
	if p.Document.FrontMatter.Name != item.ID {
		return Version{}, invalid("skill name is immutable; copy the skill to create a new name")
	}
	if err = validateUserSkillName(p.Document.FrontMatter.Name); err != nil {
		return Version{}, err
	}
	if _, err = packageSkillVersion(p); err != nil {
		return Version{}, err
	}
	return s.store.UpdateVersion(ctx, item.ID, strings.TrimSpace(input.VersionID), input.SourceVersionID, input.ReleaseNote, &p)
}
func packageFromInput(input []FileInput) (Package, error) {
	if len(input) == 0 || len(input) > MaxPackageEntries {
		return Package{}, invalid("invalid skill file count")
	}
	files := map[string][]byte{}
	seen := map[string]bool{}
	total := 0
	for _, file := range input {
		name, err := packagePath(file.Path, false)
		if err != nil {
			return Package{}, err
		}
		if name != file.Path || seen[strings.ToLower(name)] {
			return Package{}, invalid("skill file paths must be canonical and unique")
		}
		seen[strings.ToLower(name)] = true
		total += len(file.Content)
		if len(file.Content) > MaxPackageFileBytes || total > MaxExpandedBytes {
			return Package{}, invalid("skill package exceeds file or total size limit")
		}
		files[name] = file.Content
	}
	for name := range files {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if _, exists := files[parent]; exists {
				return Package{}, invalid("skill file is also a parent directory")
			}
		}
	}
	document, err := ParseDocument(files["SKILL.md"])
	if err != nil {
		return Package{}, err
	}
	fields := document.FrontMatter.Fields
	changed := false
	if _, exists := fields["license"]; !exists {
		fields["license"] = "MIT"
		changed = true
	}
	if _, exists := fields["allowed-tools"]; !exists {
		fields["allowed-tools"] = ""
		changed = true
	}
	if changed {
		encoded, err := yaml.Marshal(fields)
		if err != nil {
			return Package{}, invalid("unable to encode SKILL.md fields")
		}
		files["SKILL.md"] = []byte("---\n" + string(encoded) + "---\n" + document.Body)
		total = 0
		for _, content := range files {
			if len(content) > MaxPackageFileBytes {
				return Package{}, invalid("skill package exceeds file or total size limit")
			}
			total += len(content)
		}
		if total > MaxExpandedBytes {
			return Package{}, invalid("skill package exceeds file or total size limit")
		}
	}
	packages, err := packagesFromFiles(files)
	if err != nil {
		return Package{}, err
	}
	if len(packages) != 1 || packages[0].Root != "." || packages[0].HasErrors() {
		return Package{}, invalid("version must contain one valid SKILL.md at its root")
	}
	return packages[0], nil
}
func (s *Service) ListVersions(ctx context.Context, id string) ([]Version, error) {
	item, err := s.skill(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.store.ListVersions(ctx, item.ID)
}
func (s *Service) GetVersion(ctx context.Context, id string) (Version, error) {
	v, err := s.store.GetVersion(ctx, id)
	if err != nil {
		return Version{}, err
	}
	if _, err = s.skill(ctx, v.SkillID); err != nil {
		return Version{}, err
	}
	return v, nil
}
func (s *Service) ReadFile(ctx context.Context, versionID, name string) (PackageFile, error) {
	if _, err := s.GetVersion(ctx, versionID); err != nil {
		return PackageFile{}, err
	}
	normalized, err := packagePath(name, false)
	if err != nil || name != normalized {
		return PackageFile{}, invalid("invalid skill file path")
	}
	return s.store.ReadFile(ctx, versionID, name)
}
func (s *Service) Export(ctx context.Context, versionID string) (string, []byte, error) {
	v, err := s.GetVersion(ctx, versionID)
	if err != nil {
		return "", nil, err
	}
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for _, f := range v.Files {
		file, err := s.store.ReadFile(ctx, v.ID, f.Path)
		if err != nil {
			return "", nil, err
		}
		entry, err := writer.Create(v.Document.FrontMatter.Name + "/" + file.Path)
		if err != nil {
			return "", nil, err
		}
		if _, err = entry.Write(file.Content); err != nil {
			return "", nil, err
		}
	}
	if err = writer.Close(); err != nil {
		return "", nil, err
	}
	return v.Document.FrontMatter.Name + ".zip", buf.Bytes(), nil
}
func (s *Service) Copy(ctx context.Context, actorID, versionID, scopeID, name string) (Version, error) {
	if scopeID == "" || !allowsScope(ctx, scopeID) {
		return Version{}, authorization.ErrForbidden
	}
	if err := validateUserSkillName(name); err != nil {
		return Version{}, err
	}
	v, err := s.GetVersion(ctx, versionID)
	if err != nil {
		return Version{}, err
	}
	files := make([]FileInput, 0, len(v.Files))
	for _, meta := range v.Files {
		f, err := s.store.ReadFile(ctx, versionID, meta.Path)
		if err != nil {
			return Version{}, err
		}
		files = append(files, FileInput{Path: f.Path, Content: f.Content})
	}
	p, err := packageFromInput(files)
	if err != nil {
		return Version{}, err
	}
	p, err = renamePackage(p, name)
	if err != nil {
		return Version{}, err
	}
	if _, err = packageSkillVersion(p); err != nil {
		return Version{}, err
	}
	versions, err := s.store.Import(ctx, scopeID, actorID, "copy:"+v.ID, []packageImport{{Package: p, Source: "user", SourceVersionID: v.ID}})
	if err != nil {
		return Version{}, err
	}
	return versions[0], nil
}
func (s *Service) Publish(ctx context.Context, actorID, id, versionID, releaseNote string) (Version, error) {
	releaseNote = strings.TrimSpace(releaseNote)
	if utf8.RuneCountInString(releaseNote) > 2000 {
		return Version{}, invalid("release_note must not exceed 2000 characters")
	}
	if _, err := s.mutableSkill(ctx, id); err != nil {
		return Version{}, err
	}
	version, err := s.GetVersion(ctx, versionID)
	if err != nil {
		return Version{}, err
	}
	if version.SkillID != id || version.Status != "draft" {
		return Version{}, invalid("only draft skill versions may be published")
	}
	candidate, err := requiredSkillVersion(version.Document)
	if err != nil {
		return Version{}, err
	}
	versions, err := s.store.ListVersions(ctx, id)
	if err != nil {
		return Version{}, err
	}
	for _, previous := range versions {
		if previous.ID == version.ID || previous.Status != "published" {
			continue
		}
		published, err := publishedSkillVersion(previous)
		if err != nil {
			return Version{}, err
		}
		if candidate != published && !candidate.greaterThan(published) {
			return Version{}, invalid("metadata.version must be greater than every published skill version")
		}
	}
	return s.store.PublishVersion(ctx, id, versionID, strings.TrimSpace(releaseNote), strings.TrimSpace(actorID))
}
func (s *Service) Disable(ctx context.Context, id, versionID string) (Version, error) {
	if _, err := s.mutableSkill(ctx, id); err != nil {
		return Version{}, err
	}
	return s.store.DisableVersion(ctx, id, versionID)
}
func (s *Service) Delete(ctx context.Context, id string) error {
	if _, err := s.mutableSkill(ctx, id); err != nil {
		return err
	}
	return s.store.DeleteSkill(ctx, id)
}
func (s *Service) Update(ctx context.Context, id string, patch SkillPatch) (Skill, error) {
	item, err := s.mutableSkill(ctx, id)
	if err != nil {
		return Skill{}, err
	}
	if patch.Status != nil {
		status := strings.TrimSpace(*patch.Status)
		if status != "active" && status != "disabled" {
			return Skill{}, invalid("skill status is invalid")
		}
		patch.Status = &status
	}
	if patch.Status == nil {
		return item, nil
	}
	return s.store.UpdateSkill(ctx, item.ID, patch)
}

func validateUserSkillName(name string) error {
	name = strings.TrimSpace(name)
	if !skillNamePattern.MatchString(name) || len(name) > 64 {
		return invalid("skill name must use 1–64 lowercase letters, digits or single internal hyphens")
	}
	if strings.HasSuffix(name, "-builtin") {
		return invalid("only built-in skills may use the -builtin suffix")
	}
	return nil
}

func renamePackage(pkg Package, name string) (Package, error) {
	files := make([]FileInput, 0, len(pkg.Files))
	for _, file := range pkg.Files {
		content := file.Content
		if file.Path == "SKILL.md" {
			document, err := ParseDocument(content)
			if err != nil {
				return Package{}, err
			}
			document.FrontMatter.Fields["name"] = name
			encoded, err := yaml.Marshal(document.FrontMatter.Fields)
			if err != nil {
				return Package{}, invalid("unable to encode SKILL.md fields")
			}
			content = []byte("---\n" + string(encoded) + "---\n" + document.Body)
		}
		files = append(files, FileInput{Path: file.Path, Content: content})
	}
	return packageFromInput(files)
}
func (s *Service) SetDefault(ctx context.Context, actorID, scopeID, id, versionID string) (Default, error) {
	if scopeID == "" || !allowsScope(ctx, scopeID) {
		return Default{}, authorization.ErrForbidden
	}
	v, err := s.GetVersion(ctx, versionID)
	if err != nil {
		return Default{}, err
	}
	if v.SkillID != id || v.Status != "published" {
		return Default{}, invalid("default version must be published and belong to the skill")
	}
	return s.store.SetDefault(ctx, Default{ScopeID: scopeID, SkillID: id, SkillVersionID: versionID}, actorID)
}
func (s *Service) Resolve(ctx context.Context, scopeID, id, versionID string) (Version, error) {
	if scopeID == "" || !allowsScope(ctx, scopeID) {
		return Version{}, authorization.ErrForbidden
	}
	if versionID == "" && id != "" {
		item, err := s.visibleSkill(ctx, scopeID, id)
		if err != nil {
			return Version{}, err
		}
		versionID = item.DefaultVersionID
		if versionID == "" {
			return Version{}, ErrNotFound
		}
	} else if versionID == "" {
		binding, err := s.store.ResolveDefault(ctx, scopeID)
		if err != nil {
			return Version{}, err
		}
		versionID = binding.SkillVersionID
	}
	v, err := s.store.GetVersion(ctx, versionID)
	if err != nil {
		return Version{}, err
	}
	if id != "" && v.SkillID != id {
		return Version{}, ErrNotFound
	}
	item, err := s.visibleSkill(ctx, scopeID, v.SkillID)
	if err != nil {
		return Version{}, err
	}
	if v.Status != "published" || item.Status != "active" {
		return Version{}, invalid("skill version is not available")
	}
	if item.Source != "built-in" && !authorization.CapabilityAllowed(ctx, authorization.SkillExecute, scopeID) {
		return Version{}, authorization.ErrForbidden
	}
	// Visibility from the execution scope is independent of management permission.
	visible, err := s.catalog.ListSkills(ctx, scopeID)
	if err != nil {
		return Version{}, err
	}
	if !slices.ContainsFunc(visible, func(s Skill) bool { return s.ID == v.SkillID }) {
		return Version{}, authorization.ErrForbidden
	}
	return v, nil
}

func (s *Service) visibleSkill(ctx context.Context, scopeID, id string) (Skill, error) {
	if s.catalog == nil || strings.TrimSpace(id) == "" {
		return Skill{}, invalid("skill_id is required")
	}
	items, err := s.catalog.ListSkills(ctx, scopeID)
	if err != nil {
		return Skill{}, err
	}
	for _, item := range items {
		if item.ID == id {
			return item, nil
		}
	}
	return Skill{}, authorization.ErrForbidden
}
func (s *Service) ResolvePlan(ctx context.Context, scopeID, id, versionID string) (engine.ExecutionPlan, error) {
	v, err := s.Resolve(ctx, scopeID, id, versionID)
	if err != nil {
		return engine.ExecutionPlan{}, err
	}
	return executionPlan(v), nil
}

func executionPlan(v Version) engine.ExecutionPlan {
	fm := v.Document.FrontMatter
	tools := []string(nil)
	if fm.AllowedTools != nil {
		tools = strings.Fields(*fm.AllowedTools)
	}
	return engine.ExecutionPlan{SourceSkillID: v.SkillID, SourceVersionID: v.ID, ContentSHA256: v.ContentSHA256, Name: fm.Name, Description: fm.Description, Instruction: v.Document.Body, ToolHints: tools}
}

// ResolveBuiltinPlan resolves only a trusted, visible platform skill by name.
func (s *Service) ResolveBuiltinPlan(ctx context.Context, scopeID, name string) (engine.ExecutionPlan, error) {
	scopeID, name = strings.TrimSpace(scopeID), strings.TrimSpace(name)
	if scopeID == "" || name == "" || !allowsScope(ctx, scopeID) {
		return engine.ExecutionPlan{}, authorization.ErrForbidden
	}
	finder, ok := s.catalog.(builtinSkillFinder)
	if !ok {
		return engine.ExecutionPlan{}, fmt.Errorf("built-in skill lookup is unavailable")
	}
	item, err := finder.FindBuiltin(ctx, scopeID, name)
	if err != nil {
		return engine.ExecutionPlan{}, err
	}
	if item.Source != "built-in" || item.Status != "active" || item.DefaultVersionID == "" {
		return engine.ExecutionPlan{}, ErrNotFound
	}
	v, err := s.store.GetVersion(ctx, item.DefaultVersionID)
	if err != nil {
		return engine.ExecutionPlan{}, err
	}
	if v.SkillID != item.ID || v.Status != "published" {
		return engine.ExecutionPlan{}, ErrNotFound
	}
	return executionPlan(v), nil
}

func (s *Service) ResolveBuiltinPlanVersion(ctx context.Context, scopeID, name, versionID string) (engine.ExecutionPlan, error) {
	scopeID, name, versionID = strings.TrimSpace(scopeID), strings.TrimSpace(name), strings.TrimSpace(versionID)
	if scopeID == "" || name == "" || versionID == "" || !allowsScope(ctx, scopeID) {
		return engine.ExecutionPlan{}, authorization.ErrForbidden
	}
	finder, ok := s.catalog.(builtinSkillFinder)
	if !ok {
		return engine.ExecutionPlan{}, fmt.Errorf("built-in skill lookup is unavailable")
	}
	item, err := finder.FindBuiltin(ctx, scopeID, name)
	if err != nil {
		return engine.ExecutionPlan{}, err
	}
	v, err := s.store.GetVersion(ctx, versionID)
	if err != nil {
		return engine.ExecutionPlan{}, err
	}
	if item.Source != "built-in" || item.Status != "active" || v.SkillID != item.ID || v.Status != "published" {
		return engine.ExecutionPlan{}, ErrNotFound
	}
	return executionPlan(v), nil
}
func (s *Service) ValidateTarget(ctx context.Context, v Version, id string) (resource.Resource, error) {
	if id == "" {
		return resource.Resource{}, invalid("target_resource_id is required")
	}
	if s.resources == nil {
		return resource.Resource{}, fmt.Errorf("resource reader unavailable")
	}
	item, err := s.resources.Get(ctx, id)
	if err != nil {
		return resource.Resource{}, err
	}
	if filter, ok := authorization.ResourceFilterFromContext(ctx); ok && !filter.Allows(item.ScopeID, item.ID) {
		return resource.Resource{}, authorization.ErrForbidden
	}
	return item, nil
}
func (s *Service) skill(ctx context.Context, id string) (Skill, error) {
	if s.catalog == nil || strings.TrimSpace(id) == "" {
		return Skill{}, invalid("skill_id is required")
	}
	item, err := s.catalog.GetSkill(ctx, id)
	if err != nil {
		return Skill{}, err
	}
	if !allowsScope(ctx, item.ScopeID) {
		return Skill{}, authorization.ErrForbidden
	}
	return item, nil
}
func (s *Service) mutableSkill(ctx context.Context, id string) (Skill, error) {
	item, err := s.skill(ctx, id)
	if err != nil {
		return Skill{}, err
	}
	if item.Source == "built-in" {
		return Skill{}, authorization.ErrForbidden
	}
	return item, nil
}
func allowsScope(ctx context.Context, id string) bool {
	filter, ok := authorization.ScopeFilterFromContext(ctx)
	return !ok || filter.Allows(id)
}
