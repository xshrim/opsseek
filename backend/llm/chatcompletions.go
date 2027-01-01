// SPDX-FileCopyrightText: 2026 OpsSeek contributors
// SPDX-FileCopyrightText: 2026 Alby Hernández <hola@achetronic.com>
// SPDX-License-Identifier: Apache-2.0

// The ADK model adapter in this file is a focused implementation derived from
// the Chat Completions adapter in achetronic/adk-utils-go. It intentionally
// supports text, streaming, usage and function calls only.
package llm

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

var _ model.LLM = (*ChatCompletionsModel)(nil)

type ChatCompletionsConfig struct {
	APIKey, BaseURL, ModelName string
	HTTPClient                 *http.Client
}

type ChatCompletionsModel struct {
	apiKey, endpoint, name string
	client                 *http.Client
}

const defaultProviderTimeout = 60 * time.Second

func providerTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		return defaultProviderTimeout
	}
	if seconds > 300 {
		return 300 * time.Second
	}
	return time.Duration(seconds) * time.Second
}

func providerHTTPClient(seconds int) *http.Client {
	timeout := providerTimeout(seconds)
	transport, ok := http.DefaultTransport.(*http.Transport)
	if ok {
		transport = transport.Clone()
		transport.TLSHandshakeTimeout = timeout
		transport.ResponseHeaderTimeout = timeout
	} else {
		transport = nil
	}
	// The execution context bounds the full model turn. http.Client.Timeout is
	// a total-response deadline and would cut off otherwise healthy SSE streams.
	return &http.Client{Transport: transport}
}

func NewChatCompletionsModel(config ChatCompletionsConfig) (*ChatCompletionsModel, error) {
	base, err := url.Parse(strings.TrimRight(config.BaseURL, "/"))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, invalid("OpenAI-compatible base URL is invalid")
	}
	if strings.TrimSpace(config.ModelName) == "" {
		return nil, invalid("OpenAI-compatible model name is required")
	}
	client := config.HTTPClient
	if client == nil {
		client = providerHTTPClient(0)
	}
	return &ChatCompletionsModel{apiKey: config.APIKey, endpoint: strings.TrimRight(base.String(), "/") + "/chat/completions", name: config.ModelName, client: client}, nil
}

func (m *ChatCompletionsModel) Name() string { return m.name }

func (m *ChatCompletionsModel) Capabilities() model.Capabilities {
	return model.Capabilities{AcceptsOutputSchemaAndTools: true}
}

func (m *ChatCompletionsModel) GenerateContent(ctx context.Context, request *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		ctx, watch := watchProvider(ctx, m.client)
		defer watch.stop()
		send := yield
		yield = func(response *model.LLMResponse, err error) bool {
			if cause := context.Cause(ctx); cause != nil {
				send(nil, cause)
				return false
			}
			return send(response, err)
		}
		payload, err := m.buildRequest(request, stream)
		if err != nil {
			yield(nil, err)
			return
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			yield(nil, fmt.Errorf("encode Chat Completions request: %w", err))
			return
		}
		newRequest := func() (*http.Request, error) {
			httpRequest, requestErr := http.NewRequestWithContext(ctx, http.MethodPost, m.endpoint, bytes.NewReader(encoded))
			if requestErr != nil {
				return nil, requestErr
			}
			httpRequest.Header.Set("Content-Type", "application/json")
			if stream {
				httpRequest.Header.Set("Accept", "text/event-stream")
			} else {
				httpRequest.Header.Set("Accept", "application/json")
			}
			if m.apiKey != "" {
				httpRequest.Header.Set("Authorization", "Bearer "+m.apiKey)
			}
			return httpRequest, nil
		}
		httpRequest, err := newRequest()
		if err != nil {
			yield(nil, fmt.Errorf("create Chat Completions request: %w", err))
			return
		}
		response, err := m.client.Do(httpRequest)
		if err != nil && isHTTP2ProtocolError(err) {
			if fallback := http1FallbackClient(m.client); fallback != nil {
				if response != nil && response.Body != nil {
					response.Body.Close()
				}
				httpRequest, requestErr := newRequest()
				if requestErr != nil {
					yield(nil, fmt.Errorf("create Chat Completions fallback request: %w", requestErr))
					return
				}
				response, err = fallback.Do(httpRequest)
			}
		}
		if err != nil {
			yield(nil, fmt.Errorf("call Chat Completions: %w", err))
			return
		}
		defer response.Body.Close()
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			body, _ := io.ReadAll(io.LimitReader(response.Body, 32<<10))
			message := upstreamErrorMessage(body)
			yield(nil, &providerHTTPError{service: "Chat Completions", status: response.StatusCode, message: message, retryAfter: parseRetryAfter(response.Header.Get("Retry-After"))})
			return
		}
		if stream {
			m.decodeStream(response.Body, watch.progress, yield)
			return
		}
		var wire chatResponse
		if err := json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&wire); err != nil {
			yield(nil, fmt.Errorf("decode Chat Completions response: %w", err))
			return
		}
		result, err := convertChatResponse(wire)
		yield(result, err)
	}
}

func isHTTP2ProtocolError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "protocol_error") && strings.Contains(message, "stream")
}

func http1FallbackClient(client *http.Client) *http.Client {
	if client == nil {
		return nil
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport == nil {
		return nil
	}
	copy := *client
	fallback := transport.Clone()
	fallback.ForceAttemptHTTP2 = false
	fallback.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	copy.Transport = fallback
	return &copy
}

// upstreamErrorMessage extracts only conventional human-readable fields.
// Arbitrary response fields are intentionally ignored to avoid reflecting
// credentials or provider internals back to the caller.
func upstreamErrorMessage(body []byte) string {
	var envelope struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(body, &envelope) == nil {
		if strings.TrimSpace(envelope.Message) != "" {
			return redactUpstreamMessage(envelope.Message)
		}
		var nested struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(envelope.Error, &nested) == nil && strings.TrimSpace(nested.Message) != "" {
			return redactUpstreamMessage(nested.Message)
		}
		var text string
		if json.Unmarshal(envelope.Error, &text) == nil {
			return redactUpstreamMessage(text)
		}
		return ""
	}
	return redactUpstreamMessage(string(body))
}

type providerHTTPError struct {
	service    string
	status     int
	message    string
	retryAfter time.Duration
}

func (e *providerHTTPError) Error() string {
	if e.message == "" {
		return fmt.Sprintf("%s returned status %d", e.service, e.status)
	}
	return fmt.Sprintf("%s returned status %d: %s", e.service, e.status, e.message)
}
func (e *providerHTTPError) RetryAfter() time.Duration { return e.retryAfter }
func parseRetryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		return min(time.Duration(seconds)*time.Second, time.Minute)
	}
	if at, err := http.ParseTime(value); err == nil {
		return min(max(time.Until(at), 0), time.Minute)
	}
	return 0
}

func redactUpstreamMessage(message string) string {
	message = strings.TrimSpace(strings.ReplaceAll(message, "\n", " "))
	if message == "" {
		return ""
	}
	if upstreamSensitiveValuePattern.MatchString(message) {
		return ""
	}
	if len([]rune(message)) > 400 {
		message = string([]rune(message)[:400]) + "..."
	}
	return message
}

var upstreamSensitiveValuePattern = regexp.MustCompile(`(?i)(authorization|api[- ]?key|token|secret|password|bearer)(\s*(?:[:=]|\s)\s*)[^\s,;\)\]}]+`)

type chatRequest struct {
	Model         string         `json:"model"`
	Messages      []chatMessage  `json:"messages"`
	Tools         []chatTool     `json:"tools,omitempty"`
	ToolChoice    string         `json:"tool_choice,omitempty"`
	Stream        bool           `json:"stream,omitempty"`
	StreamOptions map[string]any `json:"stream_options,omitempty"`
	Temperature   *float32       `json:"temperature,omitempty"`
	TopP          *float32       `json:"top_p,omitempty"`
	MaxTokens     int32          `json:"max_tokens,omitempty"`
}

type chatMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
	Name       string         `json:"name,omitempty"`
	ToolCalls  []chatToolCall `json:"tool_calls,omitempty"`
}

type chatTool struct {
	Type     string       `json:"type"`
	Function chatFunction `json:"function"`
}

type chatFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

type chatToolCall struct {
	Index    int          `json:"index,omitempty"`
	ID       string       `json:"id"`
	Type     string       `json:"type,omitempty"`
	Function functionCall `json:"function"`
}

type functionCall struct{ Name, Arguments string }

func (f *functionCall) UnmarshalJSON(data []byte) error {
	var raw struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	f.Name, f.Arguments = raw.Name, raw.Arguments
	return nil
}

func (f functionCall) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}{f.Name, f.Arguments})
}

func (m *ChatCompletionsModel) buildRequest(request *model.LLMRequest, stream bool) (chatRequest, error) {
	if request == nil {
		return chatRequest{}, errors.New("LLM request is required")
	}
	wire := chatRequest{Model: m.name, Stream: stream}
	if stream {
		wire.StreamOptions = map[string]any{"include_usage": true}
	}
	if request.Config != nil {
		wire.Temperature, wire.TopP, wire.MaxTokens = request.Config.Temperature, request.Config.TopP, request.Config.MaxOutputTokens
		if request.Config.SystemInstruction != nil {
			if text := textParts(request.Config.SystemInstruction); text != "" {
				wire.Messages = append(wire.Messages, chatMessage{Role: "system", Content: text})
			}
		}
		for _, group := range request.Config.Tools {
			if group == nil {
				continue
			}
			for _, declaration := range group.FunctionDeclarations {
				if declaration == nil {
					continue
				}
				parameters := schemaMap(declaration.ParametersJsonSchema)
				if parameters == nil {
					parameters = schemaMap(declaration.Parameters)
				}
				if parameters == nil {
					parameters = map[string]any{"type": "object", "properties": map[string]any{}}
				}
				wire.Tools = append(wire.Tools, chatTool{Type: "function", Function: chatFunction{Name: declaration.Name, Description: declaration.Description, Parameters: parameters}})
			}
		}
		if len(wire.Tools) > 0 {
			wire.ToolChoice = "auto"
		}
	}
	for _, content := range request.Contents {
		messages, err := contentMessages(content)
		if err != nil {
			return chatRequest{}, err
		}
		wire.Messages = append(wire.Messages, messages...)
	}
	return wire, nil
}

func contentMessages(content *genai.Content) ([]chatMessage, error) {
	if content == nil {
		return nil, nil
	}
	role := "user"
	if content.Role == genai.RoleModel {
		role = "assistant"
	}
	message := chatMessage{Role: role}
	var result []chatMessage
	for _, part := range content.Parts {
		if part == nil {
			continue
		}
		if part.Text != "" {
			message.Content += part.Text
		}
		if part.FunctionCall != nil {
			arguments, err := json.Marshal(part.FunctionCall.Args)
			if err != nil {
				return nil, fmt.Errorf("encode function arguments: %w", err)
			}
			message.Role = "assistant"
			message.ToolCalls = append(message.ToolCalls, chatToolCall{ID: normalizeToolCallID(part.FunctionCall.ID), Type: "function", Function: functionCall{Name: part.FunctionCall.Name, Arguments: string(arguments)}})
		}
		if part.FunctionResponse != nil {
			if message.Content != "" || len(message.ToolCalls) > 0 {
				result = append(result, message)
				message = chatMessage{Role: role}
			}
			encoded, err := json.Marshal(part.FunctionResponse.Response)
			if err != nil {
				return nil, fmt.Errorf("encode function response: %w", err)
			}
			result = append(result, chatMessage{Role: "tool", ToolCallID: normalizeToolCallID(part.FunctionResponse.ID), Name: part.FunctionResponse.Name, Content: string(encoded)})
		}
	}
	if message.Content != "" || len(message.ToolCalls) > 0 {
		result = append(result, message)
	}
	return result, nil
}

type chatResponse struct {
	Error   *struct{} `json:"error"`
	Model   string    `json:"model"`
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content   string         `json:"content"`
			ToolCalls []chatToolCall `json:"tool_calls"`
		} `json:"message"`
		Delta struct {
			Content   string         `json:"content"`
			Reasoning string         `json:"reasoning_content"`
			ToolCalls []chatToolCall `json:"tool_calls"`
		} `json:"delta"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int32 `json:"prompt_tokens"`
		CompletionTokens int32 `json:"completion_tokens"`
		TotalTokens      int32 `json:"total_tokens"`
	} `json:"usage"`
}

func convertChatResponse(wire chatResponse) (*model.LLMResponse, error) {
	if len(wire.Choices) == 0 {
		return nil, errors.New("Chat Completions response contains no choices")
	}
	choice := wire.Choices[0]
	if err := checkStopReason(choice.FinishReason); err != nil {
		return nil, err
	}
	content := &genai.Content{Role: genai.RoleModel}
	if choice.Message.Content != "" {
		content.Parts = append(content.Parts, &genai.Part{Text: choice.Message.Content})
	}
	for _, call := range choice.Message.ToolCalls {
		args := map[string]any{}
		if strings.TrimSpace(call.Function.Arguments) != "" {
			if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
				return nil, fmt.Errorf("decode function arguments: %w", err)
			}
		}
		content.Parts = append(content.Parts, &genai.Part{FunctionCall: &genai.FunctionCall{ID: call.ID, Name: call.Function.Name, Args: args}})
	}
	return &model.LLMResponse{Content: content, ModelVersion: wire.Model, FinishReason: finishReason(choice.FinishReason), UsageMetadata: usageMetadata(wire), TurnComplete: true}, nil
}

func (m *ChatCompletionsModel) decodeStream(reader io.Reader, progress func(), yield func(*model.LLMResponse, error) bool) {
	remaining := maxStreamBytes
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), 2<<20)
	var content strings.Builder
	calls := map[int]chatToolCall{}
	var usage chatResponse
	finish := ""
	done := false
	for scanner.Scan() {
		remaining -= len(scanner.Bytes()) + 1
		if remaining < 0 {
			yield(nil, errors.New("provider stream exceeds byte limit"))
			return
		}
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			// Some OpenAI-compatible gateways emit empty SSE data frames as
			// keep-alives before the first token. They are not model output.
			continue
		}
		if data == "[DONE]" {
			done = true
			break
		}
		var chunk chatResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			yield(nil, fmt.Errorf("decode Chat Completions stream: %w", err))
			return
		}
		if chunk.Error != nil {
			yield(nil, errors.New("Chat Completions stream returned an error"))
			return
		}
		// Providers may split cumulative usage across separate SSE frames.
		if chunk.Usage.PromptTokens > 0 {
			usage.Usage.PromptTokens = chunk.Usage.PromptTokens
		}
		if chunk.Usage.CompletionTokens > 0 {
			usage.Usage.CompletionTokens = chunk.Usage.CompletionTokens
		}
		if chunk.Usage.TotalTokens > 0 {
			usage.Usage.TotalTokens = chunk.Usage.TotalTokens
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		choice := chunk.Choices[0]
		if choice.FinishReason != "" {
			finish = choice.FinishReason
		}
		streamProgress(progress, choice.Delta.Reasoning, choice.Delta.Content)
		if choice.Delta.Content != "" {
			content.WriteString(choice.Delta.Content)
			if !yield(&model.LLMResponse{Content: genai.NewContentFromText(choice.Delta.Content, genai.RoleModel), Partial: true}, nil) {
				return
			}
		}
		for _, delta := range choice.Delta.ToolCalls {
			streamProgress(progress, delta.Function.Name, delta.Function.Arguments)
			current := calls[delta.Index]
			if delta.ID != "" {
				current.ID = delta.ID
			}
			if delta.Function.Name != "" {
				current.Function.Name += delta.Function.Name
			}
			current.Function.Arguments += delta.Function.Arguments
			calls[delta.Index] = current
		}
	}
	if err := scanner.Err(); err != nil {
		yield(nil, fmt.Errorf("read Chat Completions stream: %w", err))
		return
	}
	if !done && finish == "" {
		yield(nil, io.ErrUnexpectedEOF)
		return
	}
	final := chatResponse{Model: m.name, Usage: usage.Usage}
	final.Choices = append(final.Choices, struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content   string         `json:"content"`
			ToolCalls []chatToolCall `json:"tool_calls"`
		} `json:"message"`
		Delta struct {
			Content   string         `json:"content"`
			Reasoning string         `json:"reasoning_content"`
			ToolCalls []chatToolCall `json:"tool_calls"`
		} `json:"delta"`
	}{FinishReason: finish})
	final.Choices[0].Message.Content = content.String()
	indices := make([]int, 0, len(calls))
	for index := range calls {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	for _, index := range indices {
		final.Choices[0].Message.ToolCalls = append(final.Choices[0].Message.ToolCalls, calls[index])
	}
	response, err := convertChatResponse(final)
	if response != nil {
		response.Partial = false
		response.TurnComplete = true
	}
	yield(response, err)
}

func schemaMap(value any) map[string]any {
	if value == nil {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var result map[string]any
	if json.Unmarshal(encoded, &result) != nil {
		return nil
	}
	return result
}

func textParts(content *genai.Content) string {
	var values []string
	if content != nil {
		for _, part := range content.Parts {
			if part != nil && part.Text != "" {
				values = append(values, part.Text)
			}
		}
	}
	return strings.Join(values, "\n")
}

func usageMetadata(wire chatResponse) *genai.GenerateContentResponseUsageMetadata {
	return &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: wire.Usage.PromptTokens, CandidatesTokenCount: wire.Usage.CompletionTokens, TotalTokenCount: wire.Usage.TotalTokens}
}

func finishReason(reason string) genai.FinishReason {
	switch reason {
	case "stop":
		return genai.FinishReasonStop
	case "length":
		return genai.FinishReasonMaxTokens
	default:
		return genai.FinishReasonUnspecified
	}
}

func normalizeToolCallID(id string) string {
	if len(id) <= 40 {
		return id
	}
	return id[:40]
}
