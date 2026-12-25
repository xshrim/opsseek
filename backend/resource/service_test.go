package resource

import (
	"context"
	"errors"
	"testing"

	"opsseek/backend/authorization"
)

type resourceUpdateStore struct {
	Store
	referenced bool
}

func (s resourceUpdateStore) Get(_ context.Context, id string) (Resource, error) {
	return Resource{ID: id, ScopeID: "team", Kind: "Redis", Form: "Direct", Status: "active"}, nil
}

func (s resourceUpdateStore) IsReferenced(context.Context, string) (bool, error) {
	return s.referenced, nil
}

func TestResourceUpdateWithExplicitGrant(t *testing.T) {
	ctx := authorization.WithResourceFilter(t.Context(), authorization.ResourceFilter{
		Permission:  authorization.ResourceUpdate,
		ResourceIDs: []string{"shared"},
		ScopeIDs:    []string{"project"},
	})
	service := NewService(resourceUpdateStore{}, nil)
	name, owner := "renamed", "team"
	_, patch, err := service.prepareUpdate(ctx, "shared", UpdateInput{ScopeID: &owner, Name: &name})
	if err != nil || patch.ScopeID != nil || patch.Name == nil || *patch.Name != name {
		t.Fatalf("edit in place: patch=%+v error=%v", patch, err)
	}
	other := "other"
	if _, _, err := service.prepareUpdate(ctx, "shared", UpdateInput{ScopeID: &other}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("move outside allowed scopes: %v", err)
	}
	project := "project"
	_, patch, err = service.prepareUpdate(ctx, "shared", UpdateInput{ScopeID: &project})
	if err != nil || patch.ScopeID == nil || *patch.ScopeID != project {
		t.Fatalf("authorized move: patch=%+v error=%v", patch, err)
	}
}

func TestResourceStatusOnlyUpdate(t *testing.T) {
	store := &resourceUpdateStore{}
	service := NewService(store, nil)
	ctx := t.Context()
	for _, status := range []string{"disabled", "active"} {
		_, patch, err := service.prepareUpdate(ctx, "shared", UpdateInput{Status: &status})
		if err != nil || patch.Status == nil || *patch.Status != status {
			t.Fatalf("status %s: patch=%+v error=%v", status, patch, err)
		}
	}
	store.referenced = true
	disabled := "disabled"
	if _, _, err := service.prepareUpdate(ctx, "shared", UpdateInput{Status: &disabled}); err == nil {
		t.Fatal("cannot disable a referenced resource")
	}
	if _, _, err := service.prepareUpdate(ctx, "shared", UpdateInput{}); err == nil {
		t.Fatal("expected empty update to fail")
	}
}

func TestValidateAccessConfigRequiresDirectTargets(t *testing.T) {
	for _, test := range []struct {
		kind   string
		config map[string]any
	}{
		{kind: "Elasticsearch", config: map[string]any{}},
		{kind: "Artifact", config: map[string]any{"url": "ftp://registry.example", "provider": "generic", "namespace": "team"}},
		{kind: "RabbitMQ", config: map[string]any{}},
		{kind: "NATS", config: map[string]any{"url": "http://nats.example"}},
		{kind: "Nacos", config: map[string]any{}},
		{kind: "MinIO", config: map[string]any{}},
		{kind: "MinIO", config: map[string]any{"endpoint": "https://minio.example/storage"}},
		{kind: "Kafka", config: map[string]any{}},
		{kind: "RocketMQ", config: map[string]any{}},
		{kind: "PostgreSQL", config: map[string]any{"host": "db"}},
		{kind: "Oracle", config: map[string]any{"host": "db"}},
	} {
		if err := validateAccessConfig(test.kind, AccessModeDirect, test.config); err == nil {
			t.Errorf("validateAccessConfig(%s, %#v) returned nil", test.kind, test.config)
		}
	}

	valid := []struct {
		kind   string
		config map[string]any
	}{
		{kind: "Elasticsearch", config: map[string]any{"url": "elasticsearch:9200"}},
		{kind: "Artifact", config: map[string]any{"url": "registry.example", "provider": "generic", "namespace": "team"}},
		{kind: "Nacos", config: map[string]any{"host": "nacos:8848"}},
		{kind: "MinIO", config: map[string]any{"endpoint": "minio:9000"}},
		{kind: "Kafka", config: map[string]any{"brokers": []any{"kafka:9092"}}},
		{kind: "RocketMQ", config: map[string]any{"namesrv_addrs": []any{"rocketmq:9876"}}},
		{kind: "PostgreSQL", config: map[string]any{"host": "db", "database": "opsseek"}},
		{kind: "Oracle", config: map[string]any{"host": "db", "service_name": "ORCL"}},
		{kind: "NATS", config: map[string]any{"url": "nats://nats.example:4222", "monitoring_url": "nats.example:8222"}},
	}
	for _, test := range valid {
		if err := validateAccessConfig(test.kind, AccessModeDirect, test.config); err != nil {
			t.Errorf("validateAccessConfig(%s, %#v) = %v", test.kind, test.config, err)
		}
	}
	for _, config := range []map[string]any{
		{"url": "registry.example", "namespace": "team"},
		{"url": "registry.example", "provider": "generic"},
	} {
		if err := validateAccessConfig("Artifact", AccessModeDirect, config); err == nil {
			t.Errorf("validateAccessConfig(Artifact, %#v) accepted incomplete configuration", config)
		}
	}
	if err := validateAccessConfig("Kafka", AccessModeDirect, map[string]any{"brokers": []string{"kafka:9092"}}); err != nil {
		t.Fatalf("validateAccessConfig accepts typed broker arrays: %v", err)
	}
	if err := validateAccessConfig("RocketMQ", AccessModeDirect, map[string]any{"namesrv_addrs": []string{"rocket:9876"}}); err != nil {
		t.Fatalf("validateAccessConfig accepts typed nameserver arrays: %v", err)
	}
}

func TestValidateAccessConfigAllowsAgentWithoutLocalTarget(t *testing.T) {
	for _, kind := range []string{"Elasticsearch", "Nacos", "MinIO", "Kafka", "RocketMQ", "PostgreSQL", "MongoDB", "Oracle"} {
		if err := validateAccessConfig(kind, AccessModeAgent, map[string]any{}); err != nil {
			t.Errorf("validateAccessConfig(%s Agent) = %v", kind, err)
		}
	}
}

type proxyUpdateStore struct {
	Store
	current Resource
}

func (s proxyUpdateStore) Get(_ context.Context, id string) (Resource, error) {
	if id == s.current.ID {
		return s.current, nil
	}
	return Resource{ID: id, ScopeID: s.current.ScopeID, Kind: "MCP", Status: "active"}, nil
}

func (proxyUpdateStore) GetSchema(context.Context, string, int) (Schema, error) {
	return Schema{Kind: "Nginx", Schema: map[string]any{
		"type":                 "object",
		"additionalProperties": true,
	}}, nil
}

func TestProxyModeSwitchRemovesPreviousModeConfig(t *testing.T) {
	agent := "mcp-1"
	service := NewService(proxyUpdateStore{current: Resource{
		ID:                   "proxy-1",
		ScopeID:              "scope",
		Kind:                 "Nginx",
		Form:                 AccessModeDirect,
		CredentialConfigured: true,
		Config: map[string]any{
			"hosts":           []any{"server-1"},
			"port":            float64(22),
			"username":        "ops",
			"auth_method":     "password",
			"service_name":    "nginx",
			"config_path":     "/etc/nginx/nginx.conf",
			"access_log":      "/var/log/nginx/access.log",
			"error_log":       "/var/log/nginx/error.log",
			"timeout_seconds": float64(30),
		},
	}}, nil)
	form := "Agent"
	config := map[string]any{"replica_refs": []any{}}
	agentRef := &agent
	_, patch, err := service.prepareUpdate(t.Context(), "proxy-1", UpdateInput{
		Form:     &form,
		AgentRef: &agentRef,
		Config:   &config,
	})
	if err != nil {
		t.Fatalf("Direct to Agent: %v", err)
	}
	if got := patch.Config; got == nil || len(*got) != 1 {
		t.Fatalf("Direct to Agent config = %#v, want only replica_refs", got)
	}
	if _, ok := (*patch.Config)["hosts"]; ok {
		t.Fatal("Direct SSH fields leaked into Agent config")
	}
	if !patch.ClearCredential {
		t.Fatal("Direct SSH credentials leaked into Agent mode")
	}

	service = NewService(proxyUpdateStore{current: Resource{
		ID:       "proxy-1",
		ScopeID:  "scope",
		Kind:     "Nginx",
		Form:     AccessModeAgent,
		AgentRef: &agent,
		Config:   map[string]any{"replica_refs": []any{}},
	}}, nil)
	direct := "Direct"
	directConfig := map[string]any{
		"hosts":        []any{"server-1"},
		"port":         float64(22),
		"username":     "ops",
		"auth_method":  "password",
		"service_name": "nginx",
		"config_path":  "/etc/nginx/nginx.conf",
		"access_log":   "/var/log/nginx/access.log",
		"error_log":    "/var/log/nginx/error.log",
	}
	_, patch, err = service.prepareUpdate(t.Context(), "proxy-1", UpdateInput{
		Form:   &direct,
		Config: &directConfig,
	})
	if err != nil {
		t.Fatalf("Agent to Direct: %v", err)
	}
	if patch.Config == nil {
		t.Fatal("Agent to Direct config is nil")
	}
	if _, ok := (*patch.Config)["replica_refs"]; ok {
		t.Fatal("Agent replica refs leaked into Direct config")
	}
}
