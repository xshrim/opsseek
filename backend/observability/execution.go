package observability

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// ExecutionTrace is the single tracing boundary for one Engine execution.
// Business events remain the durable source of truth. This type only adds
// lightweight spans and safe references that can be exported to any OTLP
// compatible backend, including Langfuse and Phoenix.
type ExecutionTrace struct {
	mu                sync.Mutex
	root              trace.Span
	spans             map[string]trace.Span
	starts            map[string]time.Time
	modelPromptTokens int64
	ended             bool
}

var captureFullContent atomic.Bool

func SetFullContentCapture(enabled bool) { captureFullContent.Store(enabled) }

func FullContentCaptureEnabled() bool { return captureFullContent.Load() }

func (t *ExecutionTrace) SetAttributes(attrs ...attribute.KeyValue) {
	if t == nil || t.root == nil {
		return
	}
	t.root.SetAttributes(attrs...)
}

func StartExecution(ctx context.Context, kind string, attrs ...attribute.KeyValue) (context.Context, *ExecutionTrace) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, span := otel.Tracer("opsseek/execution").Start(ctx, "opsseek.execution", trace.WithAttributes(append([]attribute.KeyValue{
		attribute.String("opsseek.execution.kind", strings.TrimSpace(kind)),
	}, attrs...)...))
	return ctx, &ExecutionTrace{root: span, spans: make(map[string]trace.Span), starts: make(map[string]time.Time)}
}

func (t *ExecutionTrace) Stage(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, func(error)) {
	if t == nil || t.root == nil {
		return ctx, func(error) {}
	}
	ctx, span := otel.Tracer("opsseek/execution").Start(ctx, "opsseek."+strings.TrimPrefix(strings.TrimSpace(name), "opsseek."), trace.WithAttributes(attrs...))
	return ctx, func(err error) {
		endSpan(span, err)
	}
}

// StartSpan is used by domain schedulers for stable child stages such as
// workflow nodes. It keeps instrumentation out of business event formats.
func StartSpan(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span, func(error)) {
	ctx, span := otel.Tracer("opsseek/execution").Start(ctx, strings.TrimSpace(name), trace.WithAttributes(attrs...))
	return ctx, span, func(err error) { endSpan(span, err) }
}

func (t *ExecutionTrace) Event(ctx context.Context, eventType string, payload map[string]any) {
	if t == nil || t.root == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	name := strings.TrimSpace(eventType)
	key := eventKey(name, payload)
	switch {
	case name == "model.started":
		if span := t.spans["model"]; span != nil {
			endSpan(span, nil)
		}
		attrs := []attribute.KeyValue{attribute.String("opsseek.span.kind", "model")}
		appendPayloadAttributes(&attrs, payload, "iteration", "model_attempt")
		_, t.spans["model"] = otel.Tracer("opsseek/llm").Start(ctx, "opsseek.llm.request", trace.WithAttributes(attrs...))
		t.starts["model"] = time.Now()
	case name == "tool.requested" || name == "knowledge.requested":
		attrs := []attribute.KeyValue{attribute.String("opsseek.span.kind", strings.TrimSuffix(name, ".requested"))}
		appendPayloadAttributes(&attrs, payload, "tool", "activity", "iteration", "call_id", "query")
		_, t.spans[key] = otel.Tracer("opsseek/tools").Start(ctx, "opsseek."+strings.ReplaceAll(name, ".requested", ""), trace.WithAttributes(attrs...))
		t.starts[key] = time.Now()
	case name == "model.input":
		if span := t.spans["model"]; span != nil {
			content := payload["summary"]
			if payload["content"] != nil {
				content = payload["content"]
			}
			attrs := ContentAttributes("model.input", fmt.Sprint(content))
			if tokens, ok := eventInt64(payload["prompt_tokens"]); ok {
				attrs = append(attrs, attribute.Int64("opsseek.model.prompt_tokens", tokens))
				t.modelPromptTokens = tokens
			}
			span.SetAttributes(attrs...)
		}
		if tokens, ok := eventInt64(payload["prompt_tokens"]); ok {
			RecordLLMTokens(ctx, tokens, 0)
		}
	case name == "execution.completed":
		if tokens, ok := eventInt64(payload["completion_tokens"]); ok {
			RecordLLMTokens(ctx, 0, tokens)
		}
		if span := t.spans["model"]; span != nil {
			endSpan(span, nil)
			RecordLLMRequest(ctx, time.Since(t.starts["model"]), t.modelPromptTokens, 0, "succeeded")
			delete(t.spans, "model")
			delete(t.starts, "model")
		}
	case name == "tool.completed" || name == "tool.failed" || name == "knowledge.completed" || name == "knowledge.failed":
		span := t.spans[key]
		if span == nil {
			span = t.spans[baseEventKey(name, payload)]
		}
		if span != nil {
			if output, ok := payload["output"]; ok {
				prefix := "tool.output"
				if strings.HasPrefix(name, "knowledge.") {
					prefix = "knowledge.output"
				}
				span.SetAttributes(ContentAttributes(prefix, fmt.Sprint(output))...)
			}
			if name == "tool.failed" || name == "knowledge.failed" {
				endSpan(span, fmt.Errorf("%v", payload["error"]))
				if strings.HasPrefix(name, "knowledge.") {
					RecordKnowledgeRetrieval(ctx, time.Since(t.starts[key]), "failed")
				} else {
					RecordToolCall(ctx, time.Since(t.starts[key]), fmt.Sprint(payload["tool"]), "failed")
				}
			} else {
				endSpan(span, nil)
				if strings.HasPrefix(name, "knowledge.") {
					RecordKnowledgeRetrieval(ctx, time.Since(t.starts[key]), "succeeded")
				} else {
					RecordToolCall(ctx, time.Since(t.starts[key]), fmt.Sprint(payload["tool"]), "succeeded")
				}
			}
			delete(t.spans, key)
			delete(t.starts, key)
		}
	case name == "assistant.completed" || strings.HasPrefix(name, "execution."):
		if span := t.spans["model"]; span != nil {
			if output, ok := payload["text"]; ok {
				span.SetAttributes(ContentAttributes("model.output", fmt.Sprint(output))...)
			}
			endSpan(span, nil)
			RecordLLMRequest(ctx, time.Since(t.starts["model"]), 0, 0, "succeeded")
			delete(t.spans, "model")
			delete(t.starts, "model")
		}
	case name == "evidence.recorded" || name == "evidence.failed":
		attrs := []attribute.KeyValue{attribute.String("opsseek.span.kind", "evidence")}
		appendPayloadAttributes(&attrs, payload, "evidence_id", "tool", "call_id", "error_code")
		_, span := otel.Tracer("opsseek/evidence").Start(ctx, "opsseek.evidence.persist", trace.WithAttributes(attrs...))
		if name == "evidence.failed" {
			endSpan(span, fmt.Errorf("%v", payload["error"]))
		} else {
			endSpan(span, nil)
		}
	}
}

func eventInt64(value any) (int64, bool) {
	switch value := value.(type) {
	case int:
		return int64(value), true
	case int64:
		return value, true
	case float64:
		return int64(value), true
	default:
		return 0, false
	}
}

func (t *ExecutionTrace) End(err error) {
	if t == nil || t.root == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended {
		return
	}
	for key, span := range t.spans {
		endSpan(span, err)
		delete(t.spans, key)
	}
	t.ended = true
	endSpan(t.root, err)
}

func endSpan(span trace.Span, err error) {
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}

func eventKey(eventType string, payload map[string]any) string {
	return baseEventKey(eventType, payload) + ":" + fmt.Sprint(payload["call_id"])
}

func baseEventKey(eventType string, payload map[string]any) string {
	for _, suffix := range []string{".completed", ".failed", ".requested"} {
		eventType = strings.TrimSuffix(eventType, suffix)
	}
	return eventType
}

func appendPayloadAttributes(attrs *[]attribute.KeyValue, payload map[string]any, keys ...string) {
	for _, key := range keys {
		value, ok := payload[key]
		if !ok || value == nil {
			continue
		}
		text := fmt.Sprint(value)
		if key == "arguments" || key == "output" || key == "text" || key == "content" {
			*attrs = append(*attrs, ContentAttributes("opsseek."+key, text)...)
			continue
		}
		*attrs = append(*attrs, attribute.String("opsseek."+key, safeAttribute(text)))
	}
}

func safeAttribute(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 256 {
		value = value[:256]
	}
	return value
}

// ContentAttributes intentionally avoids putting prompts, credentials, or
// tool results into high-cardinality OTLP attributes. Full content stays in
// the platform event/evidence store and can be joined by the hash.
func ContentAttributes(prefix, content string) []attribute.KeyValue {
	prefix = strings.TrimPrefix(strings.TrimSpace(prefix), "opsseek.")
	content = strings.TrimSpace(content)
	hash := sha256.Sum256([]byte(content))
	attributes := []attribute.KeyValue{
		attribute.Int("opsseek."+prefix+".bytes", len(content)),
		attribute.String("opsseek."+prefix+".sha256", hex.EncodeToString(hash[:])),
		attribute.String("opsseek."+prefix+".summary", safeContentSummary(content)),
	}
	if captureFullContent.Load() {
		attributes = append(attributes, attribute.String("opsseek."+prefix+".content", safeContentContent(content)))
	}
	return attributes
}

func safeContentSummary(value string) string {
	lower := strings.ToLower(value)
	for _, marker := range []string{"password", "authorization", "api_key", "apikey", "secret", "private_key", "access_token"} {
		if strings.Contains(lower, marker) {
			return "[redacted]"
		}
	}
	return safeAttribute(value)
}

func safeContentContent(value string) string {
	for _, marker := range []string{"password", "authorization", "api_key", "apikey", "secret", "private_key", "access_token"} {
		if strings.Contains(strings.ToLower(value), marker) {
			return "[redacted]"
		}
	}
	return value
}
