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
	mu      sync.Mutex
	root    trace.Span
	purpose string
	active  map[string]activeStep
	started time.Time
	ended   bool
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
	return ctx, &ExecutionTrace{root: span, purpose: kind, active: make(map[string]activeStep)}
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

type activeStep struct {
	span       trace.Span
	kind, tool string
	start      time.Time
}

func (t *ExecutionTrace) Event(ctx context.Context, name string, payload map[string]any) {
	if t == nil || t.root == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended {
		return
	}
	kind := stepKind(name, payload)
	result := eventTerminalStatus(name, "")
	now := time.Now()
	switch {
	case name == "execution.started" || name == "workflow.started":
		t.started = now
		t.root.SetAttributes(attribute.String("opsseek.span.kind", "execution"))
	case isExecutionBoundary(name) || name == "workflow.waiting_approval":
		if t.started.IsZero() {
			return
		}
		for key := range t.active {
			t.finish(ctx, key, result, nil)
		}
		recordStep(ctx, t.purpose, "execution", result, now.Sub(t.started))
		t.started = time.Time{}
		t.root.SetAttributes(attribute.String("opsseek.result", result))
		if result == "failed" || result == "cancelled" {
			t.root.SetStatus(codes.Error, result)
		}
		RecordLLMTokens(ctx, payloadInt(payload, "prompt_tokens"), payloadInt(payload, "completion_tokens"))
		if estimated, ok := payload["estimated"].(bool); ok {
			t.root.SetAttributes(attribute.Bool("opsseek.tokens.estimated", estimated))
		}
	case name == "model.input":
		if model, ok := t.active["model"]; ok {
			content := firstPayloadString(payload, "content", "summary")
			tokens := payloadInt(payload, "prompt_tokens")
			model.span.SetAttributes(ContentAttributes("model.input", content)...)
			model.span.SetAttributes(attribute.Int64("opsseek.model.prompt_tokens", tokens))

		}
	case name == "assistant.completed":
		if output, ok := payload["text"]; ok {
			t.root.SetAttributes(ContentAttributes("model.output", fmt.Sprint(output))...)
		}
	case name == "expert.resolved" || name == "expert_group.resolved" || name == "model.started" || name == "tool.requested" || name == "knowledge.requested" || name == "workflow.node.started":
		key := stepKey(name, payload)
		if _, exists := t.active[key]; exists {
			return
		}
		attrs := []attribute.KeyValue{attribute.String("opsseek.span.kind", kind)}
		appendPayloadAttributes(&attrs, payload, "iteration", "model_attempt", "tool", "activity", "call_id", "node_id", "node_type", "model_name", "provider_id", "expert_id", "expert_group_id", "member_count", "resolution_us")
		spanName := "opsseek." + kind
		if kind == "model" {
			spanName = "opsseek.llm.request"
		} else if kind == "expert" {
			spanName = "opsseek.expert.investigation"
		}
		_, span := otel.Tracer("opsseek/llm").Start(ctx, spanName, trace.WithAttributes(attrs...))
		t.active[key] = activeStep{span: span, kind: kind, start: now, tool: payloadString(payload, "tool")}
	case kind == "skill" || kind == "expert" || kind == "evidence" || name == "knowledge.unavailable":
		if result == "" {
			return
		}
		duration := eventDuration(payload)
		attrs := []attribute.KeyValue{attribute.String("opsseek.span.kind", kind), attribute.String("opsseek.result", result)}
		appendPayloadAttributes(&attrs, payload, "source", "skill_id", "skill_version_id", "expert_id", "expert_group_id", "evidence_id", "call_id", "iteration", "error_code", "activation", "member_count")
		spanName := "opsseek." + kind
		if kind == "evidence" {
			spanName = "opsseek.evidence.persist"
			RecordEvidencePersistence(ctx, duration, result == "failed")
		}
		_, span := otel.Tracer("opsseek/llm").Start(ctx, spanName, trace.WithTimestamp(now.Add(-duration)), trace.WithAttributes(attrs...))
		if result == "failed" || result == "unavailable" {
			span.SetStatus(codes.Error, result)
		}
		span.End(trace.WithTimestamp(now))
		recordStep(ctx, t.purpose, kind, result, duration)
	case result != "" && (kind == "model" || kind == "tool" || kind == "knowledge" || strings.HasPrefix(name, "workflow.node.")):
		t.finish(ctx, stepKey(name, payload), result, payload)
	}
}

func stepKey(name string, payload map[string]any) string {
	if eventKind(name) == "expert" {
		return name
	}
	if strings.HasPrefix(name, "workflow.node.") {
		return "node:" + payloadString(payload, "node_id")
	}
	kind := eventKind(name)
	if kind == "model" {
		return kind
	}
	return kind + ":" + eventCallID(payload)
}

func (t *ExecutionTrace) finish(ctx context.Context, key, result string, payload map[string]any) {
	item, ok := t.active[key]
	if !ok {
		return
	}
	delete(t.active, key)
	duration := time.Since(item.start)
	if item.kind == "model" && payload != nil {
		if estimated, ok := payload["estimated"].(bool); ok {
			item.span.SetAttributes(attribute.Bool("opsseek.tokens.estimated", estimated))
		}
		item.span.SetAttributes(attribute.Int64("opsseek.model.total_tokens", payloadInt(payload, "total_tokens")))
	}
	if output, ok := payload["output"]; ok {
		item.span.SetAttributes(ContentAttributes(item.kind+".output", fmt.Sprint(output))...)
	}
	if result != "succeeded" {
		item.span.SetStatus(codes.Error, result)
	}
	item.span.SetAttributes(attribute.String("opsseek.result", result))
	item.span.End()
	recordStep(ctx, t.purpose, item.kind, result, duration)
	switch item.kind {
	case "tool":
		RecordToolCall(ctx, duration, item.tool, result)
	case "knowledge":
		RecordKnowledgeRetrieval(ctx, duration, result)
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
	for key := range t.active {
		t.finish(context.Background(), key, "cancelled", nil)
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
