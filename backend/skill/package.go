package skill

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	MaxImportBytes      = 16 << 20
	MaxExpandedBytes    = 64 << 20
	MaxPackageFileBytes = 8 << 20
	MaxSkillFileBytes   = 1 << 20
	MaxPackageEntries   = 4096
	MaxImportSkills     = 64
)

type PackageFile struct {
	Path    string `json:"path"`
	Size    int    `json:"size"`
	SHA256  string `json:"sha256"`
	Content []byte `json:"-"`
}

type PackageIssue struct {
	Severity string `json:"severity"`
	Path     string `json:"path"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

type Package struct {
	Root     string         `json:"root"`
	Document ParsedDocument `json:"document"`
	Files    []PackageFile  `json:"files"`
	Issues   []PackageIssue `json:"issues"`
	SHA256   string         `json:"sha256"`
}

func (p Package) HasErrors() bool {
	for _, issue := range p.Issues {
		if issue.Severity == "error" {
			return true
		}
	}
	return false
}

// ParsePackages previews user input without writing files or executing scripts.
// Archive safety errors reject the upload; document errors remain per candidate.
func ParsePackages(filename string, raw []byte) ([]Package, error) {
	if len(raw) == 0 || len(raw) > MaxImportBytes {
		return nil, invalid("skill upload must contain 1 byte to 16 MiB")
	}
	files := make(map[string][]byte)
	entries := make(map[string]bool)
	total := 0
	add := func(name string, mode fs.FileMode, reader io.Reader) error {
		if len(entries) >= MaxPackageEntries {
			return invalid("skill archive exceeds 4096 entries")
		}
		normalized, err := packagePath(name, mode.IsDir())
		if err != nil {
			return err
		}
		key := strings.ToLower(normalized)
		if _, exists := entries[key]; exists {
			return invalid("duplicate or case-conflicting archive path: " + normalized)
		}
		entries[key] = mode.IsDir()
		if !mode.IsRegular() && !mode.IsDir() {
			return invalid("archive links and special files are not supported: " + normalized)
		}
		if mode.IsDir() {
			return nil
		}
		limit := min(MaxPackageFileBytes, MaxExpandedBytes-total)
		data, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
		if err != nil {
			return invalid(fmt.Sprintf("read archive entry %s: %v", normalized, err))
		}
		if len(data) > limit {
			return invalid("skill archive entry or expanded size limit exceeded: " + normalized)
		}
		total += len(data)
		files[normalized] = data
		return nil
	}
	switch {
	case bytes.HasPrefix(raw, []byte("PK\x03\x04")) || bytes.HasPrefix(raw, []byte("PK\x05\x06")):
		archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			return nil, invalid(fmt.Sprintf("invalid ZIP skill archive: %v", err))
		}
		if len(archive.File) > MaxPackageEntries {
			return nil, invalid("skill archive exceeds 4096 entries")
		}
		for _, entry := range archive.File {
			if entry.UncompressedSize64 > MaxPackageFileBytes {
				return nil, invalid("archive entry exceeds 8 MiB: " + entry.Name)
			}
			reader, err := entry.Open()
			if err != nil {
				return nil, invalid(fmt.Sprintf("open ZIP entry: %v", err))
			}
			addErr := add(entry.Name, entry.Mode(), reader)
			closeErr := reader.Close()
			if addErr != nil {
				return nil, addErr
			}
			if closeErr != nil {
				return nil, invalid(fmt.Sprintf("close ZIP entry: %v", closeErr))
			}
		}
	case bytes.HasPrefix(raw, []byte{0x1f, 0x8b}):
		compressed, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, invalid(fmt.Sprintf("invalid gzip skill archive: %v", err))
		}
		defer func() { _ = compressed.Close() }()
		// Count headers and padding too, so empty-entry/PAX bombs cannot evade limits.
		limited := &io.LimitedReader{R: compressed, N: MaxExpandedBytes + 1}
		archive := tar.NewReader(limited)
		for {
			entry, err := archive.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, invalid(fmt.Sprintf("invalid tar skill archive: %v", err))
			}
			if entry.Typeflag != tar.TypeReg && entry.Typeflag != tar.TypeRegA && entry.Typeflag != tar.TypeDir {
				return nil, invalid("tar links and special files are not supported: " + entry.Name)
			}
			if entry.Size > MaxPackageFileBytes {
				return nil, invalid("archive entry exceeds 8 MiB: " + entry.Name)
			}
			if err := add(entry.Name, entry.FileInfo().Mode(), archive); err != nil {
				return nil, err
			}
		}
		// Consume the gzip footer to detect truncation/CRC errors, within the same cap.
		if _, err := io.Copy(io.Discard, limited); err != nil {
			return nil, invalid(fmt.Sprintf("invalid gzip trailer: %v", err))
		}
		if limited.N == 0 {
			return nil, invalid("expanded skill archive exceeds 64 MiB")
		}
	default:
		if path.Base(filename) != "SKILL.md" {
			return nil, invalid("upload SKILL.md, ZIP, .skill (ZIP), or tar.gz")
		}
		if err := add("SKILL.md", 0, bytes.NewReader(raw)); err != nil {
			return nil, err
		}
	}
	for name := range entries {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if dir, exists := entries[parent]; exists && !dir {
				return nil, invalid("archive file is also a parent directory: " + parent)
			}
		}
	}
	return ParsePackageFiles(files)
}

// ParsePackageFiles builds validated packages directly from in-memory files.
// Archive decoding and embedded skill generation share this validation path.
func ParsePackageFiles(files map[string][]byte) ([]Package, error) {
	if len(files) == 0 || len(files) > MaxPackageEntries {
		return nil, invalid("package file count must be between 1 and 4096")
	}
	total := 0
	names := make(map[string]bool, len(files))
	for name, data := range files {
		normalized, err := packagePath(name, false)
		if err != nil || normalized != name {
			return nil, invalid("invalid package file path: " + name)
		}
		key := strings.ToLower(name)
		if names[key] {
			return nil, invalid("case-conflicting package file path: " + name)
		}
		names[key] = true
		total += len(data)
		if len(data) > MaxPackageFileBytes || total > MaxExpandedBytes {
			return nil, invalid("package file or expanded size limit exceeded")
		}
	}
	for name := range files {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if _, exists := files[parent]; exists {
				return nil, invalid("package file is also a parent directory: " + parent)
			}
		}
	}
	return packagesFromFiles(files)
}

func packagePath(name string, directory bool) (string, error) {
	if !utf8.ValidString(name) || len(name) > 1024 || strings.ContainsAny(name, "\\\x00:") || strings.HasPrefix(name, "/") {
		return "", invalid("invalid archive path")
	}
	if directory {
		name = strings.TrimSuffix(name, "/")
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", invalid("archive path must not traverse parent directories")
		}
	}
	normalized := path.Clean(name)
	if normalized == "." && !directory || strings.Count(normalized, "/") >= 16 {
		return "", invalid("archive path is empty or exceeds 16 levels")
	}
	return normalized, nil
}

func packagesFromFiles(files map[string][]byte) ([]Package, error) {
	roots := make([]string, 0)
	for name := range files {
		if path.Base(name) == "SKILL.md" {
			roots = append(roots, path.Dir(name))
		}
	}
	slices.Sort(roots)
	if len(roots) == 0 {
		return nil, invalid("archive does not contain SKILL.md")
	}
	if len(roots) > MaxImportSkills {
		return nil, invalid("archive contains more than 64 skills")
	}
	packages := make([]Package, 0, len(roots))
	for _, root := range roots {
		item := Package{Root: root, Files: []PackageFile{}, Issues: []PackageIssue{}}
		for _, other := range roots {
			if root != other && underRoot(other, root) {
				item.Issues = append(item.Issues, PackageIssue{"error", "SKILL.md", "nested_skill", "nested skill roots are ambiguous"})
			}
		}
		for name, data := range files {
			if !underRoot(name, root) {
				continue
			}
			relative := strings.TrimPrefix(name, root+"/")
			item.Files = append(item.Files, PackageFile{relative, len(data), contentHash(data), data})
		}
		slices.SortFunc(item.Files, func(a, b PackageFile) int { return strings.Compare(a.Path, b.Path) })
		digest := sha256.New()
		for _, file := range item.Files {
			_, _ = fmt.Fprintf(digest, "%s\x00%s\x00", file.Path, file.SHA256)
		}
		item.SHA256 = hex.EncodeToString(digest.Sum(nil))
		document, err := ParseDocument(files[path.Join(root, "SKILL.md")])
		if err != nil {
			item.Issues = append(item.Issues, PackageIssue{"error", "SKILL.md", "invalid_document", err.Error()})
		} else {
			item.Document = document
			if root != "." && path.Base(root) != document.FrontMatter.Name {
				item.Issues = append(item.Issues, PackageIssue{"error", "SKILL.md", "name_mismatch", "name must match the skill directory"})
			}
			if strings.TrimSpace(document.Body) == "" {
				item.Issues = append(item.Issues, PackageIssue{"warning", "SKILL.md", "empty_body", "no instructions; importable but not ready for execution"})
			}
			if document.FrontMatter.AllowedTools != nil {
				item.Issues = append(item.Issues, PackageIssue{"warning", "SKILL.md", "tool_mapping_required", "tool declarations require runtime mapping and never grant permissions"})
			}
			if strings.Count(document.Body, "\n") > 500 {
				item.Issues = append(item.Issues, PackageIssue{"warning", "SKILL.md", "long_body", "consider moving detailed material into references"})
			}
			item.Issues = append(item.Issues, packageReferenceIssues(item)...)
		}
		for _, file := range item.Files {
			if strings.HasPrefix(file.Path, "scripts/") {
				item.Issues = append(item.Issues, PackageIssue{"warning", file.Path, "script_not_executable", "script preserved for reading/export only; execution is unsupported"})
			}
		}
		packages = append(packages, item)
	}
	names := make(map[string]int)
	for _, item := range packages {
		if item.Document.FrontMatter.Name != "" {
			names[item.Document.FrontMatter.Name]++
		}
	}
	for i := range packages {
		if names[packages[i].Document.FrontMatter.Name] > 1 {
			packages[i].Issues = append(packages[i].Issues, PackageIssue{"error", "SKILL.md", "duplicate_name", "multiple skills have the same name"})
		}
	}
	return packages, nil
}

func underRoot(name, root string) bool {
	return root == "." || name == root || strings.HasPrefix(name, root+"/")
}

var localReferencePattern = regexp.MustCompile("\\]\\(([^\\s)]+)\\)|`((?:references|assets|examples|scripts)/[^`]+)`")

func packageReferenceIssues(item Package) []PackageIssue {
	issues := make([]PackageIssue, 0)
	seen := make(map[string]bool)
	for _, match := range localReferencePattern.FindAllStringSubmatch(item.Document.Body, -1) {
		target := match[1]
		if target == "" {
			target = match[2]
		}
		if strings.Contains(target, ":") || strings.HasPrefix(target, "#") {
			continue
		}
		target = strings.SplitN(strings.SplitN(target, "#", 2)[0], "?", 2)[0]
		target = strings.Trim(target, "<>")
		if seen[target] {
			continue
		}
		seen[target] = true
		normalized, err := packagePath(target, false)
		if err != nil {
			issues = append(issues, PackageIssue{"warning", target, "unsafe_reference", "reference cannot be read outside the skill package"})
			continue
		}
		exists := slices.ContainsFunc(item.Files, func(file PackageFile) bool {
			return file.Path == normalized || strings.HasPrefix(file.Path, normalized+"/")
		})
		if !exists {
			issues = append(issues, PackageIssue{"warning", target, "missing_reference", "referenced file is not included in this skill package"})
		}
	}
	return issues
}
