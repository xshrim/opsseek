package toolcatalog

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestMCPInputSchemaCombinesCanonicalArgumentsWithConnectionFields(t *testing.T) {
	connection := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"host":     map[string]any{"type": "string"},
			"password": map[string]any{"type": "string"},
			"query":    map[string]any{"type": "integer"},
		},
		"required": []any{"host"},
	}
	got := MCPInputSchema("postgresql_query", connection)
	var merged struct {
		Required             []string                  `json:"required"`
		Properties           map[string]map[string]any `json:"properties"`
		AdditionalProperties *bool                     `json:"additionalProperties"`
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &merged); err != nil {
		t.Fatal(err)
	}
	if merged.Properties["host"] == nil || merged.Properties["password"] == nil {
		t.Fatalf("connection fields were lost: %#v", merged.Properties)
	}
	var canonical map[string]any
	tool, ok := Lookup("postgresql_query")
	if !ok || json.Unmarshal(tool.InputSchema, &canonical) != nil {
		t.Fatal("PostgreSQL query contract is missing or invalid")
	}
	canonicalProperties := canonical["properties"].(map[string]any)
	gotQuery, _ := json.Marshal(merged.Properties["query"])
	wantQuery, _ := json.Marshal(canonicalProperties["query"])
	if string(gotQuery) != string(wantQuery) {
		t.Fatalf("query schema was not taken from the canonical contract: got %s want %s", gotQuery, wantQuery)
	}
	if !slices.Contains(merged.Required, "host") || !slices.Contains(merged.Required, "query") {
		t.Fatalf("required fields = %v, want connection and canonical required fields", merged.Required)
	}
	if merged.AdditionalProperties == nil || *merged.AdditionalProperties {
		t.Fatal("MCP schema must reject undeclared arguments")
	}
}

func TestHealthToolNamesHaveRegisteredContracts(t *testing.T) {
	for _, kind := range []string{"Artifact", "Nginx", "TongHttpServer", "Host", "Docker", "Kubernetes", "Nacos", "PostgreSQL", "MySQL", "Oracle", "OceanBase", "Redis", "TongRDS", "MongoDB", "Kafka", "RocketMQ", "RabbitMQ", "NATS", "Elasticsearch", "MinIO", "Prometheus", "Loki", "Tempo", "Jaeger", "Skywalking", "Alertmanager"} {
		name, ok := HealthToolName(kind)
		if !ok {
			t.Fatalf("%s has no health tool", kind)
		}
		if _, ok := LookupObject(kind, name); !ok {
			t.Fatalf("%s health tool %q has no registered contract", kind, name)
		}
	}
}

func TestCatalogToolNamesAreGloballyUnique(t *testing.T) {
	seen := map[string]string{}
	for _, group := range List() {
		for _, tool := range group.Tools {
			if previous, ok := seen[tool.Name]; ok {
				t.Fatalf("tool %q is registered for both %s and %s", tool.Name, previous, group.Object)
			}
			seen[tool.Name] = group.Object
		}
	}
}
