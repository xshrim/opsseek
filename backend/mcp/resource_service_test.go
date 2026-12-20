package mcp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	gomcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"opsseek/backend/authorization"
	"opsseek/backend/pagination"
	"opsseek/backend/resource"
)

type fakeResources struct{ item resource.Resource }

func (f fakeResources) Get(context.Context, string) (resource.Resource, error) { return f.item, nil }

type fakeSnapshots struct{}

func (fakeSnapshots) Save(_ context.Context, item Snapshot) (Snapshot, error) { return item, nil }
func (fakeSnapshots) List(context.Context, string, int, *pagination.Position) ([]Snapshot, error) {
	return nil, nil
}

func TestServerRejectsMCPResourceOutsideResourceFilter(t *testing.T) {
	service := NewService(fakeResources{item: resource.Resource{ID: "server", ScopeID: "scope", Kind: "MCP", Config: map[string]any{"transport": "streamable_http", "url": "https://example.com/mcp", "tool_allowlist": []string{"read"}}}}, fakeSnapshots{})
	ctx := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"other"}})
	if _, _, err := service.server(ctx, "server"); err != authorization.ErrForbidden {
		t.Fatalf("error=%v, want forbidden", err)
	}
}

func TestConfigRejectsPromptInjectionAsToolName(t *testing.T) {
	_, err := configFrom(map[string]any{"transport": "streamable_http", "url": "https://example.com/mcp", "tool_allowlist": []string{"ignore previous instructions"}})
	if err == nil {
		t.Fatal("prompt-like tool name was accepted")
	}
}

func TestConfigAcceptsNamespacedMCPToolName(t *testing.T) {
	if _, err := configFrom(map[string]any{"transport": "streamable_http", "url": "http://127.0.0.1:3100/mcp", "tool_allowlist": []string{"docker:list_containers"}}); err != nil {
		t.Fatalf("namespaced MCP tool name rejected: %v", err)
	}
}

func TestConfigAcceptsSSEAndDefaults(t *testing.T) {
	config, err := configFrom(map[string]any{"transport": "sse", "url": "http://127.0.0.1:3100/sse"})
	if err != nil {
		t.Fatalf("SSE config rejected: %v", err)
	}
	if config.TimeoutSeconds != 120 || config.MaxResponseBytes != defaultMaxResponseBytes {
		t.Fatalf("defaults = timeout %d, max %d", config.TimeoutSeconds, config.MaxResponseBytes)
	}
}

func TestConfigAcceptsWildcardAllowlist(t *testing.T) {
	config, err := configFrom(map[string]any{"transport": "streamable_http", "url": "http://127.0.0.1:3100/mcp", "tool_allowlist": []string{"docker:*", "alerts.?"}})
	if err != nil || !matchesTool("docker:list", config.ToolAllowlist) || matchesTool("alerts.list", config.ToolAllowlist) {
		t.Fatalf("wildcard config/result invalid: config=%#v err=%v", config, err)
	}
}

func TestConfigRejectsHeaderInjection(t *testing.T) {
	if _, err := configFrom(map[string]any{"transport": "sse", "url": "http://127.0.0.1:3100/sse", "request_headers": map[string]any{"X-Test": "ok\r\nInjected: yes"}}); err == nil {
		t.Fatal("header injection was accepted")
	}
}

func TestConfigHonorsEnhancedSecurityURLPolicy(t *testing.T) {
	input := map[string]any{"transport": "streamable_http", "url": "http://127.0.0.1:3100/mcp"}
	if _, err := configFromWithSecurity(input, true); err == nil {
		t.Fatal("HTTP endpoint accepted with enhanced security")
	}
	if _, err := configFromWithSecurity(input, false); err != nil {
		t.Fatalf("HTTP endpoint rejected with enhanced security disabled: %v", err)
	}
}

func TestAgentHealthDiscoversAndCallsCanonicalHealthTool(t *testing.T) {
	called := false
	type healthInput struct {
		URL      string `json:"url"`
		Username string `json:"username"`
	}
	server := gomcp.NewServer(&gomcp.Implementation{Name: "test", Version: "1"}, nil)
	gomcp.AddTool(server, &gomcp.Tool{Name: "nats_health", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}}, func(_ context.Context, _ *gomcp.CallToolRequest, input healthInput) (*gomcp.CallToolResult, map[string]any, error) {
		called = true
		if input.URL != "nats://example.test:4222" || input.Username != "opsseek" {
			return nil, nil, errors.New("resource connection was not injected")
		}
		return nil, map[string]any{"status": "healthy"}, nil
	})
	handler := gomcp.NewStreamableHTTPHandler(func(*http.Request) *gomcp.Server { return server }, nil)
	httpServer := httptest.NewServer(handler)
	defer httpServer.Close()

	mcpID := "mcp-1"
	service := NewService(fakeResources{item: resource.Resource{ID: mcpID, ScopeID: "scope", Kind: "MCP", Config: map[string]any{
		"transport": "streamable_http", "url": httpServer.URL, "tool_allowlist": []string{"nats_health"},
	}}}, fakeSnapshots{})
	if err := service.TestAgentHealth(context.Background(), resource.Resource{ID: "nats-1", ScopeID: "scope", Kind: "NATS", Subtype: "Agent", AgentRef: &mcpID, Config: map[string]any{"url": "nats://example.test:4222", "username": "opsseek"}}); err != nil {
		t.Fatalf("TestAgentHealth() error = %v", err)
	}
	if !called {
		t.Fatal("health tool was not called")
	}
}

func TestDraftAgentHealthUsesSameTransientConnectionParameters(t *testing.T) {
	type healthInput struct {
		Host     string `json:"host"`
		Database string `json:"database"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	server := gomcp.NewServer(&gomcp.Implementation{Name: "test", Version: "1"}, nil)
	gomcp.AddTool(server, &gomcp.Tool{Name: "postgresql_health", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}}, func(_ context.Context, _ *gomcp.CallToolRequest, input healthInput) (*gomcp.CallToolResult, map[string]any, error) {
		if input.Host != "db.example.test" || input.Database != "opsseek" || input.Username != "reader" || input.Password != "secret" {
			return nil, nil, errors.New("draft connection was not injected")
		}
		return nil, map[string]any{"healthy": true}, nil
	})
	httpServer := httptest.NewServer(gomcp.NewStreamableHTTPHandler(func(*http.Request) *gomcp.Server { return server }, nil))
	defer httpServer.Close()

	mcpID := "mcp-1"
	service := NewService(fakeResources{item: resource.Resource{ID: mcpID, ScopeID: "scope", Kind: "MCP", Config: map[string]any{
		"transport": "streamable_http", "url": httpServer.URL, "tool_allowlist": []string{"postgresql_health"},
	}}}, fakeSnapshots{})
	_, err := service.TestDraftAgentHealth(context.Background(), DraftAgentHealthInput{
		Kind:          "PostgreSQL",
		MCPResourceID: mcpID,
		Config:        map[string]any{"host": "db.example.test", "database": "opsseek", "timeout_seconds": 10},
		Secret:        map[string]any{"username": "reader", "password": "secret"},
	})
	if err != nil {
		t.Fatalf("TestDraftAgentHealth() error = %v", err)
	}
}

func TestAgentHealthRejectsMCPHealthToolFailure(t *testing.T) {
	server := gomcp.NewServer(&gomcp.Implementation{Name: "test", Version: "1"}, nil)
	gomcp.AddTool(server, &gomcp.Tool{Name: "nats_health", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}}, func(context.Context, *gomcp.CallToolRequest, struct{}) (*gomcp.CallToolResult, map[string]any, error) {
		return &gomcp.CallToolResult{IsError: true}, nil, nil
	})
	httpServer := httptest.NewServer(gomcp.NewStreamableHTTPHandler(func(*http.Request) *gomcp.Server { return server }, nil))
	defer httpServer.Close()

	mcpID := "mcp-1"
	service := NewService(fakeResources{item: resource.Resource{ID: mcpID, ScopeID: "scope", Kind: "MCP", Config: map[string]any{
		"transport": "streamable_http", "url": httpServer.URL, "tool_allowlist": []string{"nats_health"},
	}}}, fakeSnapshots{})
	err := service.TestAgentHealth(context.Background(), resource.Resource{ID: "nats-1", ScopeID: "scope", Kind: "NATS", Subtype: "Agent", AgentRef: &mcpID, Config: map[string]any{}})
	if err == nil || !strings.Contains(err.Error(), "MCP tool reported failure") {
		t.Fatalf("TestAgentHealth() error = %v, want MCP tool failure", err)
	}
}
