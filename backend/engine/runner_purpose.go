package engine

import (
	"maps"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
)

const purposeArgument = "_purpose"

// ADK finishes the model turn before dispatching its parallel tool calls.
// Keep display metadata local to that turn, keyed by call ID, not tool name.
type diagnosisToolPurposes struct {
	declared map[string]bool
	byCall   map[string]string
}

func (p *diagnosisToolPurposes) declare(_ agent.Context, req *model.LLMRequest) (*model.LLMResponse, error) {
	p.declared = make(map[string]bool)
	p.byCall = make(map[string]string)
	if req == nil || req.Config == nil {
		return nil, nil
	}
	for _, group := range req.Config.Tools {
		if group == nil {
			continue
		}
		for _, decl := range group.FunctionDeclarations {
			if decl == nil {
				continue
			}
			schema, ok := decl.ParametersJsonSchema.(*jsonschema.Schema)
			if !ok || schema == nil || schema.Type != "object" {
				continue
			}
			if _, exists := schema.Properties[purposeArgument]; exists {
				continue
			}
			// Only the model sees this property. ADK validates the original schema.
			input := *schema
			input.Properties = make(map[string]*jsonschema.Schema, len(schema.Properties)+1)
			maps.Copy(input.Properties, schema.Properties)
			input.Properties[purposeArgument] = &jsonschema.Schema{Type: "string", Description: "展示给用户的本次调用目的"}
			decl.ParametersJsonSchema = &input
			p.declared[decl.Name] = true
		}
	}
	return nil, nil
}

func (p *diagnosisToolPurposes) extract(_ agent.Context, resp *model.LLMResponse, err error) (*model.LLMResponse, error) {
	if err != nil || resp == nil || resp.Content == nil {
		return nil, nil
	}
	for _, part := range resp.Content.Parts {
		if part == nil || part.FunctionCall == nil {
			continue
		}
		call := part.FunctionCall
		if !p.declared[call.Name] {
			continue
		}
		value, _ := call.Args[purposeArgument].(string)
		delete(call.Args, purposeArgument)
		if call.ID != "" && value != "" {
			text := strings.Join(strings.Fields(scrubVisibleText(value)), " ")
			p.byCall[call.ID] = truncateUTF8(text, 30)
		}
	}
	return nil, nil
}

func (p *diagnosisToolPurposes) withPurpose(sink EventSink) EventSink {
	return func(event Event) error {
		switch event.Type {
		case "tool.requested", "tool.started", "knowledge.requested", "knowledge.started":
			id, _ := event.Payload["call_id"].(string)
			if purpose := p.byCall[id]; purpose != "" {
				event.Payload["purpose"] = purpose
			}
		}
		return sink(event)
	}
}
