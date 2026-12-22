package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	a "opsseek/backend/engine"
	"opsseek/backend/resource"
	rt "opsseek/backend/tool/repository"
	"path/filepath"
	"strings"
)

func (s *Service) testRepositoryBundle(ctx context.Context, item resource.Resource) error {
	config := item.Config
	backend := strings.ToLower(strings.TrimSpace(s.repositoryStorage.Backend))
	if backend == "" {
		backend = "postgres"
	}
	if backend == "postgresql" {
		backend = "postgres"
	}
	if backend != "local" && backend != "postgres" && backend != "s3" {
		return fmt.Errorf("unsupported repository storage backend %q", backend)
	}
	storageKey := stringValue(config, "storage_key")
	if storageKey == "" {
		return connectorError(CategoryConfiguration, "read Repository Bundle", false, errors.New("Bundle storage key is missing"))
	}
	path := ""
	if backend == "local" && s.repositoryStorage.Root != "" {
		path = filepath.Join(s.repositoryStorage.Root, storageKey)
	}
	in := rt.ConnectionInput{Path: path, StorageBackend: backend, StorageKey: storageKey, S3Endpoint: s.repositoryStorage.Endpoint, S3Bucket: s.repositoryStorage.Bucket, S3Prefix: s.repositoryStorage.Prefix, S3AccessKey: s.repositoryStorage.AccessKey, S3SecretKey: s.repositoryStorage.SecretKey, S3UseSSL: s.repositoryStorage.UseSSL, Postgres: s.postgresPool, Cache: s.repositoryStorage.Cache, TimeoutSeconds: s.repositoryTimeoutSeconds(item)}
	endpoint := stringValue(config, "endpoint")
	branch, commitID := rt.ParseEndpointSelection("Bundle", "", endpoint)
	if endpoint != "" && branch == "" {
		return errors.New("invalid Repository Bundle branch and commit selection")
	}
	if branch == "" {
		_, err := rt.Branches(ctx, in)
		return err
	}
	_, err := rt.ResolveBranchCommit(ctx, in, branch, commitID)
	return err
}
func (s *Service) testRepositoryGit(ctx context.Context, item resource.Resource) error {
	in := rt.ConnectionInput{URL: stringValue(item.Config, "url"), TimeoutSeconds: s.repositoryTimeoutSeconds(item)}
	if reader, ok := s.resources.(secretReader); ok {
		if raw, err := reader.RevealSecret(ctx, item.ID); err == nil && len(raw) > 0 {
			var credential struct{ Username, Password string }
			if json.Unmarshal(raw, &credential) == nil {
				in.Username, in.Password = credential.Username, credential.Password
			}
		}
	}
	endpoint := stringValue(item.Config, "endpoint")
	branch, commitID := rt.ParseEndpointSelection("Git", in.URL, endpoint)
	if endpoint != "" && branch == "" {
		return errors.New("invalid Git Repository branch and commit selection")
	}
	if branch == "" {
		branch = stringValue(item.Config, "default_branch")
	}
	if commitID == "" {
		in.CloneDepth = 20
	}
	return rt.ValidateRepositorySelection(ctx, in, branch, commitID)
}
func (s *Service) resolveRepositoryTools(ctx context.Context, item a.ContextResource, add engineToolAdder, setCleanup func(func() error)) error {
	if strings.EqualFold(strings.TrimSpace(item.Form), "agent") {
		return fmt.Errorf("Repository agent resources must use the MCP provider")
	}
	backend := ""
	if strings.EqualFold(strings.TrimSpace(item.Form), "bundle") {
		backend = s.repositoryStorage.Backend
		if backend == "" {
			backend = "postgres"
		}
	}
	storageKey := stringValue(item.Config, "storage_key")
	path, s3Endpoint, s3Bucket, s3Prefix := "", "", "", ""
	url, branch := "", ""
	if strings.EqualFold(strings.TrimSpace(item.Form), "git") {
		url = stringValue(item.Config, "url")
		endpoint := stringValue(item.Config, "endpoint")
		branch, _ = rt.ParseEndpointSelection("Git", url, endpoint)
		if endpoint != "" && branch == "" {
			return errors.New("invalid Git Repository branch and commit selection")
		}
		if branch == "" {
			branch = stringValue(item.Config, "default_branch")
		}
	}
	if strings.EqualFold(strings.TrimSpace(item.Form), "bundle") {
		endpoint := stringValue(item.Config, "endpoint")
		branch, _ = rt.ParseEndpointSelection("Bundle", "", endpoint)
		if endpoint != "" && branch == "" {
			return errors.New("invalid Repository Bundle branch and commit selection")
		}
		if branch == "" {
			branch = stringValue(item.Config, "default_branch")
		}
		if s.repositoryStorage.Root != "" && backend == "local" && storageKey != "" {
			path = filepath.Join(s.repositoryStorage.Root, storageKey)
		}
		if s.repositoryStorage.Endpoint != "" {
			s3Endpoint = s.repositoryStorage.Endpoint
		}
		if s.repositoryStorage.Bucket != "" {
			s3Bucket = s.repositoryStorage.Bucket
		}
		if s.repositoryStorage.Prefix != "" {
			s3Prefix = s.repositoryStorage.Prefix
		}
	}
	in := rt.ConnectionInput{Path: path, URL: url, Branch: branch, TimeoutSeconds: intValue(item.Config, "timeout_seconds"), StorageBackend: backend, StorageKey: storageKey, S3Endpoint: s3Endpoint, S3Bucket: s3Bucket, S3Prefix: s3Prefix, S3AccessKey: s.repositoryStorage.AccessKey, S3SecretKey: s.repositoryStorage.SecretKey, S3UseSSL: s.repositoryStorage.UseSSL, Postgres: s.postgresPool, Cache: s.repositoryStorage.Cache}
	if item.Binding != nil {
		in.Directory = stringValue(item.Binding, "directory")
		if strings.TrimSpace(in.Directory) == "" {
			in.Directory = stringValue(item.Binding, "path")
		}
		if commitID := stringValue(item.Binding, "commit_id"); commitID != "" {
			in.PinnedRevision = commitID
		} else if revision := stringValue(item.Binding, "revision"); revision != "" {
			in.PinnedRevision = revision
		}
		if branch := stringValue(item.Binding, "branch"); branch != "" {
			in.Branch = branch
		}
	}
	if item.Binding == nil || (stringValue(item.Binding, "revision") == "" && stringValue(item.Binding, "branch") == "" && stringValue(item.Binding, "commit_id") == "") {
		_, revision := rt.ParseEndpointSelection(item.Form, url, stringValue(item.Config, "endpoint"))
		in.PinnedRevision = revision
	}
	secret, configured, err := s.resourceSecret(ctx, item.ID)
	if err != nil {
		return fmt.Errorf("read Repository credential: %w", err)
	}
	if configured {
		var credential struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.Unmarshal(secret, &credential); err != nil {
			return fmt.Errorf("decode Repository credential: %w", err)
		}
		in.Username, in.Password = credential.Username, credential.Password
	}
	snapshot := rt.NewSnapshot(in)
	if setCleanup != nil {
		setCleanup(snapshot.Close)
	}
	register := func(name string, fn func(context.Context, map[string]any) (any, error)) {
		add(name, func(c context.Context, args map[string]any) (a.ToolResult, error) {
			v, e := fn(c, args)
			if e != nil {
				return a.ToolResult{}, fmt.Errorf("%s: %w", name, e)
			}
			return a.ToolResult{Output: v, Untrusted: true}, nil
		})
	}
	for _, t := range rt.ListTools() {
		switch t.Name {
		case "repository_branches":
			register(t.Name, func(c context.Context, _ map[string]any) (any, error) {
				return snapshot.Branches(c)
			})
		case "repository_status":
			register(t.Name, func(c context.Context, _ map[string]any) (any, error) {
				return snapshot.Status(c)
			})
		case "repository_tree":
			register(t.Name, func(c context.Context, a map[string]any) (any, error) {
				limit := int(int64Arg(a, "page_size"))
				if limit <= 0 {
					limit = 1000
				}
				return snapshot.TreePage(c, stringArg(a, "repository_path"), int(int64Arg(a, "start_offset")), limit, stringArg(a, "revision"))
			})
		case "repository_file":
			register(t.Name, func(c context.Context, a map[string]any) (any, error) {
				return snapshot.FileRange(c, stringArg(a, "file_path"), int64Arg(a, "byte_offset"), int64Arg(a, "max_bytes"), stringArg(a, "revision"))
			})
		case "repository_search":
			register(t.Name, func(c context.Context, a map[string]any) (any, error) {
				return snapshot.SearchPage(c, rt.SearchOptions{Pattern: stringArg(a, "search_pattern"), Path: stringArg(a, "repository_path"), Offset: int(int64Arg(a, "start_offset")), Limit: int(int64Arg(a, "page_size")), RegularExpression: boolValueArg(a, "regular_expression"), IgnoreCase: boolValueArg(a, "ignore_case"), Revision: stringArg(a, "revision")})
			})
		case "repository_metadata":
			register(t.Name, func(c context.Context, _ map[string]any) (any, error) {
				return snapshot.Metadata(c)
			})
		}
	}
	return nil
}
func boolValueArg(args map[string]any, key string) bool {
	value, _ := args[key].(bool)
	return value
}
