package observability

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// Setup installs process-wide providers and cached instruments.
func TestOTLPStepExport(t *testing.T) {
	if os.Getenv("OPSK_OTLP_TEST_CHILD") == "" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestOTLPStepExport$")
		cmd.Env = append(os.Environ(), "OPSK_OTLP_TEST_CHILD=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", output, err)
		}
		return
	}
	t.Setenv("OPSK_OTEL_HEADERS", "")
	var metrics, traces bytes.Buffer
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/collector/v1/metrics":
			_, _ = io.Copy(&metrics, r.Body)
		case "/collector/v1/traces":
			_, _ = io.Copy(&traces, r.Body)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	ctx := t.Context()
	shutdown, err := Setup(ctx, "test", "test", server.URL+"/collector/", Build{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, run := StartExecution(ctx, "diagnosis")
	run.Event(ctx, "execution.started", nil)
	run.Event(ctx, "expert.resolved", nil)
	run.Event(ctx, "execution.completed", nil)
	run.End(nil)
	_ = shutdown(ctx)
	server.Close()
	if !bytes.Contains(metrics.Bytes(), []byte("opsseek.llm.step.duration")) || !bytes.Contains(traces.Bytes(), []byte("opsseek.expert.investigation")) {
		t.Fatalf("missing export, metrics=%d traces=%d", metrics.Len(), traces.Len())
	}
}

func TestExecutionStepMetrics(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	old := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	defer otel.SetMeterProvider(old)
	ctx, run := StartExecution(t.Context(), "diagnosis")
	for _, name := range []string{"execution.started", "expert_group.resolved", "execution.skill.activated", "model.started", "model.input", "model.completed", "tool.requested", "knowledge.requested", "tool.failed", "evidence.recorded", "knowledge.completed", "model.started", "execution.cancelled"} {
		run.Event(ctx, name, map[string]any{"call_id": "unique-id", "tool": "lookup", "name": "private-name", "prompt_tokens": 27})
	}
	run.End(nil)
	var snapshot metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &snapshot); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"execution:cancelled": true, "expert:cancelled": true, "skill:succeeded": true, "model:succeeded": true, "model:cancelled": true, "knowledge:succeeded": true, "tool:failed": true, "evidence:succeeded": true}
	counts, durations := 0, 0
	for _, scope := range snapshot.ScopeMetrics {
		for _, m := range scope.Metrics {
			switch m.Name {
			case "opsseek.llm.steps":
				for _, point := range m.Data.(metricdata.Sum[int64]).DataPoints {
					a := point.Attributes
					kind, _ := a.Value("step.kind")
					result, _ := a.Value("result")
					purpose, _ := a.Value("purpose")
					key := kind.AsString() + ":" + result.AsString()
					if !want[key] || a.Len() != 3 || purpose.AsString() != "diagnosis" || point.Value != 1 {
						t.Errorf("unexpected step %+v", point)
					}
					counts++
				}
			case "opsseek.llm.step.duration":
				for _, point := range m.Data.(metricdata.Histogram[float64]).DataPoints {
					durations += int(point.Count)
				}
			}
		}
	}
	if counts != len(want) || durations != len(want) {
		t.Fatalf("counts=%d durations=%d", counts, durations)
	}
}

func TestSetupWithoutEndpointIsNoop(t *testing.T) {
	shutdown, err := Setup(context.Background(), "test", "test", "", Build{Version: "test", Commit: "abc"})
	if err != nil {
		t.Fatalf("Setup() error = %v", err)
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown() error = %v", err)
	}
	RecordTask(context.Background(), "test", "success", time.Millisecond)
	RecordConnector(context.Background(), "test", "failure", time.Millisecond)
	RecordLLM(context.Background(), "success", 10)
	RecordError(context.Background(), "test", "expected")
}

func TestTelemetryExportErrorsUseSignalFields(t *testing.T) {
	tests := []struct {
		input, signal, message string
	}{
		{"traces export: Post \"http://collector/v1/traces\": refused", "traces", "Post \"http://collector/v1/traces\": refused"},
		{"failed to upload metrics: Post \"http://collector/v1/metrics\": refused", "metrics", "Post \"http://collector/v1/metrics\": refused"},
	}
	for _, test := range tests {
		signal, message := telemetryErrorFields(errors.New(test.input))
		if signal != test.signal || message != test.message {
			t.Errorf("telemetryErrorFields() = (%q, %q), want (%q, %q)", signal, message, test.signal, test.message)
		}
	}
}

func TestExportStatusLogsOnlyTransitions(t *testing.T) {
	var output bytes.Buffer
	status := &exportStatus{
		seen:       make(map[string]bool),
		successful: make(map[string]bool),
		logger:     log.New(&output, "", 0),
	}
	tracesFailure := errors.New("traces export: Post \"http://collector/v1/traces\": refused")
	metricsFailure := errors.New("failed to upload metrics: Post \"http://collector/v1/metrics\": refused")
	for _, item := range []struct {
		signal string
		err    error
	}{
		{"traces", nil},
		{"traces", nil},
		{"traces", tracesFailure},
		{"traces", tracesFailure},
		{"metrics", metricsFailure},
		{"metrics", metricsFailure},
		{"traces", nil},
		{"traces", nil},
	} {
		status.report(item.signal, item.err)
	}
	want := "traces export: success\ntraces export: Post \"http://collector/v1/traces\": refused\nmetrics export: Post \"http://collector/v1/metrics\": refused\ntraces export: success\n"
	if got := output.String(); got != want {
		t.Fatalf("logs = %q, want %q", got, want)
	}
}

func TestSetupWithInvalidEndpointDoesNotFailStartup(t *testing.T) {
	shutdown, err := Setup(context.Background(), "test", "test", "not a URL", Build{})
	if err != nil {
		t.Fatalf("Setup() error = %v", err)
	}
	if shutdown == nil {
		t.Fatal("Setup() returned nil shutdown function")
	}
}

func TestExporterHeaders(t *testing.T) {
	got := exporterHeaders("Authorization=Bearer token, x-api-key=abc,invalid")
	if got["Authorization"] != "Bearer token" || got["x-api-key"] != "abc" || len(got) != 2 {
		t.Fatalf("exporterHeaders() = %#v", got)
	}
}

func TestContentAttributesUseStablePrefix(t *testing.T) {
	attributes := ContentAttributes("opsseek.prompt", "hello")
	if len(attributes) != 3 || attributes[0].Key != "opsseek.prompt.bytes" {
		t.Fatalf("ContentAttributes() = %#v", attributes)
	}
}
