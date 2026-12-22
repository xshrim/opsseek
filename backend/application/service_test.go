package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"opsseek/backend/authorization"
)

type testStore struct {
	input          CreateInput
	inputs         []CreateInput
	app            Application
	update         UpdateInput
	candidateScope string
	candidates     []Application
	workspace      Workspace
	listenerWrites chan string
	instanceWrites chan map[string][]string
	annotation     TopologyAnnotationInput
}
type testBindingValidator struct{ err error }

type testListenerResolver struct {
	values map[string][]string
	calls  *int
	err    error
}

func (v testBindingValidator) ValidateApplicationBinding(context.Context, string, string, map[string]any) error {
	return v.err
}

func (r testListenerResolver) ResolveApplicationListeners(_ context.Context, _ string, resourceID string, _ map[string]any) ([]string, error) {
	if r.calls != nil {
		*r.calls++
	}
	return r.values[resourceID], r.err
}

type blockingListenerResolver struct {
	entered chan struct{}
	release chan struct{}
}

func (r blockingListenerResolver) ResolveApplicationListeners(context.Context, string, string, map[string]any) ([]string, error) {
	r.entered <- struct{}{}
	<-r.release
	return []string{"127.0.0.1:8080"}, nil
}

type concurrentListenerResolver struct {
	entered chan struct{}
	release chan struct{}
}

func (r concurrentListenerResolver) ResolveApplicationListeners(context.Context, string, string, map[string]any) ([]string, error) {
	r.entered <- struct{}{}
	<-r.release
	return []string{"127.0.0.1:8080"}, nil
}

func (s *testStore) Create(_ context.Context, input CreateInput) (Application, error) {
	s.input = input
	return Application{}, nil
}
func (s *testStore) CreateMany(_ context.Context, inputs []CreateInput) ([]Application, error) {
	s.inputs = inputs
	if len(inputs) != 0 {
		s.input = inputs[0]
	}
	applications := make([]Application, len(inputs))
	for index, input := range inputs {
		applications[index] = s.app
		applications[index].Instances = make([]Instance, len(input.Instances))
		for instanceIndex, instance := range input.Instances {
			applications[index].Instances[instanceIndex] = Instance{
				RuntimeKind:      instance.RuntimeKind,
				TargetResourceID: instance.TargetResourceID,
				Selector:         instance.Selector,
			}
		}
	}
	return applications, nil
}
func (s *testStore) SetInstanceEndpoints(_ context.Context, _ string, _ time.Time, instances map[string][]string) error {
	if s.instanceWrites != nil {
		s.instanceWrites <- instances
	}
	if s.listenerWrites != nil {
		var values []string
		for _, endpoints := range instances {
			values = append(values, endpoints...)
		}
		s.listenerWrites <- strings.Join(values, "、")
	}
	return nil
}
func (s *testStore) Get(context.Context, string, string) (Application, error) {
	return s.app, nil
}
func (*testStore) ListPage(context.Context, string, int, int) ([]Application, int64, error) {
	return nil, 0, nil
}
func (s *testStore) DiagnosticCandidates(_ context.Context, scopeID string) ([]Application, error) {
	s.candidateScope = scopeID
	return s.candidates, nil
}
func (s *testStore) Update(_ context.Context, _ string, _ string, input UpdateInput) (Application, error) {
	s.update = input
	return s.app, nil
}
func (*testStore) Delete(context.Context, string, string) error { return nil }
func (*testStore) CreateInstance(context.Context, string, string, CreateInstanceInput) (Instance, error) {
	return Instance{}, nil
}
func (*testStore) DeleteInstance(context.Context, string, string, string) error { return nil }
func (*testStore) ContextResourceIDs(context.Context, string, string) ([]string, error) {
	return nil, nil
}
func (*testStore) DiagnosticContext(context.Context, string, string) (DiagnosticContext, error) {
	return DiagnosticContext{}, nil
}
func (s *testStore) Workspace(context.Context, string) (Workspace, error) { return s.workspace, nil }
func (*testStore) WorkspaceEndpoints(context.Context, string) ([]WorkspaceEndpoint, error) {
	return nil, nil
}
func (*testStore) Topology(context.Context, string) (Topology, error) { return Topology{}, nil }
func (*testStore) SetTopologyPosition(context.Context, string, string, TopologyPositionInput) error {
	return nil
}
func (s *testStore) CreateTopologyAnnotation(_ context.Context, _ string, input TopologyAnnotationInput) (TopologyNode, error) {
	s.annotation = input
	return TopologyNode{}, nil
}
func (*testStore) AddTopologyResource(context.Context, string, TopologyResourceInput) error {
	return nil
}
func (*testStore) RemoveTopologyResource(context.Context, string, string) error   { return nil }
func (*testStore) DeleteTopologyAnnotation(context.Context, string, string) error { return nil }
func (*testStore) CreateTopologyEdge(context.Context, string, TopologyEdgeInput) (TopologyEdge, error) {
	return TopologyEdge{}, nil
}
func (*testStore) DeleteTopologyEdge(context.Context, string, string) error { return nil }

func TestCreateValidatesProjectAndCode(t *testing.T) {
	s := NewService(&testStore{})
	s.SetBindingValidator(testBindingValidator{})
	if _, err := s.Create(context.Background(), CreateInput{ProjectID: "p", Name: "Orders", ID: "Bad ID"}); err == nil {
		t.Fatal("invalid id accepted")
	}
	if _, err := s.Create(context.Background(), CreateInput{ProjectID: "p", Name: "Orders", ID: "orders-api", RuntimeKind: RuntimeHost, Instances: []CreateInstanceInput{{Name: "primary", RuntimeKind: RuntimeHost, TargetResourceID: "host-1", Selector: map[string]any{"process_command_line": "orders"}}}}); err != nil {
		t.Fatalf("valid application rejected: %v", err)
	}
}

func TestPrepareCreateInputUsesRuntimeIcon(t *testing.T) {
	for _, test := range []struct {
		runtimeKind string
		wantIcon    string
	}{
		{RuntimeHost, "lucide:Server"},
		{RuntimeDocker, "lucide:Boxes"},
		{RuntimeKubernetes, "lucide:CloudCog"},
	} {
		selector := map[string]any{"process_command_line": "orders"}
		if test.runtimeKind == RuntimeDocker {
			selector = map[string]any{"container_name": "orders"}
		} else if test.runtimeKind == RuntimeKubernetes {
			selector = map[string]any{
				"workload_name": "orders",
				"namespace":     "default",
				"workload_kind": "Deployment",
			}
		}
		prepared, err := PrepareCreateInput(CreateInput{
			ProjectID:   "project-1",
			Name:        "Orders",
			ID:          "orders-api",
			RuntimeKind: test.runtimeKind,
			Icon:        "data:image/png;base64,custom",
			Instances: []CreateInstanceInput{{
				Name:             "primary",
				RuntimeKind:      test.runtimeKind,
				TargetResourceID: "runtime-1",
				Selector:         selector,
			}},
		})
		if err != nil {
			t.Fatalf("PrepareCreateInput(%s) error = %v", test.runtimeKind, err)
		}
		if prepared.Icon != test.wantIcon {
			t.Fatalf("PrepareCreateInput(%s).Icon = %q, want %q", test.runtimeKind, prepared.Icon, test.wantIcon)
		}
	}
}

func TestUpdateInProjectUsesRuntimeIcon(t *testing.T) {
	store := &testStore{app: Application{ID: "application-1", RuntimeKind: RuntimeDocker}}
	service := NewService(store)
	custom := "lucide:Heart"
	if _, err := service.UpdateInProject(context.Background(), "project-1", "application-1", UpdateInput{Icon: &custom}); err != nil {
		t.Fatalf("UpdateInProject() error = %v", err)
	}
	if store.update.Icon == nil || *store.update.Icon != "lucide:Boxes" {
		t.Fatalf("updated icon = %v, want lucide:Boxes", store.update.Icon)
	}
}

func TestCreateTopologyAnnotationRequiresProjectOrApplication(t *testing.T) {
	store := &testStore{}
	service := NewService(store)
	if _, err := service.CreateTopologyAnnotation(context.Background(), "project-1", TopologyAnnotationInput{Endpoint: "https://example.test", Description: "payment gateway"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("endpoint-only annotation error = %v, want ErrInvalid", err)
	}
	if _, err := service.CreateTopologyAnnotation(context.Background(), "project-1", TopologyAnnotationInput{ProjectName: " orders ", ApplicationName: " payments ", Endpoint: " https://pay.example.test ", Description: " external "}); err != nil {
		t.Fatalf("valid annotation rejected: %v", err)
	}
	if got := store.annotation; got.ProjectName != "orders" || got.ApplicationName != "payments" || got.Endpoint != "https://pay.example.test" || got.Description != "external" {
		t.Fatalf("annotation input = %#v, want trimmed entity fields", got)
	}
}

func TestWorkspaceReadsDoNotTriggerListenerResolution(t *testing.T) {
	store := &testStore{workspace: Workspace{Applications: []Application{{
		ID:        "application-1",
		UpdatedAt: time.Now(),
		Instances: []Instance{
			{ID: "instance-1", Endpoints: []string{"10.0.0.8:8080"}, RuntimeKind: RuntimeHost, TargetResourceID: "runtime-a", Selector: map[string]any{"process_command_line": "orders"}},
		},
	}}}, listenerWrites: make(chan string, 1)}
	service := NewService(store)
	resolver := blockingListenerResolver{entered: make(chan struct{}, 1), release: make(chan struct{})}
	service.SetListenerResolver(resolver)
	result := make(chan Workspace, 1)
	errs := make(chan error, 1)
	go func() {
		workspace, err := service.Workspace(context.Background(), "project-1")
		if err != nil {
			errs <- err
			return
		}
		result <- workspace
	}()
	select {
	case err := <-errs:
		t.Fatalf("Workspace() error = %v", err)
	case workspace := <-result:
		if got := workspace.Applications[0].Instances[0].Endpoints; len(got) != 1 || got[0] != "10.0.0.8:8080" {
			t.Fatalf("Endpoints = %v, want stored value", got)
		}
	case <-time.After(time.Second):
		close(resolver.release)
		t.Fatal("Workspace() waited for listener resolution")
	}
	select {
	case <-resolver.entered:
		close(resolver.release)
		t.Fatal("workspace read triggered listener resolution")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestListenerAddressesKeepInstanceAssociation(t *testing.T) {
	store := &testStore{listenerWrites: make(chan string, 1), instanceWrites: make(chan map[string][]string, 1)}
	service := NewService(store)
	service.SetListenerResolver(testListenerResolver{values: map[string][]string{
		"host-a": {"[::1]:8080", "service.example:8080", "10.0.0.1:8080", "10.0.0.1:9090"},
		"host-b": {"10.0.0.2:8080"},
	}})
	service.scheduleListeningAddress(context.Background(), Application{ID: "app", Instances: []Instance{
		{ID: "first", RuntimeKind: RuntimeHost, TargetResourceID: "host-a"},
		{ID: "second", RuntimeKind: RuntimeHost, TargetResourceID: "host-b"},
		{ID: "same-binding", RuntimeKind: RuntimeHost, TargetResourceID: "host-a"},
	}})
	select {
	case values := <-store.instanceWrites:
		if strings.Join(values["first"], "、") != "10.0.0.1:8080、10.0.0.1:9090、service.example:8080、[::1]:8080" || strings.Join(values["second"], "、") != "10.0.0.2:8080" || strings.Join(values["same-binding"], "、") != strings.Join(values["first"], "、") {
			t.Fatalf("incorrect instance association: %v", values)
		}
	case <-time.After(time.Second):
		t.Fatal("instance addresses not saved")
	}
}

func TestScheduleListeningAddressDeduplicatesInFlightRefreshes(t *testing.T) {
	store := &testStore{listenerWrites: make(chan string, 1)}
	service := NewService(store)
	resolver := blockingListenerResolver{entered: make(chan struct{}, 2), release: make(chan struct{})}
	service.SetListenerResolver(resolver)
	item := Application{ID: "application-1", UpdatedAt: time.Now(), Instances: []Instance{{RuntimeKind: RuntimeHost, TargetResourceID: "runtime-a", Selector: map[string]any{"process_command_line": "orders"}}}}
	service.scheduleListeningAddress(context.Background(), item)
	service.scheduleListeningAddress(context.Background(), item)
	select {
	case <-resolver.entered:
	case <-time.After(time.Second):
		close(resolver.release)
		t.Fatal("listener resolution did not start")
	}
	select {
	case <-resolver.entered:
		close(resolver.release)
		t.Fatal("duplicate listener resolution started")
	case <-time.After(50 * time.Millisecond):
	}
	close(resolver.release)
	select {
	case <-store.listenerWrites:
	case <-time.After(time.Second):
		t.Fatal("listener address was not saved")
	}
}

func TestScheduleListeningAddressResolvesBindingsConcurrently(t *testing.T) {
	store := &testStore{listenerWrites: make(chan string, 1)}
	service := NewService(store)
	resolver := concurrentListenerResolver{entered: make(chan struct{}, 2), release: make(chan struct{})}
	service.SetListenerResolver(resolver)
	service.scheduleListeningAddress(context.Background(), Application{ID: "application-1", UpdatedAt: time.Now(), Instances: []Instance{
		{RuntimeKind: RuntimeHost, TargetResourceID: "runtime-a", Selector: map[string]any{"process_command_line": "orders"}},
		{RuntimeKind: RuntimeDocker, TargetResourceID: "runtime-b", Selector: map[string]any{"container_name": "orders"}},
	}})
	for range 2 {
		select {
		case <-resolver.entered:
		case <-time.After(time.Second):
			close(resolver.release)
			t.Fatal("listener bindings were not resolved concurrently")
		}
	}
	close(resolver.release)
	select {
	case <-store.listenerWrites:
	case <-time.After(time.Second):
		t.Fatal("listener address was not saved")
	}
}

func TestScheduleListeningAddressPreservesStoredAddressOnFailure(t *testing.T) {
	store := &testStore{listenerWrites: make(chan string, 1)}
	service := NewService(store)
	service.SetListenerResolver(testListenerResolver{err: errors.New("runtime unavailable")})
	service.scheduleListeningAddress(context.Background(), Application{ID: "application-1", UpdatedAt: time.Now(), Instances: []Instance{{ID: "first", Endpoints: []string{"10.0.0.8:8080"}, RuntimeKind: RuntimeHost, TargetResourceID: "runtime-a", Selector: map[string]any{"process_command_line": "orders"}}}})
	select {
	case got := <-store.listenerWrites:
		if got != "" {
			t.Fatalf("failed discovery must not overwrite stored instance endpoints: %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("listener address was not saved after failed refresh")
	}
}

func TestCreateSchedulesListenerResolutionAsynchronously(t *testing.T) {
	store := &testStore{app: Application{ID: "application-1", UpdatedAt: time.Now()}, listenerWrites: make(chan string, 1)}
	resolver := blockingListenerResolver{entered: make(chan struct{}, 1), release: make(chan struct{})}
	service := NewService(store)
	service.SetBindingValidator(testBindingValidator{})
	service.SetListenerResolver(resolver)
	result := make(chan error, 1)
	go func() {
		_, err := service.CreateMany(context.Background(), []CreateInput{{
			ProjectID: "project-1", Name: "Orders", ID: "orders", RuntimeKind: RuntimeHost,
			Instances: []CreateInstanceInput{{Name: "primary", RuntimeKind: RuntimeHost, TargetResourceID: "host-1", Selector: map[string]any{"process_command_line": "orders"}}},
		}})
		result <- err
	}()
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("CreateMany() error = %v", err)
		}
	case <-time.After(time.Second):
		close(resolver.release)
		t.Fatal("CreateMany() waited for listener resolution")
	}
	select {
	case <-resolver.entered:
	case <-time.After(time.Second):
		close(resolver.release)
		t.Fatal("listener resolution did not start")
	}
	close(resolver.release)
	select {
	case got := <-store.listenerWrites:
		if got != "127.0.0.1:8080" {
			t.Fatalf("saved listener address = %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("listener address was not saved")
	}
}

func TestDiagnosticBindingsExcludeUnauthorizedResources(t *testing.T) {
	allowed := map[string]diagnosticResourceMetadata{"runtime-1": {Name: "host", Kind: "Host"}}
	instances := diagnosticInstances([]Instance{
		{ID: "instance-1", TargetResourceID: "runtime-1", LogBinding: map[string]any{"path": "stdout", "secret": "discard"}},
		{ID: "instance-2", TargetResourceID: "hidden-runtime"},
	}, allowed)
	if len(instances) != 1 || instances[0].ID != "instance-1" || instances[0].Type != "运行时" {
		t.Fatalf("diagnostic instances = %#v, want only authorized binding", instances)
	}
	if instances[0].LogBinding["path"] != "stdout" || len(instances[0].LogBinding) != 1 {
		t.Fatalf("diagnostic log binding = %#v, want only configured path", instances[0].LogBinding)
	}
	dependencies := diagnosticDependencies([]Dependency{
		{ID: "dependency-1", TargetResourceID: "runtime-1"},
		{ID: "dependency-2", TargetResourceID: "hidden-resource"},
	}, allowed)
	if len(dependencies) != 1 || dependencies[0].ID != "dependency-1" || dependencies[0].Type != "运行时" {
		t.Fatalf("diagnostic dependencies = %#v, want only authorized binding", dependencies)
	}
}

func TestSanitizeInstanceLogBindingKeepsBoundedPathOnly(t *testing.T) {
	if got := sanitizeInstanceLogBinding(map[string]any{"path": " /var/log/orders.log ", "token": "secret"}); len(got) != 1 || got["path"] != "/var/log/orders.log" {
		t.Fatalf("sanitized log binding = %#v", got)
	}
	if got := sanitizeInstanceLogBinding(map[string]any{"path": "  "}); got != nil {
		t.Fatalf("empty log binding = %#v, want nil", got)
	}
}

func TestDiagnosticResourceTypeUsesCatalogLabel(t *testing.T) {
	for _, test := range []struct {
		kind, want string
	}{
		{kind: "Artifact", want: "制品库"},
		{kind: "Repository", want: "代码库"},
		{kind: "KnowledgeBase", want: "知识库"},
		{kind: "Redis", want: "键值库"},
		{kind: "TongRDS", want: "键值库"},
		{kind: "MongoDB", want: "文档库"},
		{kind: "Elasticsearch", want: "检索库"},
		{kind: "ElasticSearch", want: "检索库"},
		{kind: "Kafka", want: "消息队列"},
		{kind: "PostgreSQL", want: "关系库"},
		{kind: "MySQL", want: "关系库"},
		{kind: "Oracle", want: "关系库"},
		{kind: "OceanBase", want: "关系库"},
		{kind: "Prometheus", want: "指标度量"},
		{kind: "MCP", want: "模型工具"},
	} {
		if got := diagnosticResourceType(test.kind, "fallback"); got != test.want {
			t.Errorf("diagnosticResourceType(%q) = %q, want %q", test.kind, got, test.want)
		}
	}
}

func TestDiagnosticResourceDomainUsesCatalogGrouping(t *testing.T) {
	for _, test := range []struct {
		kind, want string
	}{
		{kind: "Artifact", want: "物料仓"},
		{kind: "Redis", want: "数据库"},
		{kind: "MongoDB", want: "数据库"},
		{kind: "Elasticsearch", want: "数据库"},
		{kind: "Kafka", want: "微服务"},
		{kind: "MinIO", want: "存储池"},
		{kind: "Host", want: "运行时"},
	} {
		if got := diagnosticResourceDomain(test.kind); got != test.want {
			t.Errorf("diagnosticResourceDomain(%q) = %q, want %q", test.kind, got, test.want)
		}
	}
}

func TestDiagnosticResourcesUseResourceAliasInVisibilityFilter(t *testing.T) {
	ctx := authorization.WithResourceUseFilter(context.Background(), authorization.ResourceFilter{
		ScopeIDs: []string{"scope-1"},
	})
	query, _ := appendResourceScopeVisibility(
		"SELECT r.id FROM resources r WHERE r.id=ANY($1::text[])",
		[]any{[]string{"resource-1"}}, ctx, "r",
	)
	if strings.Contains(query, "resources.") || !strings.Contains(query, "r.scope_id") {
		t.Fatalf("resource visibility filter uses wrong table reference: %s", query)
	}
}

func TestDiagnosticCandidatesUseDiagnosisScopeFilter(t *testing.T) {
	store := &testStore{candidates: []Application{{ID: "app-1", Name: "Orders"}}}
	service := NewService(store)
	ctx := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{ScopeIDs: []string{"scope-1"}})
	items, err := service.DiagnosticCandidates(ctx, "scope-1")
	if err != nil || len(items) != 1 || store.candidateScope != "scope-1" {
		t.Fatalf("DiagnosticCandidates() = %#v, %v; scope=%q", items, err, store.candidateScope)
	}
	if _, err := service.DiagnosticCandidates(ctx, "scope-2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unauthorized DiagnosticCandidates() error = %v, want ErrNotFound", err)
	}
}

func TestSetTopologyPositionValidatesCoordinatesAndNodeID(t *testing.T) {
	s := NewService(&testStore{})
	if err := s.SetTopologyPosition(context.Background(), "project", "not a node", TopologyPositionInput{X: 100, Y: 100}); err == nil {
		t.Fatal("invalid node ID accepted")
	}
	if err := s.SetTopologyPosition(context.Background(), "project", "orders-api", TopologyPositionInput{X: 100, Y: 100}); err != nil {
		t.Fatalf("valid application node ID rejected: %v", err)
	}
	if err := s.SetTopologyPosition(context.Background(), "project", "00000000-0000-4000-8000-000000000001", TopologyPositionInput{X: 100, Y: 100}); err != nil {
		t.Fatalf("valid UUID node ID rejected: %v", err)
	}
	if err := s.SetTopologyPosition(context.Background(), "project", "00000000-0000-4000-8000-000000000001", TopologyPositionInput{X: -1, Y: 100}); err == nil {
		t.Fatal("negative coordinate accepted")
	}
}

func TestCreateTopologyEdgeValidatesNodeIDs(t *testing.T) {
	s := NewService(&testStore{})
	if _, err := s.CreateTopologyEdge(context.Background(), "project", TopologyEdgeInput{SourceID: "source", TargetID: "target", Relation: "external_dependency"}); err == nil {
		t.Fatal("invalid topology edge IDs accepted")
	}
}

func TestCreateAllowsApplicationWithoutInstances(t *testing.T) {
	for _, runtimeKind := range []string{RuntimeHost, RuntimeDocker, RuntimeKubernetes} {
		store := &testStore{}
		s := NewService(store)
		if _, err := s.Create(context.Background(), CreateInput{ProjectID: "p", Name: "Orders", ID: "orders-api", RuntimeKind: runtimeKind}); err != nil {
			t.Fatalf("Create(%s) without instances error = %v", runtimeKind, err)
		}
		if len(store.input.Instances) != 0 {
			t.Fatalf("Create(%s) instances = %#v, want none", runtimeKind, store.input.Instances)
		}
	}
}

func TestPrepareCreateInputNormalizesDependencies(t *testing.T) {
	prepared, err := PrepareCreateInput(CreateInput{
		ProjectID: "project-1", Name: "Orders", ID: "orders-api", RuntimeKind: RuntimeDocker,
		Dependencies: []CreateDependencyInput{
			{TargetResourceID: " redis-1 ", DependencyKind: " cache "},
			{TargetResourceID: "redis-1", DependencyKind: "cache"},
		},
	})
	if err != nil {
		t.Fatalf("PrepareCreateInput() error = %v", err)
	}
	if len(prepared.Dependencies) != 1 || prepared.Dependencies[0].TargetResourceID != "redis-1" || prepared.Dependencies[0].DependencyKind != "cache" {
		t.Fatalf("normalized dependencies = %#v", prepared.Dependencies)
	}
}

func TestPrepareCreateInputRejectsUnknownDependencyKind(t *testing.T) {
	_, err := PrepareCreateInput(CreateInput{
		ProjectID: "project-1", Name: "Orders", ID: "orders-api", RuntimeKind: RuntimeDocker,
		Dependencies: []CreateDependencyInput{{TargetResourceID: "resource-1", DependencyKind: "unknown-kind"}},
	})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("dependency validation error = %v, want invalid", err)
	}
}

func TestPrepareCreateInputRejectsUnknownBindingFields(t *testing.T) {
	_, err := PrepareCreateInput(CreateInput{
		ProjectID: "project-1", Name: "Orders", ID: "orders-api", RuntimeKind: RuntimeDocker,
		Dependencies: []CreateDependencyInput{{
			TargetResourceID: "resource-1", DependencyKind: "database",
			Binding: map[string]any{"password": "must-not-be-stored-here"},
		}},
	})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("binding validation error = %v, want invalid", err)
	}
}

func TestDatabaseBindingFieldsSurviveValidationAndDiagnosticContext(t *testing.T) {
	binding := map[string]any{"database": "orders", "schema": "ORDERS", "service_name": "orders_pdb", "sid": "", "username": "orders_app"}
	normalized, err := normalizeDependencyBinding("database", binding)
	if err != nil {
		t.Fatal(err)
	}
	contextBinding := sanitizeBinding("database", normalized)
	for key, value := range binding {
		if contextBinding[key] != value {
			t.Fatalf("database binding field %s lost: %#v", key, contextBinding)
		}
	}
	for _, key := range []string{"password", "application_name", "client_address"} {
		if _, err := normalizeDependencyBinding("database", map[string]any{key: "value"}); err == nil {
			t.Fatalf("unexpected database binding field accepted: %s", key)
		}
	}
}

func TestCreateManyValidatesWholeBatchBeforeStore(t *testing.T) {
	store := &testStore{}
	s := NewService(store)
	inputs := []CreateInput{
		{ProjectID: "project-1", Name: "API", ID: "api", RuntimeKind: RuntimeKubernetes},
		{ProjectID: "project-1", Name: "Worker", ID: "worker", RuntimeKind: RuntimeKubernetes},
	}
	if _, err := s.CreateMany(context.Background(), inputs); err != nil {
		t.Fatalf("CreateMany() error = %v", err)
	}
	if len(store.inputs) != 2 {
		t.Fatalf("stored applications = %d, want 2", len(store.inputs))
	}
	store.inputs = nil
	inputs[1].ID = "api"
	if _, err := s.CreateMany(context.Background(), inputs); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate id error = %v, want invalid", err)
	}
	if len(store.inputs) != 0 {
		t.Fatalf("invalid batch reached store: %#v", store.inputs)
	}
}

func TestCreatePreservesResponsibleUserOrder(t *testing.T) {
	store := &testStore{}
	s := NewService(store)
	s.SetBindingValidator(testBindingValidator{})
	first := "11111111-1111-4111-8111-111111111111"
	second := "22222222-2222-4222-8222-222222222222"
	_, err := s.Create(context.Background(), CreateInput{
		ProjectID:          "p",
		Name:               "Orders",
		ID:                 "orders-api",
		RuntimeKind:        RuntimeHost,
		TechnicalOwnerIDs:  []string{first, second},
		OperationsOwnerIDs: []string{second, first},
		Instances:          []CreateInstanceInput{{Name: "primary", RuntimeKind: RuntimeHost, TargetResourceID: "host-1", Selector: map[string]any{"process_command_line": "orders"}}},
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if got := store.input.TechnicalOwnerIDs; len(got) != 2 || got[0] != first || got[1] != second {
		t.Fatalf("technical owners = %#v, want ordered primary then backup", got)
	}
}

func TestCreateRejectsInvalidRuntimeBinding(t *testing.T) {
	s := NewService(&testStore{})
	s.SetBindingValidator(testBindingValidator{err: fmt.Errorf("found 2 matches")})
	_, err := s.Create(context.Background(), CreateInput{
		ProjectID: "p", Name: "Orders", ID: "orders-api", RuntimeKind: RuntimeHost,
		Instances: []CreateInstanceInput{{Name: "primary", RuntimeKind: RuntimeHost, TargetResourceID: "host-1", Selector: map[string]any{"process_command_line": "orders"}}},
	})
	if err == nil || !errors.Is(err, ErrInvalid) {
		t.Fatalf("Create() error = %v, want invalid binding", err)
	}
}

func TestUpdateAllowsReplacingInstanceBindings(t *testing.T) {
	store := &testStore{app: Application{ID: "application-1", RuntimeKind: RuntimeHost}}
	s := NewService(store)
	s.SetBindingValidator(testBindingValidator{})
	instances := []CreateInstanceInput{{Name: "primary", TargetResourceID: "host-2", Selector: map[string]any{"process_command_line": "orders-api"}}}
	if _, err := s.UpdateInProject(context.Background(), "project-1", "application-1", UpdateInput{Instances: &instances}); err != nil {
		t.Fatalf("UpdateInProject() error = %v", err)
	}
	if store.update.Instances == nil || len(*store.update.Instances) != 1 || (*store.update.Instances)[0].RuntimeKind != RuntimeHost {
		t.Fatalf("updated instances = %#v, want normalized Host binding", store.update.Instances)
	}
}

func TestUpdateAllowsRemovingAllInstancesAndChangingRuntime(t *testing.T) {
	store := &testStore{app: Application{ID: "application-1", RuntimeKind: RuntimeHost, Instances: []Instance{{ID: "instance-1"}}}}
	s := NewService(store)
	runtimeKind := RuntimeDocker
	instances := []CreateInstanceInput{}
	if _, err := s.UpdateInProject(context.Background(), "project-1", "application-1", UpdateInput{RuntimeKind: &runtimeKind, Instances: &instances}); err != nil {
		t.Fatalf("UpdateInProject() error = %v", err)
	}
	if store.update.RuntimeKind == nil || *store.update.RuntimeKind != RuntimeDocker || store.update.Instances == nil || len(*store.update.Instances) != 0 {
		t.Fatalf("UpdateInProject() update = %#v, want Docker runtime and no instances", store.update)
	}
}

func TestUpdateRejectsChangingRuntimeWhileInstancesRemain(t *testing.T) {
	store := &testStore{app: Application{ID: "application-1", RuntimeKind: RuntimeHost, Instances: []Instance{{ID: "instance-1"}}}}
	s := NewService(store)
	runtimeKind := RuntimeDocker
	instances := []CreateInstanceInput{{Name: "primary", TargetResourceID: "docker-1", Selector: map[string]any{"container_name": "orders"}}}
	if _, err := s.UpdateInProject(context.Background(), "project-1", "application-1", UpdateInput{RuntimeKind: &runtimeKind, Instances: &instances}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("UpdateInProject() error = %v, want invalid runtime change", err)
	}
}

func TestPrepareCreateInputNormalizesRepositoryDirectory(t *testing.T) {
	prepared, err := PrepareCreateInput(CreateInput{
		ProjectID: "project-1", Name: "Orders", ID: "orders-api", RuntimeKind: RuntimeHost,
		Instances:    []CreateInstanceInput{{Name: "primary", RuntimeKind: RuntimeHost, TargetResourceID: "host-1", Selector: map[string]any{"process_command_line": "orders"}}},
		Dependencies: []CreateDependencyInput{{TargetResourceID: "repo-1", DependencyKind: "repository", Binding: map[string]any{"path": "services\\orders\\"}}},
	})
	if err != nil {
		t.Fatalf("PrepareCreateInput() error = %v", err)
	}
	if got := prepared.Dependencies[0].Binding["directory"]; got != "services/orders" {
		t.Fatalf("repository directory = %#v, want services/orders", got)
	}
	if _, exists := prepared.Dependencies[0].Binding["path"]; exists {
		t.Fatal("legacy repository path should be canonicalized to directory")
	}
	for _, directory := range []string{"/services/orders", "../orders", "services/../../orders", "services\x00orders"} {
		_, err := PrepareCreateInput(CreateInput{
			ProjectID: "project-1", Name: "Orders", ID: "orders-api", RuntimeKind: RuntimeHost,
			Instances:    []CreateInstanceInput{{Name: "primary", RuntimeKind: RuntimeHost, TargetResourceID: "host-1", Selector: map[string]any{"process_command_line": "orders"}}},
			Dependencies: []CreateDependencyInput{{TargetResourceID: "repo-1", DependencyKind: "repository", Binding: map[string]any{"directory": directory}}},
		})
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("directory %q error = %v, want invalid", directory, err)
		}
	}
}

func TestPrepareCreateInputAcceptsRepositoryCommitID(t *testing.T) {
	prepared, err := PrepareCreateInput(CreateInput{
		ProjectID: "project-1", Name: "Orders", ID: "orders-api", RuntimeKind: RuntimeHost,
		Instances:    []CreateInstanceInput{{Name: "primary", RuntimeKind: RuntimeHost, TargetResourceID: "host-1", Selector: map[string]any{"process_command_line": "orders"}}},
		Dependencies: []CreateDependencyInput{{TargetResourceID: "repo-1", DependencyKind: "repository", Binding: map[string]any{"branch": " release ", "commit_id": " a1b2c3d4 "}}},
	})
	if err != nil {
		t.Fatalf("PrepareCreateInput() error = %v", err)
	}
	if got := prepared.Dependencies[0].Binding["commit_id"]; got != "a1b2c3d4" {
		t.Fatalf("repository commit_id = %#v, want a1b2c3d4", got)
	}
	if got := prepared.Dependencies[0].Binding["branch"]; got != "release" {
		t.Fatalf("repository branch = %#v, want release", got)
	}
}
