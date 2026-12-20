package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"opsseek/backend/authorization"
)

func TestPolicyGatewayEnforcesAuthorizationAndEmitsToolEvents(t *testing.T) {
	registry := NewToolRegistry()
	if err := registry.Register("resource-1", ToolFunc{Def: ToolDefinition{Name: "read", Source: "test", ReadOnly: true}, Fn: func(context.Context, map[string]any) (ToolResult, error) {
		return ToolResult{Output: map[string]any{"ok": true}, Untrusted: true}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	var events []Event
	gateway := NewPolicyGateway(registry, func(_ context.Context, call ToolCall, definition ToolDefinition) error {
		if call.ScopeID != "scope-1" || !definition.ReadOnly {
			return errors.New("unexpected policy input")
		}
		return nil
	}, time.Second, 1024, 1)
	result, err := gateway.Invoke(context.Background(), ToolCall{ScopeID: "scope-1", ResourceID: "resource-1", Name: "read", Arguments: map[string]any{"query": "orders", "limit": 5}, EventSink: func(event Event) error {
		events = append(events, event)
		return nil
	}})
	if err != nil || result.Untrusted != true || len(events) != 3 {
		t.Fatalf("result=%+v err=%v events=%+v", result, err, events)
	}
	if events[0].Type != "tool.requested" || events[1].Type != "tool.started" || events[2].Type != "tool.completed" {
		t.Fatalf("unexpected events=%+v", events)
	}
	for _, event := range events {
		arguments, ok := event.Payload["arguments"].(map[string]any)
		if !ok || arguments["query"] != "orders" {
			t.Fatalf("tool event did not preserve arguments: %+v", event)
		}
		if limit := arguments["limit"]; limit != 5 && limit != float64(5) {
			t.Fatalf("tool event did not preserve numeric argument: %+v", event)
		}
	}
	output, ok := events[2].Payload["output"].(map[string]any)
	if !ok || output["ok"] != true {
		t.Fatalf("tool.completed did not include tool output: %+v", events[2])
	}
}

func TestPolicyGatewayInvalidCallEmitsRequestedAndFailed(t *testing.T) {
	gateway := NewPolicyGateway(NewToolRegistry(), nil, time.Second, 1024, 1)
	var events []Event
	_, err := gateway.Invoke(context.Background(), ToolCall{
		ExecutionID: "exec-invalid", Name: "missing", EventSink: func(event Event) error {
			events = append(events, event)
			return nil
		},
	})
	if !errors.Is(err, ErrToolInvalid) {
		t.Fatalf("error=%v, want ErrToolInvalid", err)
	}
	if len(events) != 2 || events[0].Type != "tool.requested" || events[1].Type != "tool.failed" {
		t.Fatalf("events=%+v, want requested then failed", events)
	}
	if events[1].Payload["error_code"] != "tool_validation" {
		t.Fatalf("invalid call error payload=%+v", events[1].Payload)
	}
}

func TestPolicyGatewayIncludesDatabaseScopeInObservation(t *testing.T) {
	registry := NewToolRegistry()
	err := registry.Register("db", ToolFunc{Def: ToolDefinition{Name: "read", Source: "test", ReadOnly: true}, Fn: func(context.Context, map[string]any) (ToolResult, error) {
		return ToolResult{Output: map[string]any{"count": 3}, Scope: map[string]any{"database": "business"}}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	gateway := NewPolicyGateway(registry, nil, time.Second, 4096, 1)
	result, err := gateway.Invoke(context.Background(), ToolCall{ResourceID: "db", Name: "read"})
	if err != nil {
		t.Fatal(err)
	}
	output := result.Output.(map[string]any)
	if output["scope"].(map[string]any)["database"] != "business" || output["data"].(map[string]any)["count"] != 3 {
		t.Fatalf("scope/data lost: %v", output)
	}
}

func TestPolicyGatewayAuditsProviderModelTimingAndErrors(t *testing.T) {
	registry := NewToolRegistry()
	if err := registry.Register("resource-1", ToolFunc{Def: ToolDefinition{Name: "read", Source: "test"}, Fn: func(context.Context, map[string]any) (ToolResult, error) {
		return ToolResult{Output: map[string]any{"password": "hidden"}}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	audit := &memoryToolCallStore{}
	gateway := NewPolicyGateway(registry, nil, time.Second, 1024, 1)
	gateway.AuditStore = audit
	if _, err := gateway.Invoke(context.Background(), ToolCall{ExecutionID: "exec-1", Sequence: 2, ScopeID: "scope-1", ResourceID: "resource-1", Name: "read", ProviderID: "provider-1", ModelName: "model-a", Arguments: map[string]any{"api-key": "secret"}}); err != nil {
		t.Fatal(err)
	}
	if len(audit.records) != 1 {
		t.Fatalf("audit records=%+v", audit.records)
	}
	record := audit.records[0]
	if record.ProviderID != "provider-1" || record.ModelName != "model-a" || record.DurationMS < 0 || record.StartedAt.IsZero() || record.CompletedAt.IsZero() {
		t.Fatalf("audit timing/provider details=%+v", record)
	}
	if record.Arguments["api-key"] != "secret" {
		t.Fatalf("in-memory audit should retain source values before persistence: %+v", record.Arguments)
	}
}

func TestPolicyGatewayAuditsRejectedPlaceholderArguments(t *testing.T) {
	audit := &memoryToolCallStore{}
	var events []Event
	gateway := NewPolicyGateway(NewToolRegistry(), nil, time.Second, 1024, 1)
	gateway.AuditStore = audit
	_, err := gateway.Invoke(context.Background(), ToolCall{
		ExecutionID: "exec-placeholder", ResourceID: "resource-1", Name: "docker_container_inspect",
		Arguments: map[string]any{"container_id": "container_id"},
		EventSink: func(event Event) error { events = append(events, event); return nil },
	})
	if err == nil || len(events) != 2 || events[0].Type != "tool.requested" || events[1].Type != "tool.failed" {
		t.Fatalf("rejected call err=%v events=%+v", err, events)
	}
	if len(audit.records) != 1 || audit.records[0].ErrorCode != "tool_validation" {
		t.Fatalf("rejected call audit=%+v", audit.records)
	}
}

func TestAuthorizeResourceUseUsesResourceAndScopeFilters(t *testing.T) {
	resource := ContextResource{ID: "resource-1", ScopeID: "scope-1"}
	resourceUseAllowed := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{ResourceIDs: []string{"resource-2"}})
	resourceUseAllowed = authorization.WithResourceUseFilter(resourceUseAllowed, authorization.ResourceFilter{ResourceIDs: []string{"resource-1"}})
	if err := AuthorizeResourceUse(resourceUseAllowed, resource); err != nil {
		t.Fatalf("resource-use permission was ignored: %v", err)
	}
	resourceUseDenied := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{ResourceIDs: []string{"resource-1"}})
	resourceUseDenied = authorization.WithResourceUseFilter(resourceUseDenied, authorization.ResourceFilter{ResourceIDs: []string{"resource-2"}})
	if !errors.Is(AuthorizeResourceUse(resourceUseDenied, resource), authorization.ErrForbidden) {
		t.Fatal("resource-use denial was ignored")
	}
	allowed := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{ResourceIDs: []string{"resource-1"}})
	if err := AuthorizeResourceUse(allowed, resource); err != nil {
		t.Fatalf("allowed resource rejected: %v", err)
	}
	denied := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{ResourceIDs: []string{"resource-2"}})
	if !errors.Is(AuthorizeResourceUse(denied, resource), authorization.ErrForbidden) {
		t.Fatal("denied resource was accepted")
	}
	scopeDenied := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{ScopeIDs: []string{"scope-2"}})
	if !errors.Is(AuthorizeResourceUse(scopeDenied, resource), authorization.ErrForbidden) {
		t.Fatal("denied scope was accepted")
	}
}

func TestNewContextToolingUsesResourceUsePolicy(t *testing.T) {
	tooling := NewContextTooling(fakeContextResourceReader{resources: map[string]ContextResource{
		"resource-1": {ID: "resource-1", ScopeID: "scope-1", Kind: "PostgreSQL"},
	}})
	if tooling.Registry == nil || tooling.Gateway == nil || tooling.Resolver.Registry != tooling.Registry {
		t.Fatal("context tooling was not composed with shared registry")
	}
	if tooling.Gateway.Timeout != 60*time.Second {
		t.Fatalf("context tool gateway timeout = %s, want 60s", tooling.Gateway.Timeout)
	}
	if err := tooling.Registry.Register("resource-1", ToolFunc{Def: ToolDefinition{Name: "read", Source: "test", ResourceID: "resource-1"}, Fn: func(context.Context, map[string]any) (ToolResult, error) {
		return ToolResult{Output: "ok"}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	allowed := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{ResourceIDs: []string{"resource-1"}})
	if _, err := tooling.Gateway.Invoke(allowed, ToolCall{ScopeID: "scope-1", ResourceID: "resource-1", Name: "read"}); err != nil {
		t.Fatalf("allowed invocation failed: %v", err)
	}
	denied := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{ResourceIDs: []string{"resource-2"}})
	if _, err := tooling.Gateway.Invoke(denied, ToolCall{ScopeID: "scope-1", ResourceID: "resource-1", Name: "read"}); !errors.Is(err, ErrToolDenied) {
		t.Fatalf("denied invocation error=%v, want ErrToolDenied", err)
	}
}

func TestPolicyGatewayRejectsOversizedOutput(t *testing.T) {
	registry := NewToolRegistry()
	if err := registry.Register("resource-1", ToolFunc{Def: ToolDefinition{Name: "large", Source: "test"}, Fn: func(context.Context, map[string]any) (ToolResult, error) {
		return ToolResult{Output: "too large"}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	gateway := NewPolicyGateway(registry, nil, time.Second, 2, 1)
	if _, err := gateway.Invoke(context.Background(), ToolCall{ResourceID: "resource-1", Name: "large"}); !errors.Is(err, ErrToolLimited) {
		t.Fatalf("error=%v, want ErrToolLimited", err)
	}
}

func TestRedactValueRecursesThroughTypedJSONValues(t *testing.T) {
	type credentials struct {
		Password string `json:"password"`
		APIKey   string `json:"api_key"`
	}
	type output struct {
		Credentials credentials   `json:"credentials"`
		Items       []credentials `json:"items"`
	}
	redacted := redactValue(output{
		Credentials: credentials{Password: "password-value", APIKey: "api-key-value"},
		Items:       []credentials{{Password: "nested-password", APIKey: "nested-api-key"}},
	})
	encoded, err := json.Marshal(redacted)
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	for _, secret := range []string{"password-value", "api-key-value", "nested-password", "nested-api-key"} {
		if strings.Contains(text, secret) {
			t.Fatalf("typed secret was not redacted: %s", text)
		}
	}
	if !strings.Contains(text, "[REDACTED]") {
		t.Fatalf("redaction marker missing: %s", text)
	}
}

func TestToolRegistryRejectsEmptyResourceAndSupportsRefresh(t *testing.T) {
	registry := NewToolRegistry()
	tool := ToolFunc{Def: ToolDefinition{Name: "read", Source: "test"}, Fn: func(context.Context, map[string]any) (ToolResult, error) {
		return ToolResult{Output: "v1"}, nil
	}}
	if err := registry.Register("", tool); !errors.Is(err, ErrToolInvalid) {
		t.Fatalf("empty resource registration error=%v, want ErrToolInvalid", err)
	}
	if err := registry.Register("resource-1", tool); err != nil {
		t.Fatal(err)
	}
	refreshed := ToolFunc{Def: ToolDefinition{Name: "read", Source: "test", Description: "refreshed"}, Fn: tool.Fn}
	if err := registry.Upsert("resource-1", refreshed); err != nil {
		t.Fatal(err)
	}
	if got := registry.List("resource-1"); len(got) != 1 || got[0].Description != "refreshed" {
		t.Fatalf("registry after refresh=%+v", got)
	}
}

type fakeContextResourceReader struct {
	resources       map[string]ContextResource
	batchReads      *int
	individualReads *int
}

type memoryToolCallStore struct{ records []ToolCallRecord }

func (m *memoryToolCallStore) RecordToolCall(_ context.Context, record ToolCallRecord) error {
	m.records = append(m.records, record)
	return nil
}
func (m *memoryToolCallStore) ListToolCalls(_ context.Context, _ string, _, _ int) ([]ToolCallRecord, error) {
	return m.records, nil
}

func (f fakeContextResourceReader) Get(_ context.Context, id string) (ContextResource, error) {
	if f.individualReads != nil {
		*f.individualReads++
	}
	resource, ok := f.resources[id]
	if !ok {
		return ContextResource{}, errors.New("resource not found")
	}
	return resource, nil
}

func (f fakeContextResourceReader) GetMetadataMany(_ context.Context, ids []string) ([]ContextResource, error) {
	if f.batchReads != nil {
		*f.batchReads++
	}
	items := make([]ContextResource, 0, len(ids))
	for _, id := range ids {
		if item, ok := f.resources[id]; ok {
			items = append(items, item)
		}
	}
	return items, nil
}

type fakeContextProvider struct{}

func (fakeContextProvider) Kinds() []string       { return []string{"PostgreSQL"} }
func (fakeContextProvider) AccessModes() []string { return []string{"direct"} }
func (fakeContextProvider) Resolve(_ context.Context, resource ContextResource) ([]Tool, []ContextFact, error) {
	return []Tool{ToolFunc{Def: ToolDefinition{Name: "postgres.inspect", Source: "connector", ResourceID: resource.ID}}}, []ContextFact{{ResourceID: resource.ID, Kind: resource.Kind, Untrusted: true}}, nil
}

func TestResourceContextResolverDeduplicatesAndAuthorizesResources(t *testing.T) {
	registry := NewToolRegistry()
	resolver := ResourceContextResolver{
		Resources: fakeContextResourceReader{resources: map[string]ContextResource{"resource-1": {ID: "resource-1", ScopeID: "scope-1", Kind: "PostgreSQL"}}},
		Providers: []ContextProvider{fakeContextProvider{}},
		Registry:  registry,
		Authorize: func(_ context.Context, resource ContextResource) error {
			if resource.ScopeID != "scope-1" {
				return errors.New("forbidden")
			}
			return nil
		},
	}
	resolved, err := resolver.Resolve(context.Background(), ContextRequest{ResourceIDs: []string{"resource-1", "resource-1"}})
	if err != nil || len(resolved.Resources) != 1 || len(resolved.Tools) != 1 || len(resolved.Facts) != 1 {
		t.Fatalf("resolved=%+v err=%v", resolved, err)
	}
	if resolved.tool("resource-1", "postgres.inspect") == nil {
		t.Fatal("resolved tool was not bound to the execution")
	}
	if _, err := resolver.Resolve(context.Background(), ContextRequest{ResourceIDs: []string{"resource-1"}}); err != nil {
		t.Fatalf("re-resolving a shared resource should refresh tools: %v", err)
	}
}

func TestResourceContextResolverRestrictsWorkerDomainBeforeResolvingTools(t *testing.T) {
	resolver := ResourceContextResolver{
		Resources: fakeContextResourceReader{resources: map[string]ContextResource{
			"database": {ID: "database", ScopeID: "scope-1", Kind: "PostgreSQL"},
			"cache":    {ID: "cache", ScopeID: "scope-1", Kind: "Redis"},
		}},
		Providers: []ContextProvider{fakeContextProvider{}},
	}
	resolved, err := resolver.Resolve(context.Background(), ContextRequest{
		ResourceIDs: []string{"database", "cache"}, AllowedKinds: []string{"postgresql"}, RestrictKinds: true,
	})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if len(resolved.Resources) != 1 || resolved.Resources[0].ID != "database" || len(resolved.Tools) != 1 || resolved.Tools[0].ResourceID != "database" {
		t.Fatalf("restricted context included an unrelated resource: %+v", resolved)
	}
}

func TestResourceContextResolverMetadataOnlySkipsProviderResolution(t *testing.T) {
	resolver := ResourceContextResolver{
		Resources: fakeContextResourceReader{resources: map[string]ContextResource{
			"database": {ID: "database", ScopeID: "scope-1", Kind: "PostgreSQL"},
		}},
		Providers: []ContextProvider{fakeContextProvider{}},
	}
	resolved, err := resolver.Resolve(context.Background(), ContextRequest{ResourceIDs: []string{"database"}, MetadataOnly: true})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if len(resolved.Resources) != 1 || len(resolved.Tools) != 0 || len(resolved.Facts) != 0 {
		t.Fatalf("metadata-only resolution invoked resource providers: %+v", resolved)
	}
}

func TestResourceContextResolverLoadsMetadataInOneBatch(t *testing.T) {
	batchReads, individualReads := 0, 0
	resolver := ResourceContextResolver{Resources: fakeContextResourceReader{
		resources: map[string]ContextResource{
			"database-1": {ID: "database-1", ScopeID: "scope-1", Kind: "PostgreSQL", Name: "one"},
			"database-2": {ID: "database-2", ScopeID: "scope-1", Kind: "Redis", Name: "two"},
		},
		batchReads: &batchReads, individualReads: &individualReads,
	}}
	resolved, err := resolver.Resolve(context.Background(), ContextRequest{
		ResourceIDs: []string{"database-1", "database-2"}, MetadataOnly: true,
	})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	defer resolved.close()
	if batchReads != 1 || individualReads != 0 || len(resolved.Resources) != 2 {
		t.Fatalf("batch reads=%d individual reads=%d resources=%+v", batchReads, individualReads, resolved.Resources)
	}
}

type accessModeContextProvider struct {
	kinds []string
	modes []string
}

func (p accessModeContextProvider) Kinds() []string       { return p.kinds }
func (p accessModeContextProvider) AccessModes() []string { return p.modes }
func (p accessModeContextProvider) Resolve(_ context.Context, resource ContextResource) ([]Tool, []ContextFact, error) {
	return []Tool{ToolFunc{Def: ToolDefinition{Name: "read", Source: "test", ResourceID: resource.ID}}}, nil, nil
}

func TestResourceContextResolverSelectsProviderByAccessMode(t *testing.T) {
	serverID := "mcp-server-1"
	resources := fakeContextResourceReader{resources: map[string]ContextResource{
		"direct-1": {ID: "direct-1", ScopeID: "scope-1", Kind: "Docker", Subtype: "direct"},
		"agent-1":  {ID: "agent-1", ScopeID: "scope-1", Kind: "Docker", Subtype: "agent", AgentRef: &serverID},
	}}
	direct := accessModeContextProvider{kinds: []string{"Docker"}, modes: []string{"direct"}}
	agent := accessModeContextProvider{kinds: []string{"Docker"}, modes: []string{"agent"}}
	resolver := ResourceContextResolver{Resources: resources, Providers: []ContextProvider{direct, agent}}
	resolved, err := resolver.Resolve(context.Background(), ContextRequest{ResourceIDs: []string{"direct-1", "agent-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved.Tools) != 2 {
		t.Fatalf("tools=%+v, want one tool per resource", resolved.Tools)
	}
}

func TestResourceContextResolverDoesNotFallbackAgentToUnconstrainedProvider(t *testing.T) {
	serverID := "mcp-server-1"
	resolver := ResourceContextResolver{
		Resources: fakeContextResourceReader{resources: map[string]ContextResource{
			"agent-1": {ID: "agent-1", ScopeID: "scope-1", Kind: "Docker", Subtype: "agent", AgentRef: &serverID},
		}},
		Providers: []ContextProvider{fakeContextProvider{}},
	}
	if _, err := resolver.Resolve(context.Background(), ContextRequest{ResourceIDs: []string{"agent-1"}}); err == nil {
		t.Fatal("agent without an MCP provider was silently accepted")
	}
}

type fixedToolProvider struct {
	accessModeContextProvider
	value string
}

func (p fixedToolProvider) Resolve(_ context.Context, resource ContextResource) ([]Tool, []ContextFact, error) {
	return []Tool{ToolFunc{Def: ToolDefinition{Name: "host_processes", Source: "test", ResourceID: resource.ID, ReadOnly: true}, Fn: func(context.Context, map[string]any) (ToolResult, error) {
		return ToolResult{Output: p.value}, nil
	}}}, nil, nil
}

func TestResourceToolInvokerSelectsSourceProviderWithoutCallerTransportBranch(t *testing.T) {
	direct := fixedToolProvider{accessModeContextProvider: accessModeContextProvider{kinds: []string{"Host"}, modes: []string{"direct"}}, value: "direct"}
	agent := fixedToolProvider{accessModeContextProvider: accessModeContextProvider{kinds: []string{"Host"}, modes: []string{"agent"}}, value: "agent"}
	invoker := NewResourceToolInvoker(direct, agent)
	for _, source := range []ContextResource{{ID: "direct-host", Kind: "Host", Subtype: "direct"}, {ID: "agent-host", Kind: "Host", Subtype: "agent"}} {
		result, err := invoker.InvokeFixed(context.Background(), source, "host_processes", map[string]any{"keyword": "orders"})
		if err != nil || result.Output != source.Subtype {
			t.Fatalf("source=%s result=%+v err=%v", source.ID, result, err)
		}
	}
}

func TestResourceToolInvokerDoesNotFallbackAgentToDirectProvider(t *testing.T) {
	invoker := NewResourceToolInvoker(fixedToolProvider{accessModeContextProvider: accessModeContextProvider{kinds: []string{"Host"}, modes: []string{"direct"}}, value: "direct"})
	if _, err := invoker.InvokeFixed(context.Background(), ContextResource{ID: "agent-host", Kind: "Host", Subtype: "agent"}, "host_processes", nil); err == nil {
		t.Fatal("agent resource silently fell back to the direct provider")
	}
}

func TestResourceContextResolverAppliesRelationshipBinding(t *testing.T) {
	resolver := NewResourceContextResolver(fakeContextResourceReader{resources: map[string]ContextResource{
		"repo-1": {ID: "repo-1", Kind: "Repository", Name: "services"},
	}}, nil, fixedToolProvider{})
	resolved, err := resolver.Resolve(context.Background(), ContextRequest{
		ResourceIDs:      []string{"repo-1"},
		ResourceBindings: map[string]map[string]any{"repo-1": {"directory": "services/orders"}},
		MetadataOnly:     true,
	})
	if err != nil || len(resolved.Resources) != 1 || resolved.Resources[0].Binding["directory"] != "services/orders" {
		t.Fatalf("resolved resource=%#v err=%v, want relationship binding", resolved.Resources, err)
	}
}

func TestResolvedContextKeepsExecutionLocalToolBinding(t *testing.T) {
	resolver := ResourceContextResolver{
		Resources: fakeContextResourceReader{resources: map[string]ContextResource{
			"repo": {ID: "repo", Kind: "Repository", Subtype: "direct"},
		}},
		Providers: []ContextProvider{bindingToolProvider{}},
	}
	first, err := resolver.Resolve(context.Background(), ContextRequest{ResourceIDs: []string{"repo"}, ResourceBindings: map[string]map[string]any{"repo": {"directory": "orders"}}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := resolver.Resolve(context.Background(), ContextRequest{ResourceIDs: []string{"repo"}, ResourceBindings: map[string]map[string]any{"repo": {"directory": "payments"}}})
	if err != nil {
		t.Fatal(err)
	}
	_ = second
	gateway := NewPolicyGateway(NewToolRegistry(), nil, 0, 4096, 1)
	result, err := gateway.Invoke(context.Background(), ToolCall{
		ResourceID: "repo", Name: "read", implementation: first.tool("repo", "read"),
	})
	if err != nil || result.Output != "orders" {
		t.Fatalf("execution-local tool binding = %#v, err=%v", result.Output, err)
	}
}

type bindingToolProvider struct{}

func (bindingToolProvider) Kinds() []string       { return []string{"Repository"} }
func (bindingToolProvider) AccessModes() []string { return []string{"direct"} }
func (bindingToolProvider) Resolve(_ context.Context, resource ContextResource) ([]Tool, []ContextFact, error) {
	directory, _ := resource.Binding["directory"].(string)
	return []Tool{ToolFunc{Def: ToolDefinition{Name: "read", Source: "test", ResourceID: resource.ID}, Fn: func(context.Context, map[string]any) (ToolResult, error) {
		return ToolResult{Output: directory}, nil
	}}}, nil, nil
}
