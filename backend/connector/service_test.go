package connector

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opsseek/backend/engine"
	"opsseek/backend/resource"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

type stubResourceReader struct {
	item   resource.Resource
	err    error
	secret []byte
}

type contextResourceReader struct{ item engine.ContextResource }

func (r contextResourceReader) Get(context.Context, string) (engine.ContextResource, error) {
	return r.item, nil
}

func TestRepositoryContextProviderRegistersReadToolsForGitAndBundle(t *testing.T) {
	for _, form := range []string{"git", "bundle"} {
		t.Run(form, func(t *testing.T) {
			config := map[string]any{"url": "https://example.test/repo.git", "default_branch": "main"}
			if form == "bundle" {
				config = map[string]any{"storage_key": "bundle-1"}
			}
			service := NewService(NewRegistry(), stubResourceReader{item: resource.Resource{
				ID: "repository-1", Kind: "Repository", Form: form, Config: config,
			}, secret: []byte(`{}`)}, nil, DefaultLimits())
			service.SetRepositoryStorage(RepositoryStorageConfig{Backend: "postgres"})
			resolver := engine.NewResourceContextResolver(
				contextResourceReader{item: engine.ContextResource{ID: "repository-1", Kind: "Repository", Name: "git", Form: form, Config: config}},
				service.EngineProvider(),
			)
			resolved, err := resolver.Resolve(context.Background(), engine.ContextRequest{ResourceIDs: []string{"repository-1"}})
			if err != nil {
				t.Fatalf("Resolve() error = %v", err)
			}
			found := map[string]bool{}
			for _, tool := range resolved.Tools {
				switch tool.Name {
				case "repository_tree", "repository_file":
					if !strings.Contains(tool.Description, "next_offset") || !strings.Contains(tool.Description, "done=true") {
						t.Errorf("%s description does not explain completion: %q", tool.Name, tool.Description)
					}
				case "repository_search":
					if !strings.Contains(tool.Description, "next_offset") || !strings.Contains(tool.Description, "complete=true") {
						t.Errorf("repository_search description does not explain completeness: %q", tool.Description)
					}
				}
				found[tool.Name] = true
				var schema map[string]any
				if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
					t.Fatalf("decode %s schema: %v", tool.Name, err)
				}
				properties, _ := schema["properties"].(map[string]any)
				for propertyName, rawProperty := range properties {
					property, _ := rawProperty.(map[string]any)
					if strings.TrimSpace(stringValue(property, "description")) == "" {
						t.Errorf("%s.%s has no model-facing description", tool.Name, propertyName)
					}
				}
			}
			for _, name := range []string{"repository_tree", "repository_file", "repository_search"} {
				if !found[name] {
					t.Errorf("%s form did not register %s; tools=%v", form, name, resolved.Tools)
				}
			}
			for _, tool := range resolved.Tools {
				if tool.Name != "repository_search" {
					continue
				}
				var schema map[string]any
				if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
					t.Fatal(err)
				}
				properties := schema["properties"].(map[string]any)
				for _, key := range []string{"search_pattern", "repository_path", "start_offset", "page_size", "regular_expression", "ignore_case"} {
					property, ok := properties[key].(map[string]any)
					if !ok || strings.TrimSpace(stringValue(property, "description")) == "" {
						t.Errorf("repository_search.%s must have a meaningful documented schema", key)
					}
				}
				for _, ambiguous := range []string{"query", "path", "offset", "limit"} {
					if _, ok := properties[ambiguous]; ok {
						t.Errorf("repository_search should use semantic parameter names, found %q", ambiguous)
					}
				}
			}
		})
	}
}

func TestKnowledgeConnectionDraftAndPersistedCheck(t *testing.T) {
	cfg := map[string]any{"source_type": "dify", "base_url": "https://example.org"}
	item := resource.Resource{ID: "kb", Kind: "KnowledgeBase", Form: "Direct", Config: cfg, CredentialConfigured: true}
	checks := &memoryCheckStore{}
	service := NewService(NewRegistry(), stubResourceReader{item: item, secret: []byte(`{"api_key":"key"}`)}, checks, DefaultLimits())
	service.CheckKnowledge = func(_ context.Context, item resource.Resource, fields map[string]any) error {
		if (fields["api_key"] == "key") != (item.Config["base_url"] == cfg["base_url"]) {
			return errors.New("wrong credential")
		}
		return nil
	}
	draft := ResourceDraft{ID: item.ID, Kind: item.Kind, Form: item.Form, Config: map[string]any{"source_type": "dify", "base_url": "https://other.example.org"}}
	if err := service.TestResourceDraft(t.Context(), draft); err != nil || len(checks.checks) != 0 {
		t.Fatalf("draft %v", err)
	}
	result, err := service.Test(t.Context(), "actor", item.ID)
	if err != nil || result.Status != "succeeded" || len(checks.checks) != 1 {
		t.Fatalf("saved %+v %v", result, err)
	}
}

func (r stubResourceReader) Get(context.Context, string) (resource.Resource, error) {
	return r.item, r.err
}
func (r stubResourceReader) RevealSecret(context.Context, string) ([]byte, error) {
	return append([]byte(nil), r.secret...), nil
}

type memoryCheckStore struct {
	mu     sync.Mutex
	checks []Check
	err    error
}

type stubAgentHealthTester struct {
	called resource.Resource
	err    error
}

func (s *stubAgentHealthTester) TestAgentHealth(_ context.Context, item resource.Resource) error {
	s.called = item
	return s.err
}

func (s *memoryCheckStore) Save(_ context.Context, check Check) (Check, error) {
	if s.err != nil {
		return Check{}, s.err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	check.ID = "check-1"
	s.checks = append(s.checks, check)
	return check, nil
}

func (s *memoryCheckStore) Latest(context.Context, string) (Check, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.checks) == 0 {
		return Check{}, ErrNotFound
	}
	return s.checks[len(s.checks)-1], nil
}

func TestServiceConnectionTestPersistsSuccess(t *testing.T) {
	checks := &memoryCheckStore{}
	registry := NewRegistry()
	if err := registry.Register("Prometheus", func(target Target) (Adapter, error) {
		if string(target.Secret) != `{"token":"secret"}` {
			t.Fatalf("factory secret = %q", target.Secret)
		}
		return &stubAdapter{kind: "Prometheus", capabilities: []Capability{CapabilityQueryMetrics}}, nil
	}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	service := NewService(registry, stubResourceReader{item: resource.Resource{
		ID: "resource-1", Kind: "Prometheus", SchemaVersion: 1,
	}, secret: []byte(`{"token":"secret"}`)}, checks, DefaultLimits())
	service.now = func() time.Time { return time.Date(2026, 8, 16, 12, 0, 0, 0, time.UTC) }

	check, err := service.Test(context.Background(), "actor-1", "resource-1")
	if err != nil {
		t.Fatalf("Test() error = %v", err)
	}
	if check.Status != "succeeded" || check.Message != "连接测试通过" || check.CheckedBy == nil || *check.CheckedBy != "actor-1" {
		t.Fatalf("Test() check = %#v", check)
	}
	if len(check.Capabilities) != 1 || check.Capabilities[0] != CapabilityQueryMetrics {
		t.Fatalf("Test() capabilities = %#v", check.Capabilities)
	}
	latest, err := service.Latest(context.Background(), "resource-1")
	if err != nil || latest.ID != check.ID {
		t.Fatalf("Latest() = %#v, %v", latest, err)
	}
}

func TestServiceConnectionTestUsesSharedAgentHealthTester(t *testing.T) {
	checks := &memoryCheckStore{}
	tester := &stubAgentHealthTester{}
	item := resource.Resource{ID: "resource-1", Kind: "NATS", Form: "Agent", SchemaVersion: 1}
	service := NewService(NewRegistry(), stubResourceReader{item: item}, checks, DefaultLimits())
	service.SetAgentHealthTester(tester)

	check, err := service.Test(context.Background(), "actor-1", item.ID)
	if err != nil {
		t.Fatalf("Test() error = %v", err)
	}
	if tester.called.ID != item.ID {
		t.Fatalf("tested resource = %#v, want %#v", tester.called, item)
	}
	if check.Status != "succeeded" || check.Message != "连接测试通过" {
		t.Fatalf("Test() check = %#v", check)
	}
}

func TestServiceBundleConnectionTestReadsConfiguredLocalRepository(t *testing.T) {
	root := t.TempDir()
	repositoryPath := filepath.Join(root, "bundle-1")
	if output, err := exec.Command("git", "init", "--bare", repositoryPath).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v: %s", err, output)
	}
	t.Setenv("OPSK_STORAGE_BACKEND", "local")
	t.Setenv("OPSK_REPOSITORY_LOCAL_ROOT", root)
	checks := &memoryCheckStore{}
	service := NewService(NewRegistry(), stubResourceReader{item: resource.Resource{
		ID: "repository-1", Kind: "Repository", Form: "Bundle", Config: map[string]any{"storage_key": "bundle-1"},
	}}, checks, DefaultLimits())
	service.SetRepositoryStorage(RepositoryStorageConfig{Backend: "local", Root: root})

	check, err := service.Test(context.Background(), "", "repository-1")
	if err != nil {
		t.Fatalf("Test() error = %v", err)
	}
	if check.Status != "succeeded" || check.Endpoint != "local" {
		t.Fatalf("Test() check = %#v, want successful local Bundle read", check)
	}
}

func TestServiceBundleConnectionTestRecordsPostgreSQLBackend(t *testing.T) {
	t.Setenv("OPSK_STORAGE_BACKEND", "postgres")
	checks := &memoryCheckStore{}
	service := NewService(NewRegistry(), stubResourceReader{item: resource.Resource{
		ID: "repository-1", Kind: "Repository", Form: "Bundle", Config: map[string]any{},
	}}, checks, DefaultLimits())
	service.SetRepositoryStorage(RepositoryStorageConfig{Backend: "postgres"})

	check, err := service.Test(context.Background(), "", "repository-1")
	if err != nil {
		t.Fatalf("Test() error = %v", err)
	}
	if check.Status != "failed" || check.Endpoint != "postgresql" || check.ErrorCategory != CategoryConfiguration {
		t.Fatalf("Test() check = %#v, want failed postgresql Bundle read", check)
	}
}

func TestRepositoryConnectionTestUsesRepositoryTimeout(t *testing.T) {
	limits := DefaultLimits()
	limits.Timeout = 10 * time.Millisecond
	limits.Retries = 0
	service := NewService(NewRegistry(), nil, nil, limits)
	service.SetRepositoryStorage(RepositoryStorageConfig{Timeout: 100 * time.Millisecond})

	err := service.executeRepositoryTest(context.Background(), resource.Resource{}, func(ctx context.Context) error {
		select {
		case <-time.After(30 * time.Millisecond):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	if err != nil {
		t.Fatalf("executeRepositoryTest() error = %v", err)
	}
}

func TestServiceConnectionTestPersistsSanitizedFailureAndRetriesTemporaryErrors(t *testing.T) {
	checks := &memoryCheckStore{}
	registry := NewRegistry()
	calls := 0
	if err := registry.Register("Prometheus", func(Target) (Adapter, error) {
		return &stubAdapter{kind: "Prometheus", test: func(context.Context) error {
			calls++
			return connectorError(CategoryUpstream, "query private.example", true, errors.New("secret response body"))
		}}, nil
	}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	limits := DefaultLimits()
	limits.Retries = 1
	service := NewService(registry, stubResourceReader{item: resource.Resource{
		ID: "resource-1", Kind: "Prometheus", SchemaVersion: 1,
	}}, checks, limits)

	check, err := service.Test(context.Background(), "", "resource-1")
	if err != nil {
		t.Fatalf("Test() error = %v", err)
	}
	if calls != 2 {
		t.Fatalf("adapter Test() calls = %d, want 2", calls)
	}
	if check.Status != "failed" || check.ErrorCategory != CategoryUpstream ||
		!strings.Contains(check.Message, "<redacted> body") {
		t.Fatalf("Test() check = %#v", check)
	}
	if check.CheckedBy != nil {
		t.Fatalf("Test() CheckedBy = %#v, want nil", check.CheckedBy)
	}
}

func TestServiceDoesNotRetryPermanentFailure(t *testing.T) {
	registry := NewRegistry()
	calls := 0
	if err := registry.Register("Prometheus", func(Target) (Adapter, error) {
		return &stubAdapter{test: func(context.Context) error {
			calls++
			return connectorError(CategoryAuthentication, "authenticate", false, errors.New("denied"))
		}}, nil
	}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	service := NewService(registry, stubResourceReader{item: resource.Resource{
		ID: "resource-1", Kind: "Prometheus", SchemaVersion: 1,
	}}, &memoryCheckStore{}, DefaultLimits())
	if _, err := service.Test(context.Background(), "", "resource-1"); err != nil {
		t.Fatalf("Test() error = %v", err)
	}
	if calls != 1 {
		t.Fatalf("adapter Test() calls = %d, want 1", calls)
	}
}

func TestServiceRejectsConcurrentExecutionBeyondLimit(t *testing.T) {
	limits := DefaultLimits()
	limits.MaxConcurrent = 1
	service := NewService(NewRegistry(), nil, nil, limits)
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- service.execute(context.Background(), func(context.Context) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started
	err := service.execute(context.Background(), func(context.Context) error { return nil })
	if category, temporary := classify(err); category != CategoryRateLimited || !temporary {
		t.Fatalf("second execute() error = %v, category = %q, temporary = %v", err, category, temporary)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("first execute() error = %v", err)
	}
}

func TestServiceValidatesQueryLimitsBeforeResolvingResource(t *testing.T) {
	service := NewService(NewRegistry(), stubResourceReader{err: errors.New("resource should not be read")}, nil, DefaultLimits())
	now := time.Now()
	tests := []struct {
		name string
		run  func() error
	}{
		{name: "metrics window", run: func() error {
			_, err := service.QueryMetrics(context.Background(), "resource-1", MetricsQuery{Query: "up", Start: now.Add(-25 * time.Hour), End: now, Step: time.Minute})
			return err
		}},
		{name: "metrics step", run: func() error {
			_, err := service.QueryMetrics(context.Background(), "resource-1", MetricsQuery{Query: "up", Start: now.Add(-time.Hour), End: now, Step: time.Second})
			return err
		}},
		{name: "log limit", run: func() error {
			_, err := service.QueryLogs(context.Background(), "resource-1", LogsQuery{Query: "{}", Start: now.Add(-time.Hour), End: now, Limit: 1001})
			return err
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.run(); !errors.Is(err, ErrInvalid) {
				t.Fatalf("query error = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestKubernetesReaderRejectsSecrets(t *testing.T) {
	adapter := &kubernetesAdapter{}
	_, err := adapter.ReadKubernetes(context.Background(), KubernetesQuery{Resource: "secrets", Namespace: "default", Limit: 10})
	if category, _ := classify(err); category != CategoryUnsupported {
		t.Fatalf("ReadKubernetes(secrets) error = %v, category = %q", err, category)
	}
}

func TestKubernetesReaderMarksLimitedPageAsPartial(t *testing.T) {
	pods := allowedKubernetesResources["pods"].gvr
	client := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{pods: "PodList"})
	client.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		list := &unstructured.UnstructuredList{Items: []unstructured.Unstructured{{Object: map[string]any{
			"apiVersion": "v1", "kind": "Pod", "metadata": map[string]any{"name": "pod-a"},
		}}}}
		list.SetContinue("next-page")
		return true, list, nil
	})
	adapter := &kubernetesAdapter{dynamicClient: client}
	evidence, err := adapter.ReadKubernetes(context.Background(), KubernetesQuery{Resource: "pods", Namespace: "default", Limit: 1})
	if err != nil {
		t.Fatalf("ReadKubernetes() error = %v", err)
	}
	if !evidence.Partial || evidence.Summary["item_count"] != 1 {
		t.Fatalf("ReadKubernetes() evidence = %#v", evidence)
	}
}

func TestServiceReportsMissingDependenciesInsteadOfPanicking(t *testing.T) {
	service := NewService(nil, nil, nil, DefaultLimits())
	if _, err := service.Test(context.Background(), "", "resource-1"); err == nil {
		t.Fatal("Test() error = nil")
	}
	if _, err := service.Latest(context.Background(), "resource-1"); err == nil {
		t.Fatal("Latest() error = nil")
	}
}

func TestServiceRejectsOversizedEvidenceFromAnyAdapter(t *testing.T) {
	limits := DefaultLimits()
	limits.MaxResponseBytes = 4
	service := NewService(NewRegistry(), nil, nil, limits)
	_, err := service.collect(context.Background(), "resource-1", CapabilityKubernetesRead, func(context.Context) (Evidence, error) {
		return Evidence{Data: []byte("12345")}, nil
	})
	if category, _ := classify(err); category != CategoryResponseTooLarge {
		t.Fatalf("collect() error = %v, category = %q", err, category)
	}
}

func TestKubernetesErrorsUseConnectorCategories(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		category  Category
		temporary bool
	}{
		{name: "forbidden", err: apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "pod-a", errors.New("denied")), category: CategoryAuthentication},
		{name: "rate limited", err: apierrors.NewTooManyRequests("busy", 1), category: CategoryRateLimited, temporary: true},
		{name: "timeout", err: apierrors.NewTimeoutError("slow", 1), category: CategoryTimeout, temporary: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			category, temporary := classify(kubernetesError("read Kubernetes", test.err))
			if category != test.category || temporary != test.temporary {
				t.Fatalf("classify() = %q, %v; want %q, %v", category, temporary, test.category, test.temporary)
			}
		})
	}
}
