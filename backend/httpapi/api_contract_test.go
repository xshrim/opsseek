package httpapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
	"opsseek/backend/pagination"
)

// TestAPIContractBaseline keeps the checked-in OpenAPI document valid and
// prevents the common collection envelope from silently losing a field. The
// document is intentionally small and grows with the route groups that are
// promoted to a stable public contract.
func TestAPIContractBaseline(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "api", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		OpenAPI    string         `yaml:"openapi"`
		Paths      map[string]any `yaml:"paths"`
		Components struct {
			Schemas map[string]any `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatalf("OpenAPI document is invalid YAML: %v", err)
	}
	if document.OpenAPI != "3.1.0" {
		t.Fatalf("OpenAPI version = %q, want 3.1.0", document.OpenAPI)
	}
	for _, path := range []string{"/resources", "/resources/context", "/diagnosis-sessions", "/inspection-tasks", "/workflows/{workflowID}/runs"} {
		if _, ok := document.Paths[path]; !ok {
			t.Fatalf("OpenAPI path %q is missing", path)
		}
	}
	for _, schema := range []string{"ListResult", "Error", "DiagnosisSession", "WorkflowRun"} {
		if _, ok := document.Components.Schemas[schema]; !ok {
			t.Fatalf("OpenAPI schema %q is missing", schema)
		}
	}
}

func TestCollectionContract(t *testing.T) {
	total := int64(2)
	payload, err := json.Marshal(pagination.NewResult([]string{"a", "b"}, &total, false, nil))
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(payload, &value); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"items", "total", "has_more", "next"} {
		if _, ok := value[field]; !ok {
			t.Fatalf("collection response omitted %q: %s", field, payload)
		}
	}
}
