package resource

import (
	"strings"
	"testing"
)

func TestValidateConfigRequiredAndPropertyTypes(t *testing.T) {
	schema := Schema{Kind: "Test", Schema: map[string]any{
		"type":                 "object",
		"required":             []any{"endpoint"},
		"additionalProperties": false,
		"properties": map[string]any{
			"endpoint": map[string]any{"type": "string"},
			"secure":   map[string]any{"type": "boolean"},
		},
	}}
	if err := validateConfig(map[string]any{"endpoint": "https://example.test", "secure": true}, schema); err != nil {
		t.Fatalf("validateConfig(valid) error = %v", err)
	}
	if err := validateConfig(map[string]any{}, schema); err == nil {
		t.Fatal("validateConfig(missing required) error = nil")
	}
	if err := validateConfig(map[string]any{"endpoint": 3}, schema); err == nil {
		t.Fatal("validateConfig(wrong type) error = nil")
	}
	if err := validateConfig(map[string]any{"endpoint": "ok", "unknown": true}, schema); err == nil {
		t.Fatal("validateConfig(unknown property) error = nil")
	}
}

func TestValidateConfigAllowsRegisteredPermissiveSchema(t *testing.T) {
	schema := Schema{Kind: "Redis", Schema: map[string]any{"type": "object", "additionalProperties": true}}
	if err := validateConfig(map[string]any{"address": "redis:6379", "database": 0}, schema); err != nil {
		t.Fatalf("validateConfig(permissive) error = %v", err)
	}
}

func TestValidateConfigEnforcesNestedSchemaConstraints(t *testing.T) {
	schema := Schema{Kind: "Nested", Schema: map[string]any{
		"$schema": "https://json-schema.org/draft/2020-12/schema",
		"type":    "object", "additionalProperties": false,
		"required": []any{"models"},
		"properties": map[string]any{
			"models": map[string]any{
				"type": "array", "minItems": 1,
				"items": map[string]any{
					"type": "object", "additionalProperties": false,
					"required":   []any{"name"},
					"properties": map[string]any{"name": map[string]any{"type": "string", "minLength": 1}},
				},
			},
		},
	}}
	if err := validateConfig(map[string]any{"models": []any{map[string]any{"name": "gpt"}}}, schema); err != nil {
		t.Fatalf("validateConfig(valid nested) error = %v", err)
	}
	if err := validateConfig(map[string]any{"models": []any{map[string]any{}}}, schema); err == nil {
		t.Fatal("validateConfig(missing nested required) error = nil")
	}
	if err := validateConfig(map[string]any{"models": []any{}}, schema); err == nil {
		t.Fatal("validateConfig(nested minItems) error = nil")
	}
}

func TestValidateConfigErrorDoesNotExposeLocalSchemaPath(t *testing.T) {
	schema := Schema{Kind: "Kubernetes", Schema: map[string]any{
		"type": "object", "properties": map[string]any{"skip_tls_verify": map[string]any{"type": "boolean"}},
		"additionalProperties": false,
	}}
	err := validateConfig(map[string]any{"skip_tls_verify": "yes"}, schema)
	if err == nil {
		t.Fatal("validateConfig() error = nil")
	}
	if got := err.Error(); strings.Contains(got, "file://") || !strings.Contains(got, "skip_tls_verify") {
		t.Fatalf("validateConfig() error = %q, want complete portable validation detail", got)
	}
}

func TestResourceFormDirectAgentKinds(t *testing.T) {
	for _, kind := range []string{"Kafka", "RocketMQ"} {
		if got := normalizeResourceForm(kind, ""); got != "Direct" {
			t.Fatalf("normalizeResourceForm(%s, empty) = %q, want Direct", kind, got)
		}
	}
	for _, form := range []string{"Direct", "Agent"} {
		if err := validateResourceForm("Host", form); err != nil {
			t.Fatalf("validateResourceForm(Host, %q) error = %v", form, err)
		}
		for _, kind := range []string{"Prometheus", "Loki", "Tempo", "Jaeger", "Skywalking", "Alertmanager"} {
			if err := validateResourceForm(kind, form); err != nil {
				t.Errorf("validateResourceForm(%s, %q) error = %v", kind, form, err)
			}
		}
	}
	if err := validateResourceForm("PostgreSQL", "API"); err == nil {
		t.Fatal("validateResourceForm(PostgreSQL, API) error = nil")
	}
}

func TestAppendResourceSearchUsesFieldSpecificParameterizedFilters(t *testing.T) {
	query, args := appendResourceSearch(" FROM resources resource WHERE TRUE", nil, map[string]string{
		"name":     "cache",
		"label":    "team=platform",
		"level":    "project",
		"unknown":  "ignored",
		"endpoint": "redis.internal:6379",
	})
	if len(args) != 5 {
		t.Fatalf("search args count = %d, want five: %#v", len(args), args)
	}
	if args[0] != "%redis.internal:6379%" || args[1] != "team" || args[2] != "%platform%" || args[3] != "%project%" || args[4] != "%cache%" {
		t.Fatalf("search args = %#v", args)
	}
	for _, fragment := range []string{
		"resource.config::text ILIKE $1",
		"label.key ILIKE $2 AND label.value ILIKE $3",
		"scope.scope_type ILIKE $4",
		"resource.name ILIKE $5 OR resource.id ILIKE $5",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("search query missing %q: %s", fragment, query)
		}
	}
}

func TestResourceFormExpressionIncludesDefaultForms(t *testing.T) {
	for _, fragment := range []string{
		"WHEN 'Artifact' THEN 'Generic'",
		"WHEN 'Repository' THEN 'Git'",
		"WHEN 'MCP' THEN 'StreamHTTP'",
		"'RocketMQ'",
		"THEN 'Direct'",
	} {
		if !strings.Contains(resourceFormExpression, fragment) {
			t.Errorf("form expression missing %q", fragment)
		}
	}
	if strings.Contains(resourceFormExpression, "resource.config->>'form'") {
		t.Fatal("resource form query still contains the removed config.form compatibility fallback")
	}
}

func TestValidateAccessConfigForNATS(t *testing.T) {
	if err := validateAccessConfig("NATS", AccessModeDirect, map[string]any{}); err == nil {
		t.Fatal("validateAccessConfig(NATS Direct without url) error = nil")
	}
	if err := validateAccessConfig("NATS", AccessModeDirect, map[string]any{"url": "nats://nats.example:4222"}); err != nil {
		t.Fatalf("validateAccessConfig(NATS Direct with url) error = %v", err)
	}
	if err := validateAccessConfig("NATS", AccessModeAgent, map[string]any{}); err != nil {
		t.Fatalf("validateAccessConfig(NATS Agent) error = %v", err)
	}
}

func TestValidateAccessConfigForObservabilityHealthResources(t *testing.T) {
	for _, kind := range []string{"Tempo", "Jaeger", "Skywalking", "Alertmanager"} {
		if err := validateAccessConfig(kind, AccessModeDirect, map[string]any{}); err == nil {
			t.Errorf("validateAccessConfig(%s Direct without url) error = nil", kind)
		}
		if err := validateAccessConfig(kind, AccessModeDirect, map[string]any{"url": "https://example.test"}); err != nil {
			t.Errorf("validateAccessConfig(%s Direct with url) error = %v", kind, err)
		}
		if err := validateAccessConfig(kind, AccessModeAgent, map[string]any{}); err != nil {
			t.Errorf("validateAccessConfig(%s Agent) error = %v", kind, err)
		}
	}
}
