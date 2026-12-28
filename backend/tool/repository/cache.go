package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// BundleCache keeps materialized PostgreSQL and S3 Bundles on local disk.
// Entries are keyed by the storage object's current version, so an uploaded
// replacement is never served from an older cache entry.
type BundleCache struct {
	root     string
	maxBytes int64

	mu         sync.Mutex
	capacityMu sync.Mutex
	locks      map[string]*bundleCacheLock
	refs       map[string]int
}

type bundleCacheLock struct {
	mu      sync.Mutex
	waiters int
}

type bundleCacheEntry struct {
	path     string
	accessed time.Time
	size     int64
}

func NewBundleCache(root string, maxBytes int64) *BundleCache {
	root = strings.TrimSpace(root)
	if root == "" || maxBytes <= 0 {
		return nil
	}
	return &BundleCache{
		root:     root,
		maxBytes: maxBytes,
		locks:    make(map[string]*bundleCacheLock),
		refs:     make(map[string]int),
	}
}

// Open returns a cached Git repository for an exact Bundle storage version.
func (c *BundleCache) Open(source, version string) (string, func(), bool) {
	if c == nil || strings.TrimSpace(source) == "" || strings.TrimSpace(version) == "" {
		return "", func() {}, false
	}
	entry := c.entryPath(source, version)
	unlock := c.lock(entry)
	defer unlock()
	c.capacityMu.Lock()
	defer c.capacityMu.Unlock()
	if !cacheRepositoryValid(filepath.Join(entry, "repo.git")) {
		return "", func() {}, false
	}
	return c.retain(entry), func() { c.release(entry) }, true
}

// Materialize builds a cache entry when the exact Bundle version is absent.
// When the cache cannot be written or the entry exceeds its capacity, the
// caller still receives a one-request temporary repository.
func (c *BundleCache) Materialize(ctx context.Context, source, version string, populate func(string) error) (string, func(), error) {
	if populate == nil {
		return "", func() {}, errors.New("repository cache populate function is required")
	}
	if c == nil || strings.TrimSpace(source) == "" || strings.TrimSpace(version) == "" {
		return temporaryRepository(populate)
	}
	if err := os.MkdirAll(c.root, 0700); err != nil {
		return temporaryRepository(populate)
	}

	entry := c.entryPath(source, version)
	unlock := c.lock(entry)
	defer unlock()
	c.capacityMu.Lock()
	if cacheRepositoryValid(filepath.Join(entry, "repo.git")) {
		repository := c.retain(entry)
		c.capacityMu.Unlock()
		return repository, func() { c.release(entry) }, nil
	}
	c.capacityMu.Unlock()

	temporary, err := os.MkdirTemp(c.root, ".build-")
	if err != nil {
		return temporaryRepository(populate)
	}
	repositoryRoot := filepath.Join(temporary, "repo.git")
	if err := populate(repositoryRoot); err != nil {
		_ = os.RemoveAll(temporary)
		return "", func() {}, err
	}
	if err := ctx.Err(); err != nil {
		_ = os.RemoveAll(temporary)
		return "", func() {}, err
	}
	size, err := directorySize(temporary)
	if err != nil {
		_ = os.RemoveAll(temporary)
		return "", func() {}, err
	}

	c.capacityMu.Lock()
	defer c.capacityMu.Unlock()
	if cacheRepositoryValid(filepath.Join(entry, "repo.git")) {
		_ = os.RemoveAll(temporary)
		return c.retain(entry), func() { c.release(entry) }, nil
	}
	if !c.reserve(entry, size) {
		return repositoryRoot, func() { _ = os.RemoveAll(temporary) }, nil
	}
	if err := os.MkdirAll(filepath.Dir(entry), 0700); err != nil {
		return repositoryRoot, func() { _ = os.RemoveAll(temporary) }, nil
	}
	if err := os.Rename(temporary, entry); err != nil {
		if cacheRepositoryValid(filepath.Join(entry, "repo.git")) {
			_ = os.RemoveAll(temporary)
			return c.retain(entry), func() { c.release(entry) }, nil
		}
		return repositoryRoot, func() { _ = os.RemoveAll(temporary) }, nil
	}
	c.touch(entry)
	return c.retain(entry), func() { c.release(entry) }, nil
}

func temporaryRepository(populate func(string) error) (string, func(), error) {
	directory, err := os.MkdirTemp("", "opsseek-repository-")
	if err != nil {
		return "", func() {}, err
	}
	repositoryRoot := filepath.Join(directory, "repo.git")
	if err := populate(repositoryRoot); err != nil {
		_ = os.RemoveAll(directory)
		return "", func() {}, err
	}
	return repositoryRoot, func() { _ = os.RemoveAll(directory) }, nil
}

// PromotePostgresDraft reuses an idle draft without disturbing active readers.
// A miss is harmless since the committed Bundle can always be materialized.
func (c *BundleCache) PromotePostgresDraft(draftID, resourceID string, updatedAt time.Time) {
	if c == nil {
		return
	}
	from := c.entryPath("draft", draftID)
	to := c.entryPath(postgresCacheSource(resourceID), updatedAt.UTC().Format(time.RFC3339Nano))
	c.capacityMu.Lock()
	defer c.capacityMu.Unlock()
	c.mu.Lock()
	busy := c.refs[from] > 0 || c.refs[to] > 0
	c.mu.Unlock()
	if busy || !cacheRepositoryValid(filepath.Join(from, "repo.git")) || cacheRepositoryValid(filepath.Join(to, "repo.git")) {
		return
	}
	if os.MkdirAll(filepath.Dir(to), 0700) == nil && os.Rename(from, to) == nil {
		c.touch(to)
	}
}

func postgresCacheSource(key string) string {
	return "postgres\x00" + strings.TrimSpace(key)
}

func (c *BundleCache) entryPath(source, version string) string {
	return filepath.Join(c.root, cacheHash(source), cacheHash(version))
}

func cacheHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func (c *BundleCache) lock(key string) func() {
	c.mu.Lock()
	entry := c.locks[key]
	if entry == nil {
		entry = &bundleCacheLock{}
		c.locks[key] = entry
	}
	entry.waiters++
	c.mu.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		c.mu.Lock()
		entry.waiters--
		if entry.waiters == 0 {
			delete(c.locks, key)
		}
		c.mu.Unlock()
	}
}

func (c *BundleCache) retain(entry string) string {
	c.mu.Lock()
	c.refs[entry]++
	c.mu.Unlock()
	c.touch(entry)
	return filepath.Join(entry, "repo.git")
}

func (c *BundleCache) release(entry string) {
	c.mu.Lock()
	if c.refs[entry] <= 1 {
		delete(c.refs, entry)
	} else {
		c.refs[entry]--
	}
	c.mu.Unlock()
}

func (c *BundleCache) touch(entry string) {
	now := time.Now()
	access := filepath.Join(entry, ".access")
	if err := os.Chtimes(access, now, now); err == nil {
		return
	}
	_ = os.WriteFile(access, nil, 0600)
	_ = os.Chtimes(access, now, now)
}

func (c *BundleCache) reserve(entry string, incoming int64) bool {
	if incoming > c.maxBytes {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, total := c.entriesLocked()
	for _, candidate := range entries {
		if total+incoming <= c.maxBytes {
			break
		}
		if candidate.path == entry || c.refs[candidate.path] > 0 {
			continue
		}
		if err := os.RemoveAll(candidate.path); err == nil {
			total -= candidate.size
		}
	}
	return total+incoming <= c.maxBytes
}

func (c *BundleCache) entriesLocked() ([]bundleCacheEntry, int64) {
	sources, err := os.ReadDir(c.root)
	if err != nil {
		return nil, 0
	}
	entries := make([]bundleCacheEntry, 0)
	var total int64
	for _, source := range sources {
		if !source.IsDir() || strings.HasPrefix(source.Name(), ".") {
			continue
		}
		versions, err := os.ReadDir(filepath.Join(c.root, source.Name()))
		if err != nil {
			continue
		}
		for _, version := range versions {
			if !version.IsDir() {
				continue
			}
			path := filepath.Join(c.root, source.Name(), version.Name())
			if !cacheRepositoryValid(filepath.Join(path, "repo.git")) {
				continue
			}
			size, err := directorySize(path)
			if err != nil {
				continue
			}
			accessed := cacheAccessedAt(path)
			entries = append(entries, bundleCacheEntry{path: path, accessed: accessed, size: size})
			total += size
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].accessed.Before(entries[j].accessed)
	})
	return entries, total
}

func cacheRepositoryValid(path string) bool {
	info, err := os.Stat(filepath.Join(path, "HEAD"))
	return err == nil && !info.IsDir()
}

func cacheAccessedAt(entry string) time.Time {
	if info, err := os.Stat(filepath.Join(entry, ".access")); err == nil {
		return info.ModTime()
	}
	if info, err := os.Stat(entry); err == nil {
		return info.ModTime()
	}
	return time.Time{}
}

func directorySize(root string) (int64, error) {
	var size int64
	err := filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			size += info.Size()
		}
		return nil
	})
	return size, err
}
