package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/url"
	"strings"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

// AnthropicMessagesModel adapts the ADK LLM contract to Anthropic's Messages
// API. It handles text, tool use, tool results and token usage.
type AnthropicMessagesModel struct {
	apiKey, endpoint, name string
	client                 *http.Client
}

type AnthropicMessagesConfig struct {
	APIKey, BaseURL, ModelName string
	HTTPClient                 *http.Client
}

func NewAnthropicMessagesModel(config AnthropicMessagesConfig) (*AnthropicMessagesModel, error) {
	base, err := url.Parse(strings.TrimRight(config.BaseURL, "/"))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, invalid("Anthropic base URL is invalid")
	}
	if strings.TrimSpace(config.ModelName) == "" {
		return nil, invalid("Anthropic model name is required")
	}
	base.Path = strings.TrimSuffix(strings.TrimSuffix(strings.TrimRight(base.Path, "/"), "/v1/messages"), "/v1")
	base.Path = strings.TrimRight(base.Path, "/") + "/v1/messages"
	client := config.HTTPClient
	if client == nil {
		client = providerHTTPClient(0)
	}
	return &AnthropicMessagesModel{apiKey: config.APIKey, endpoint: base.String(), name: config.ModelName, client: client}, nil
}
func (m *AnthropicMessagesModel) Name() string { return m.name }

func (m *AnthropicMessagesModel) Capabilities() model.Capabilities {
	return model.Capabilities{AcceptsOutputSchemaAndTools: true}
}

type anthropicRequest struct {
	Model       string             `json:"model"`
	MaxTokens   int32              `json:"max_tokens"`
	System      string             `json:"system,omitempty"`
	Messages    []anthropicMessage `json:"messages"`
	Tools       []anthropicTool    `json:"tools,omitempty"`
	Temperature *float32           `json:"temperature,omitempty"`
	TopP        *float32           `json:"top_p,omitempty"`
	Stream      bool               `json:"stream,omitempty"`
}
type anthropicMessage struct {
	Role    string           `json:"role"`
	Content []anthropicBlock `json:"content"`
}
type anthropicBlock struct {
	Type      string         `json:"type"`
	Text      string         `json:"text,omitempty"`
	ID        string         `json:"id,omitempty"`
	Name      string         `json:"name,omitempty"`
	Input     map[string]any `json:"input,omitempty"`
	ToolUseID string         `json:"tool_use_id,omitempty"`
	Content   string         `json:"content,omitempty"`
}
type anthropicTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"input_schema"`
}

func (m *AnthropicMessagesModel) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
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
		payload, err := m.buildRequest(req)
		if err != nil {
			yield(nil, err)
			return
		}
		payload.Stream = stream
		body, err := json.Marshal(payload)
		if err != nil {
			yield(nil, err)
			return
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, m.endpoint, bytes.NewReader(body))
		if err != nil {
			yield(nil, err)
			return
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("anthropic-version", "2023-06-01")
		httpReq.Header.Set("x-api-key", m.apiKey)
		resp, err := m.client.Do(httpReq)
		if err != nil {
			yield(nil, fmt.Errorf("call Anthropic Messages API: %w", err))
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<10))
			yield(nil, &providerHTTPError{service: "Anthropic Messages API", status: resp.StatusCode, message: upstreamErrorMessage(data), retryAfter: parseRetryAfter(resp.Header.Get("Retry-After"))})
			return
		}
		if stream {
			m.decodeStream(resp.Body, watch.progress, yield)
			return
		}
		// Decode usage separately because the wire names differ.
		data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			yield(nil, err)
			return
		}
		var raw struct {
			Model      string `json:"model"`
			StopReason string `json:"stop_reason"`
			Content    []struct {
				Type  string         `json:"type"`
				Text  string         `json:"text"`
				ID    string         `json:"id"`
				Name  string         `json:"name"`
				Input map[string]any `json:"input"`
			} `json:"content"`
			Usage struct {
				InputTokens  int32 `json:"input_tokens"`
				OutputTokens int32 `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			yield(nil, fmt.Errorf("decode Anthropic response: %w", err))
			return
		}
		content := &genai.Content{Role: genai.RoleModel}
		for _, block := range raw.Content {
			switch block.Type {
			case "text":
				content.Parts = append(content.Parts, &genai.Part{Text: block.Text})
			case "tool_use":
				content.Parts = append(content.Parts, &genai.Part{FunctionCall: &genai.FunctionCall{ID: block.ID, Name: block.Name, Args: block.Input}})
			}
		}
		if err = checkStopReason(raw.StopReason); err != nil {
			yield(nil, err)
			return
		}
		usage := &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: raw.Usage.InputTokens, CandidatesTokenCount: raw.Usage.OutputTokens, TotalTokenCount: raw.Usage.InputTokens + raw.Usage.OutputTokens}
		yield(&model.LLMResponse{Content: content, ModelVersion: raw.Model, FinishReason: genai.FinishReasonStop, UsageMetadata: usage, TurnComplete: true}, nil)
	}
}

func (m *AnthropicMessagesModel) decodeStream(reader io.Reader, progress func(), yield func(*model.LLMResponse, error) bool) {
	type block struct {
		kind, id, name string
		input          strings.Builder
	}
	blocks := map[int]*block{}
	var order []int
	var inputTokens, outputTokens int32
	modelName := ""
	remaining := maxStreamBytes
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), 2<<20)
	var body strings.Builder
	stopped := false
	eventType := ""
scan:
	for scanner.Scan() {
		remaining -= len(scanner.Bytes()) + 1
		if remaining < 0 {
			yield(nil, errors.New("provider stream exceeds byte limit"))
			return
		}
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "event:") {
			eventType = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		var item map[string]any
		if json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &item) != nil {
			yield(nil, errors.New("invalid Anthropic Messages stream frame"))
			return
		}
		if kind, _ := item["type"].(string); kind != "" {
			eventType = kind
		}
		switch eventType {
		case "message_stop":
			stopped = true
			break scan
		case "message_start":
			if msg, ok := item["message"].(map[string]any); ok {
				modelName, _ = msg["model"].(string)
				if usage, ok := msg["usage"].(map[string]any); ok {
					inputTokens = int32(numberInt(usage["input_tokens"]))
				}
			}
		case "content_block_start":
			index := int(numberInt(item["index"]))
			raw, _ := item["content_block"].(map[string]any)
			current := &block{}
			current.kind, _ = raw["type"].(string)
			current.id, _ = raw["id"].(string)
			current.name, _ = raw["name"].(string)
			blocks[index] = current
			order = append(order, index)
		case "content_block_delta":
			index := int(numberInt(item["index"]))
			current := blocks[index]
			delta, _ := item["delta"].(map[string]any)
			if current == nil {
				continue
			}
			kind, _ := delta["type"].(string)
			thinking, _ := delta["thinking"].(string)
			streamProgress(progress, thinking)
			if kind == "text_delta" {
				text, _ := delta["text"].(string)
				if text != "" {
					streamProgress(progress, text)
					body.WriteString(text)
				}
				if text != "" && !yield(&model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{Text: text}}}, Partial: true}, nil) {
					return
				}
			}
			if kind == "input_json_delta" {
				partial, _ := delta["partial_json"].(string)
				streamProgress(progress, partial)
				current.input.WriteString(partial)
			}
		case "message_delta":
			delta, _ := item["delta"].(map[string]any)
			reason, _ := delta["stop_reason"].(string)
			if err := checkStopReason(reason); err != nil {
				yield(nil, err)
				return
			}
			if usage, ok := item["usage"].(map[string]any); ok {
				outputTokens = int32(numberInt(usage["output_tokens"]))
			}
		case "error":
			yield(nil, errors.New("Anthropic Messages stream returned an error"))
			return
		}
		eventType = ""
	}
	if err := scanner.Err(); err != nil {
		yield(nil, err)
		return
	}
	content := &genai.Content{Role: genai.RoleModel}
	if !stopped {
		yield(nil, io.ErrUnexpectedEOF)
		return
	}
	if body.Len() > 0 {
		content.Parts = append(content.Parts, &genai.Part{Text: body.String()})
	}
	for _, index := range order {
		current := blocks[index]
		if current == nil || current.kind != "tool_use" {
			continue
		}
		args := map[string]any{}
		if encoded := current.input.String(); encoded != "" {
			if json.Unmarshal([]byte(encoded), &args) != nil {
				yield(nil, errors.New("decode Anthropic tool input"))
				return
			}
		}
		content.Parts = append(content.Parts, &genai.Part{FunctionCall: &genai.FunctionCall{ID: current.id, Name: current.name, Args: args}})
	}
	usage := &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: inputTokens, CandidatesTokenCount: outputTokens, TotalTokenCount: inputTokens + outputTokens}
	yield(&model.LLMResponse{Content: content, ModelVersion: modelName, UsageMetadata: usage, TurnComplete: true}, nil)
}

func numberInt(value any) int64 {
	if number, ok := value.(float64); ok {
		return int64(number)
	}
	return 0
}

func (m *AnthropicMessagesModel) buildRequest(req *model.LLMRequest) (anthropicRequest, error) {
	if req == nil {
		return anthropicRequest{}, errors.New("LLM request is required")
	}
	wire := anthropicRequest{Model: m.name, MaxTokens: 4096}
	if req.Config != nil {
		if req.Config.MaxOutputTokens > 0 {
			wire.MaxTokens = req.Config.MaxOutputTokens
		}
		wire.Temperature = req.Config.Temperature
		wire.TopP = req.Config.TopP
		if req.Config.SystemInstruction != nil {
			wire.System = textParts(req.Config.SystemInstruction)
		}
		for _, group := range req.Config.Tools {
			if group == nil {
				continue
			}
			for _, decl := range group.FunctionDeclarations {
				if decl == nil {
					continue
				}
				schema := schemaMap(decl.ParametersJsonSchema)
				if schema == nil {
					schema = schemaMap(decl.Parameters)
				}
				if schema == nil {
					schema = map[string]any{"type": "object", "properties": map[string]any{}}
				}
				wire.Tools = append(wire.Tools, anthropicTool{Name: decl.Name, Description: decl.Description, InputSchema: schema})
			}
		}
	}
	for _, content := range req.Contents {
		if content == nil {
			continue
		}
		role := "user"
		if content.Role == genai.RoleModel {
			role = "assistant"
		}
		message := anthropicMessage{Role: role}
		for _, part := range content.Parts {
			if part == nil {
				continue
			}
			if part.Text != "" {
				message.Content = append(message.Content, anthropicBlock{Type: "text", Text: part.Text})
			}
			if part.FunctionCall != nil {
				message.Content = append(message.Content, anthropicBlock{Type: "tool_use", ID: part.FunctionCall.ID, Name: part.FunctionCall.Name, Input: part.FunctionCall.Args})
			}
			if part.FunctionResponse != nil {
				encoded, err := json.Marshal(part.FunctionResponse.Response)
				if err != nil {
					return wire, err
				}
				message.Role = "user"
				message.Content = append(message.Content, anthropicBlock{Type: "tool_result", ToolUseID: part.FunctionResponse.ID, Content: string(encoded)})
			}
		}
		if len(message.Content) > 0 {
			wire.Messages = append(wire.Messages, message)
		}
	}
	return wire, nil
}
