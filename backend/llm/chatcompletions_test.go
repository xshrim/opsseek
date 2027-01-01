package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestProviderTimeoutClient(t *testing.T) {
	if got := providerTimeout(0); got != 60*time.Second {
		t.Fatalf("providerTimeout(0) = %s, want 60s", got)
	}
	if got := providerTimeout(15); got != 15*time.Second {
		t.Fatalf("providerTimeout(15) = %s, want 15s", got)
	}
	if got := providerTimeout(301); got != 300*time.Second {
		t.Fatalf("providerTimeout(301) = %s, want 300s", got)
	}
	client := providerHTTPClient(15)
	if client.Timeout != 0 {
		t.Fatalf("HTTP client timeout = %s, want no total-response timeout", client.Timeout)
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport.TLSHandshakeTimeout != 15*time.Second || transport.ResponseHeaderTimeout != 15*time.Second {
		t.Fatalf("HTTP transport timeouts = %#v, want 15s", transport)
	}
}

func TestHTTP2ProtocolErrorFallsBackToHTTP1Client(t *testing.T) {
	if !isHTTP2ProtocolError(fmt.Errorf("stream error: stream ID 3; PROTOCOL_ERROR; received from peer")) {
		t.Fatal("HTTP/2 protocol error was not recognized")
	}
	if isHTTP2ProtocolError(context.DeadlineExceeded) {
		t.Fatal("context deadline must not be retried as an HTTP/2 protocol error")
	}
	fallback := http1FallbackClient(providerHTTPClient(15))
	transport, ok := fallback.Transport.(*http.Transport)
	if !ok || transport.ForceAttemptHTTP2 || transport.TLSNextProto == nil {
		t.Fatalf("fallback transport = %#v, want HTTP/1.1-only transport", transport)
	}
}

func TestProviderHTTPClientAllowsLongStreamingResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/event-stream")
		writer.WriteHeader(http.StatusOK)
		writer.(http.Flusher).Flush()
		time.Sleep(1100 * time.Millisecond)
		_, _ = fmt.Fprint(writer, "done")
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := providerHTTPClient(1).Do(request)
	if err != nil {
		t.Fatalf("request was cut off by provider timeout: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
}

func TestChatCompletionsModelTextUsageAndToolCall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q", request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization header was not set")
		}
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["model"] != "test-model" {
			t.Errorf("model = %#v", body["model"])
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{"model":"test-model","choices":[{"finish_reason":"tool_calls","message":{"content":"checking","tool_calls":[{"id":"call-1","type":"function","function":{"name":"lookup","arguments":"{\"resource_id\":\"r1\"}"}}]}}],"usage":{"prompt_tokens":11,"completion_tokens":7,"total_tokens":18}}`)
	}))
	defer server.Close()
	client, err := NewChatCompletionsModel(ChatCompletionsConfig{APIKey: "secret", BaseURL: server.URL + "/v1", ModelName: "test-model", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	request := &model.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("inspect", genai.RoleUser)}, Config: &genai.GenerateContentConfig{Tools: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{{Name: "lookup", Description: "look up a resource", ParametersJsonSchema: map[string]any{"type": "object", "properties": map[string]any{"resource_id": map[string]any{"type": "string"}}}}}}}}}
	var response *model.LLMResponse
	for item, generateErr := range client.GenerateContent(context.Background(), request, false) {
		if generateErr != nil {
			t.Fatal(generateErr)
		}
		response = item
	}
	if response == nil || response.UsageMetadata == nil || response.UsageMetadata.TotalTokenCount != 18 {
		t.Fatalf("response usage = %#v", response)
	}
	if len(response.Content.Parts) != 2 || response.Content.Parts[1].FunctionCall == nil || response.Content.Parts[1].FunctionCall.Name != "lookup" {
		t.Fatalf("response content = %#v", response.Content)
	}
}

func TestChatCompletionsModelStreaming(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "text/event-stream")
		flusher := writer.(http.Flusher)
		for _, line := range []string{
			`data:`,
			`data: {"choices":[{"finish_reason":"","delta":{"content":""}}]}`,
			`data: {"choices":[{"finish_reason":"","delta":{"content":"hel"}}]}`,
			`data: {"choices":[{"finish_reason":"stop","delta":{"content":"lo"}}]}`,
			`data: {"choices":[],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`,
			`data: [DONE]`,
		} {
			fmt.Fprintln(writer, line)
			fmt.Fprintln(writer)
			flusher.Flush()
		}
	}))
	defer server.Close()
	client, err := NewChatCompletionsModel(ChatCompletionsConfig{BaseURL: server.URL, ModelName: "test-model", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	var partial strings.Builder
	var final *model.LLMResponse
	for item, generateErr := range client.GenerateContent(context.Background(), &model.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)}}, true) {
		if generateErr != nil {
			t.Fatal(generateErr)
		}
		if item.Partial {
			for _, part := range item.Content.Parts {
				partial.WriteString(part.Text)
			}
		} else {
			final = item
		}
	}
	if partial.String() != "hello" {
		t.Errorf("partial text = %q", partial.String())
	}
	if final == nil || textParts(final.Content) != "hello" || final.UsageMetadata.TotalTokenCount != 3 {
		t.Fatalf("final response = %#v", final)
	}
}

func TestChatCompletionsMergesSplitUsage(t *testing.T) {
	var final *model.LLMResponse
	(&ChatCompletionsModel{}).decodeStream(strings.NewReader(`data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":9}}

data: {"choices":[],"usage":{"completion_tokens":3}}

data: [DONE]
`), func() {}, func(item *model.LLMResponse, err error) bool {
		if err != nil {
			t.Fatal(err)
		}
		if !item.Partial {
			final = item
		}
		return true
	})
	if final == nil || final.UsageMetadata == nil || final.UsageMetadata.PromptTokenCount != 9 || final.UsageMetadata.CandidatesTokenCount != 3 {
		t.Fatalf("lost partial usage %+v", final)
	}
}

func TestChatCompletionsStreamingKeepsSparseToolCallIndexes(t *testing.T) {
	var final *model.LLMResponse
	(&ChatCompletionsModel{}).decodeStream(strings.NewReader(`data: {"choices":[{"delta":{"tool_calls":[{"index":2,"id":"call-2","function":{"name":"second","arguments":"{}"}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call-0","function":{"name":"first","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}

data: [DONE]
`), func() {}, func(item *model.LLMResponse, err error) bool {
		if err != nil {
			t.Fatal(err)
		}
		if !item.Partial {
			final = item
		}
		return true
	})
	if final == nil || len(final.Content.Parts) != 2 {
		t.Fatalf("final tool calls = %#v", final)
	}
	if got := final.Content.Parts[0].FunctionCall.Name; got != "first" {
		t.Fatalf("first tool call = %q", got)
	}
	if got := final.Content.Parts[1].FunctionCall.Name; got != "second" {
		t.Fatalf("second tool call = %q", got)
	}
}

func TestChatCompletionsUpstreamFailureDoesNotExposeBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(writer, `{"error":"token=do-not-expose"}`)
	}))
	defer server.Close()
	client, err := NewChatCompletionsModel(ChatCompletionsConfig{BaseURL: server.URL, ModelName: "test-model", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	for _, generateErr := range client.GenerateContent(context.Background(), &model.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)}}, false) {
		if generateErr == nil {
			t.Fatal("expected upstream error")
		}
		if strings.Contains(generateErr.Error(), "do-not-expose") || generateErr.Error() != "Chat Completions returned status 401" {
			t.Fatalf("unsafe upstream error = %q", generateErr)
		}
	}
}

func TestUpstreamErrorMessage(t *testing.T) {
	if got := upstreamErrorMessage([]byte(`{"error":{"message":"model does not exist"}}`)); got != "model does not exist" {
		t.Fatalf("provider message = %q", got)
	}
	if got := upstreamErrorMessage([]byte(`{"error":"token=do-not-expose"}`)); got != "" {
		t.Fatalf("credential leaked through provider message = %q", got)
	}
	if got := upstreamErrorMessage([]byte(`{"message":"invalid API key"}`)); got != "invalid API key" {
		t.Fatalf("safe API key reason = %q", got)
	}
}

func TestAPIKeyFromSecret(t *testing.T) {
	if got := apiKeyFromSecret([]byte(`{"token":" structured-secret "}`)); got != "structured-secret" {
		t.Fatalf("structured API key = %q", got)
	}
	if got := apiKeyFromSecret([]byte("raw-secret")); got != "raw-secret" {
		t.Fatalf("raw API key = %q", got)
	}
}

func TestIncompleteStreamsNeverProduceFinalAnswer(t *testing.T) {
	for _, end := range []string{"", `data: {"error":{"message":"bad"}}`, `data: {"choices":[{"finish_reason":"length"}]}` + "\ndata: [DONE]"} {
		var partial, failed bool
		(&ChatCompletionsModel{}).decodeStream(strings.NewReader(`data: {"choices":[{"delta":{"content":"start"}}]}
`+end), func() {}, func(item *model.LLMResponse, err error) bool {
			if err != nil {
				failed = true
			} else if item.Partial {
				partial = true
			} else {
				t.Fatal("unexpected final answer")
			}
			return true
		})
		if !partial || !failed {
			t.Fatalf("end %q partial %v failed %v", end, partial, failed)
		}
	}
}
func TestProviderHeartbeatIsNotProgress(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for {
			fmt.Fprint(w, ": ping\n\n")
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}))
	defer server.Close()
	client, err := NewChatCompletionsModel(ChatCompletionsConfig{BaseURL: server.URL, ModelName: "idle", HTTPClient: &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 200 * time.Millisecond}}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	for _, err := range client.GenerateContent(ctx, &model.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)}}, true) {
		if err == nil || !strings.Contains(err.Error(), "idle timeout") {
			t.Fatalf("expected idle timeout, got %v", err)
		}
		return
	}
	t.Fatal("silent stream termination")
}

func TestAnthropicStreamAssemblesTextAndUsage(t *testing.T) {
	source := `data: {"type":"message_start","message":{"usage":{"input_tokens":4}}}
data: {"type":"content_block_start","index":0,"content_block":{"type":"text"}}
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}
`
	for _, end := range []string{"", `data: {"type":"message_stop"}`} {
		var final *model.LLMResponse
		var failed bool
		(&AnthropicMessagesModel{}).decodeStream(strings.NewReader(source+end), func() {}, func(item *model.LLMResponse, err error) bool {
			if err != nil {
				failed = true
			} else if !item.Partial {
				final = item
			}
			return true
		})
		if end == "" {
			if !failed || final != nil {
				t.Fatal("unfinished stream accepted")
			}
			continue
		}
		if failed || final == nil || textParts(final.Content) != "hi" || final.UsageMetadata.TotalTokenCount != 7 {
			t.Fatalf("invalid final response: %+v", final)
		}
	}
}

func TestWhitespacePreservedWithoutExtendingIdleDeadline(t *testing.T) {
	n := 0
	var output string
	(&ChatCompletionsModel{}).decodeStream(strings.NewReader(`data: {"choices":[{"delta":{"content":"  "}}]}
data: {"choices":[{"delta":{"content":"code"}}]}
data: [DONE]
`), func() { n++ }, func(r *model.LLMResponse, err error) bool {
		if err != nil {
			t.Fatal(err)
		}
		if r.Partial {
			output += r.Content.Parts[0].Text
		}
		return true
	})
	if output != "  code" || n != 1 {
		t.Fatalf("output=%q progress=%d", output, n)
	}
}
