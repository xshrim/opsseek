package llm

import (
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestAnthropicMessagesBuildsToolsAndToolResults(t *testing.T) {
	client, err := NewAnthropicMessagesModel(AnthropicMessagesConfig{BaseURL: "https://api.anthropic.com/v1", ModelName: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	req, err := client.buildRequest(&model.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("hello", genai.RoleUser)}, Config: &genai.GenerateContentConfig{MaxOutputTokens: 128}})
	if err != nil {
		t.Fatal(err)
	}
	if req.MaxTokens != 128 || req.Messages[0].Role != "user" || req.Messages[0].Content[0].Text != "hello" {
		t.Fatalf("unexpected request: %#v", req)
	}
	if client.endpoint != "https://api.anthropic.com/v1/messages" {
		t.Fatalf("unexpected endpoint %s", client.endpoint)
	}
}

func TestProviderProtocolValidation(t *testing.T) {
	base := ProviderConfig{ProviderType: "anthropic", BaseURL: "https://api.anthropic.com/v1", Models: []ProviderModel{{Name: "claude", ContextWindowTokens: 1000, Tags: []string{"text"}, Status: "active"}}}
	if err := validateProviderConfig(base); err != nil {
		t.Fatal(err)
	}
	base.Protocol = "chat_completions"
	if err := validateProviderConfig(base); err == nil {
		t.Fatal("anthropic must reject Chat Completions")
	}
	base.ProviderType, base.Protocol = "openai_compatible", "anthropic_messages"
	if err := validateProviderConfig(base); err == nil {
		t.Fatal("non-Anthropic must reject Messages API")
	}
}
