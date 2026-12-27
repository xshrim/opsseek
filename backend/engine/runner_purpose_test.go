package engine

import (
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestDiagnosisPurposeIsOnlyModelMetadata(t *testing.T) {
	original := &jsonschema.Schema{Type: "object", Required: []string{"query"}, Properties: map[string]*jsonschema.Schema{"query": {Type: "string"}}, AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}}}
	business := &jsonschema.Schema{Type: "object", Properties: map[string]*jsonschema.Schema{"_purpose": {Type: "integer"}}}
	search := &genai.FunctionDeclaration{Name: "search", ParametersJsonSchema: original}
	custom := &genai.FunctionDeclaration{Name: "custom", ParametersJsonSchema: business}
	req := &model.LLMRequest{Config: &genai.GenerateContentConfig{Tools: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{search, custom}}}}}
	var p diagnosisToolPurposes
	p.declare(nil, req)
	decl := search.ParametersJsonSchema.(*jsonschema.Schema)
	if decl.Properties["_purpose"] == nil || len(decl.Required) != 1 || decl.Required[0] != "query" || original.Properties["_purpose"] != nil || custom.ParametersJsonSchema != business {
		t.Fatalf("unexpected tool schema: %v", decl)
	}
	resolved, err := original.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id    string
		value any
		want  string
	}{
		{"first", "核对\n  超时日志", "核对 超时日志"},
		{"second", "检查 token=secret", "检查 token=[REDACTED]"},
		{"long", strings.Repeat("测", 40), strings.Repeat("测", 30) + "…"},
		{"blank", "  ", "默认说明"},
		{"invalid", 42, "默认说明"},
	} {
		call := &genai.FunctionCall{Name: "search", ID: tc.id, Args: map[string]any{"query": "timeout", "_purpose": tc.value}}
		p.extract(nil, &model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{{FunctionCall: call}}}}, nil)
		if err := resolved.Validate(call.Args); err != nil {
			t.Fatal(err)
		}
		event := Event{Type: "knowledge.requested", Payload: map[string]any{"call_id": tc.id, "purpose": "默认说明"}}
		p.withPurpose(func(e Event) error {
			if e.Payload["purpose"] != tc.want {
				t.Errorf("%s: got %v", tc.id, e.Payload)
			}
			return nil
		})(event)
	}
	call := &genai.FunctionCall{Name: "custom", ID: "custom", Args: map[string]any{"_purpose": 42}}
	p.extract(nil, &model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{{FunctionCall: call}}}}, nil)
	if call.Args["_purpose"] != 42 {
		t.Fatal("overwrote tool-defined argument")
	}
	search.ParametersJsonSchema = original
	p.declare(nil, req)
	if len(p.byCall) != 0 {
		t.Fatal("previous turn purpose retained")
	}
}
