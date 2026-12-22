package observability

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

type Build struct {
	Version, Commit string
}

// Setup configures the standard OTLP HTTP exporters. An empty endpoint keeps
// local development dependency-free while leaving instrumentation active as a
// no-op through the global OpenTelemetry API.
func Setup(ctx context.Context, serviceName, environment, endpoint string, build Build) (func(context.Context) error, error) {
	SetFullContentCapture(strings.EqualFold(strings.TrimSpace(os.Getenv("OPSK_OTEL_CAPTURE_CONTENT")), "full"))
	if strings.TrimSpace(endpoint) == "" {
		return noopShutdown(), nil
	}
	status := &exportStatus{seen: make(map[string]bool), successful: make(map[string]bool), logger: log.Default()}
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		signal, message := telemetryErrorFields(err)
		status.report(signal, errors.New(message))
	}))
	res, err := resource.New(ctx, resource.WithAttributes(
		attribute.String("service.name", serviceName),
		attribute.String("service.instance.id", rand.Text()),
		attribute.String("service.version", build.Version),
		attribute.String("service.instance.commit", build.Commit),
		attribute.String("deployment.environment.name", environment),
	))
	if err != nil {
		return noopShutdown(), nil
	}
	headers := exporterHeaders(os.Getenv("OPSK_OTEL_HEADERS"))
	base, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return noopShutdown(), nil
	}
	traceOptions := []otlptracehttp.Option{otlptracehttp.WithEndpointURL(base.JoinPath("v1/traces").String())}
	if len(headers) > 0 {
		traceOptions = append(traceOptions, otlptracehttp.WithHeaders(headers))
	}
	traceExporter, err := otlptracehttp.New(ctx, traceOptions...)
	if err != nil {
		return noopShutdown(), nil
	}
	metricOptions := []otlpmetrichttp.Option{otlpmetrichttp.WithEndpointURL(base.JoinPath("v1/metrics").String())}
	if len(headers) > 0 {
		metricOptions = append(metricOptions, otlpmetrichttp.WithHeaders(headers))
	}
	metricExporter, err := otlpmetrichttp.New(ctx, metricOptions...)
	if err != nil {
		_ = traceExporter.Shutdown(ctx)
		return noopShutdown(), nil
	}
	traces := sdktrace.NewTracerProvider(sdktrace.WithBatcher(&traceStatusExporter{SpanExporter: traceExporter, status: status}), sdktrace.WithResource(res))
	metrics := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(&metricStatusExporter{Exporter: metricExporter, status: status}, sdkmetric.WithInterval(30*time.Second))),
	)
	otel.SetTracerProvider(traces)
	otel.SetMeterProvider(metrics)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	return func(shutdownCtx context.Context) error {
		// Telemetry is best-effort. A collector being stopped or unreachable must
		// never turn a successful command or graceful process shutdown into an
		// application warning or failure.
		_ = errors.Join(metrics.Shutdown(shutdownCtx), traces.Shutdown(shutdownCtx))
		return nil
	}, nil
}

func exporterHeaders(value string) map[string]string {
	result := map[string]string{}
	for _, item := range strings.Split(value, ",") {
		parts := strings.SplitN(strings.TrimSpace(item), "=", 2)
		if len(parts) == 2 && strings.TrimSpace(parts[0]) != "" {
			result[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
		}
	}
	return result
}

type exportStatus struct {
	mu         sync.Mutex
	seen       map[string]bool
	successful map[string]bool
	logger     *log.Logger
}

func (s *exportStatus) report(signal string, err error) {
	success := err == nil
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seen[signal] && s.successful[signal] == success {
		return
	}
	s.seen[signal] = true
	s.successful[signal] = success
	if err == nil {
		s.logger.Printf("%s export: success", signal)
		return
	}
	_, message := telemetryErrorFields(err)
	s.logger.Printf("%s export: %s", signal, message)
}

type traceStatusExporter struct {
	sdktrace.SpanExporter
	status *exportStatus
}

func (e *traceStatusExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	err := e.SpanExporter.ExportSpans(ctx, spans)
	if err == nil {
		e.status.report("traces", nil)
	}
	return err
}

type metricStatusExporter struct {
	sdkmetric.Exporter
	status *exportStatus
}

func (e *metricStatusExporter) Export(ctx context.Context, metrics *metricdata.ResourceMetrics) error {
	err := e.Exporter.Export(ctx, metrics)
	if err == nil {
		e.status.report("metrics", nil)
	}
	return err
}

func telemetryErrorFields(err error) (string, string) {
	message := err.Error()
	for _, item := range []struct{ prefix, signal string }{
		{"traces export: ", "traces"},
		{"failed to upload metrics: ", "metrics"},
	} {
		if strings.HasPrefix(message, item.prefix) {
			return item.signal, strings.TrimPrefix(message, item.prefix)
		}
	}
	return "unknown", message
}

// Telemetry is optional. A malformed or unavailable OTLP endpoint must never
// prevent the application process from starting or serving requests.
func noopShutdown() func(context.Context) error {
	return func(context.Context) error { return nil }
}

var instruments struct {
	once                  sync.Once
	tasks                 metric.Int64Counter
	taskDuration          metric.Float64Histogram
	connectors            metric.Int64Counter
	connectorDuration     metric.Float64Histogram
	llmExecutions         metric.Int64Counter
	llmTokens             metric.Int64Counter
	errors                metric.Int64Counter
	notificationQueued    metric.Int64Gauge
	notificationLeased    metric.Int64Gauge
	notificationDead      metric.Int64Gauge
	notificationOldest    metric.Float64Gauge
	backgroundRunning     metric.Int64Gauge
	backgroundFailed      metric.Int64Gauge
	backgroundLastSuccess metric.Int64Gauge
	backgroundQueue       metric.Int64Gauge
	backgroundOldest      metric.Float64Gauge
	engineActive          metric.Int64UpDownCounter
	engineCapacity        metric.Int64Gauge
	engineQueued          metric.Int64Gauge
	engineWaitDuration    metric.Float64Histogram
	executionQueueWait    metric.Float64Histogram
	executionRetries      metric.Int64Counter
	leaseRecoveries       metric.Int64Counter
	llmSteps              metric.Int64Counter
	llmStepDuration       metric.Float64Histogram
	llmRequestDuration    metric.Float64Histogram
	llmInputTokens        metric.Int64Counter
	llmOutputTokens       metric.Int64Counter
	toolCallDuration      metric.Float64Histogram
	knowledgeDuration     metric.Float64Histogram
	evidenceDuration      metric.Float64Histogram
	evidenceFailures      metric.Int64Counter
}

func initializeInstruments() {
	instruments.once.Do(func() {
		meter := otel.Meter("opsseek/backend")
		instruments.tasks, _ = meter.Int64Counter("opsseek.tasks", metric.WithDescription("Completed background tasks"))
		instruments.taskDuration, _ = meter.Float64Histogram("opsseek.task.duration", metric.WithUnit("s"))
		instruments.connectors, _ = meter.Int64Counter("opsseek.connector.calls")
		instruments.connectorDuration, _ = meter.Float64Histogram("opsseek.connector.duration", metric.WithUnit("s"))
		instruments.llmExecutions, _ = meter.Int64Counter("opsseek.llm.executions")
		instruments.llmTokens, _ = meter.Int64Counter("opsseek.llm.tokens")
		instruments.errors, _ = meter.Int64Counter("opsseek.errors")
		instruments.notificationQueued, _ = meter.Int64Gauge("opsseek.notification.queue.queued")
		instruments.notificationLeased, _ = meter.Int64Gauge("opsseek.notification.queue.delivering")
		instruments.notificationDead, _ = meter.Int64Gauge("opsseek.notification.queue.dead_letter")
		instruments.notificationOldest, _ = meter.Float64Gauge("opsseek.notification.queue.oldest_age", metric.WithUnit("s"))
		instruments.backgroundRunning, _ = meter.Int64Gauge("opsseek.background.running")
		instruments.backgroundFailed, _ = meter.Int64Gauge("opsseek.background.failed")
		instruments.backgroundLastSuccess, _ = meter.Int64Gauge("opsseek.background.last_success", metric.WithUnit("s"))
		instruments.backgroundQueue, _ = meter.Int64Gauge("opsseek.background.queue")
		instruments.backgroundOldest, _ = meter.Float64Gauge("opsseek.background.queue.oldest_age", metric.WithUnit("s"))
		instruments.engineActive, _ = meter.Int64UpDownCounter("opsseek.engine.slot.active")
		instruments.engineCapacity, _ = meter.Int64Gauge("opsseek.engine.slot.capacity")
		instruments.engineQueued, _ = meter.Int64Gauge("opsseek.engine.slot.queued")
		instruments.engineWaitDuration, _ = meter.Float64Histogram("opsseek.engine.slot.wait.duration", metric.WithUnit("s"))
		instruments.executionQueueWait, _ = meter.Float64Histogram("opsseek.execution.queue.wait.duration", metric.WithUnit("s"))
		instruments.executionRetries, _ = meter.Int64Counter("opsseek.execution.retries")
		instruments.leaseRecoveries, _ = meter.Int64Counter("opsseek.execution.lease.recoveries")
		instruments.llmSteps, _ = meter.Int64Counter("opsseek.llm.steps")
		instruments.llmStepDuration, _ = meter.Float64Histogram("opsseek.llm.step.duration", metric.WithUnit("s"))
		instruments.llmRequestDuration, _ = meter.Float64Histogram("opsseek.llm.request.duration", metric.WithUnit("s"))
		instruments.llmInputTokens, _ = meter.Int64Counter("opsseek.llm.request.input_tokens")
		instruments.llmOutputTokens, _ = meter.Int64Counter("opsseek.llm.request.output_tokens")
		instruments.toolCallDuration, _ = meter.Float64Histogram("opsseek.tool.call.duration", metric.WithUnit("s"))
		instruments.knowledgeDuration, _ = meter.Float64Histogram("opsseek.knowledge.retrieval.duration", metric.WithUnit("s"))
		instruments.evidenceDuration, _ = meter.Float64Histogram("opsseek.evidence.persist.duration", metric.WithUnit("s"))
		instruments.evidenceFailures, _ = meter.Int64Counter("opsseek.evidence.persist.failures")
	})
}

func RecordEngineSlot(ctx context.Context, capacity, active, queued int64) {
	initializeInstruments()
	instruments.engineCapacity.Record(ctx, capacity)
	instruments.engineActive.Add(ctx, active)
	instruments.engineQueued.Record(ctx, queued)
}

func RecordEngineSlotWait(ctx context.Context, duration time.Duration, result string) {
	initializeInstruments()
	instruments.engineWaitDuration.Record(ctx, duration.Seconds(), metric.WithAttributes(attribute.String("result", result)))
	instruments.executionQueueWait.Record(ctx, duration.Seconds(), metric.WithAttributes(attribute.String("result", result)))
}

func RecordExecutionRetry(ctx context.Context, component string) {
	initializeInstruments()
	instruments.executionRetries.Add(ctx, 1, metric.WithAttributes(attribute.String("component", component)))
}

func RecordLeaseRecovery(ctx context.Context, component string) {
	initializeInstruments()
	instruments.leaseRecoveries.Add(ctx, 1, metric.WithAttributes(attribute.String("component", component)))
}

func recordStep(ctx context.Context, purpose, kind, result string, duration time.Duration) {
	initializeInstruments()
	attrs := metric.WithAttributes(attribute.String("purpose", purpose), attribute.String("step.kind", kind), attribute.String("result", result))
	instruments.llmSteps.Add(ctx, 1, attrs)
	instruments.llmStepDuration.Record(ctx, duration.Seconds(), attrs)
	if kind == "model" {
		instruments.llmRequestDuration.Record(ctx, duration.Seconds(), metric.WithAttributes(attribute.String("result", result)))
	}
}

func RecordLLMTokens(ctx context.Context, inputTokens, outputTokens int64) {
	initializeInstruments()
	if inputTokens > 0 {
		instruments.llmInputTokens.Add(ctx, inputTokens, metric.WithAttributes(attribute.String("token.kind", "input")))
	}
	if outputTokens > 0 {
		instruments.llmOutputTokens.Add(ctx, outputTokens, metric.WithAttributes(attribute.String("token.kind", "output")))
	}
}

func RecordToolCall(ctx context.Context, duration time.Duration, toolName, result string) {
	initializeInstruments()
	instruments.toolCallDuration.Record(ctx, duration.Seconds(), metric.WithAttributes(attribute.String("tool", safeMetricLabel(toolName)), attribute.String("result", result)))
}

func RecordKnowledgeRetrieval(ctx context.Context, duration time.Duration, result string) {
	initializeInstruments()
	instruments.knowledgeDuration.Record(ctx, duration.Seconds(), metric.WithAttributes(attribute.String("result", result)))
}

func RecordEvidencePersistence(ctx context.Context, duration time.Duration, failed bool) {
	initializeInstruments()
	instruments.evidenceDuration.Record(ctx, duration.Seconds())
	if failed {
		instruments.evidenceFailures.Add(ctx, 1)
	}
}

func safeMetricLabel(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 96 {
		return value[:96]
	}
	return value
}

func RecordBackground(ctx context.Context, module string, running, failed bool, lastSuccess int64) {
	initializeInstruments()
	attrs := metric.WithAttributes(attribute.String("module", module))
	var up, failure int64
	if running {
		up = 1
	}
	if failed {
		failure = 1
	}
	instruments.backgroundRunning.Record(ctx, up, attrs)
	instruments.backgroundFailed.Record(ctx, failure, attrs)
	instruments.backgroundLastSuccess.Record(ctx, lastSuccess, attrs)
}

func RecordBackgroundQueue(ctx context.Context, queue string, queued, leased, failed int64, oldest float64) {
	initializeInstruments()
	for state, count := range map[string]int64{"queued": queued, "leased": leased, "failed": failed} {
		instruments.backgroundQueue.Record(ctx, count, metric.WithAttributes(attribute.String("queue", queue), attribute.String("state", state)))
	}
	instruments.backgroundOldest.Record(ctx, oldest, metric.WithAttributes(attribute.String("queue", queue)))
}

func RecordTask(ctx context.Context, kind, result string, duration time.Duration) {
	initializeInstruments()
	attrs := metric.WithAttributes(attribute.String("task.kind", kind), attribute.String("result", result))
	instruments.tasks.Add(ctx, 1, attrs)
	instruments.taskDuration.Record(ctx, duration.Seconds(), attrs)
}

func RecordConnector(ctx context.Context, capability, result string, duration time.Duration) {
	initializeInstruments()
	attrs := metric.WithAttributes(attribute.String("connector.capability", capability), attribute.String("result", result))
	instruments.connectors.Add(ctx, 1, attrs)
	instruments.connectorDuration.Record(ctx, duration.Seconds(), attrs)
}

func RecordLLM(ctx context.Context, result string, totalTokens int64) {
	initializeInstruments()
	instruments.llmExecutions.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
	if totalTokens > 0 {
		instruments.llmTokens.Add(ctx, totalTokens, metric.WithAttributes(attribute.String("token.kind", "total")))
	}
}

func RecordError(ctx context.Context, component, category string) {
	initializeInstruments()
	instruments.errors.Add(ctx, 1, metric.WithAttributes(attribute.String("component", component), attribute.String("category", category)))
}

func RecordNotificationQueue(ctx context.Context, queued, delivering, deadLetter int64, oldestAge time.Duration) {
	initializeInstruments()
	instruments.notificationQueued.Record(ctx, queued)
	instruments.notificationLeased.Record(ctx, delivering)
	instruments.notificationDead.Record(ctx, deadLetter)
	instruments.notificationOldest.Record(ctx, oldestAge.Seconds())
}
