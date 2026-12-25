package connector

import (
	"context"
	"encoding/json"

	"opsseek/backend/resource"
)

type ObservabilityDraftInput struct {
	URL            string `json:"url"`
	TenantID       string `json:"tenant_id,omitempty"`
	Username       string `json:"username,omitempty"`
	Password       string `json:"password,omitempty"`
	Token          string `json:"token,omitempty"`
	TLSCA          string `json:"tls_ca,omitempty"`
	TLSCert        string `json:"tls_cert,omitempty"`
	TLSKey         string `json:"tls_key,omitempty"`
	TLSInsecure    bool   `json:"tls_insecure,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

func testObservabilityDraft(ctx context.Context, kind, path string, in ObservabilityDraftInput) error {
	config := map[string]any{
		"url":             in.URL,
		"timeout_seconds": in.TimeoutSeconds,
		"tls_insecure":    in.TLSInsecure,
	}
	if kind == "Loki" && in.TenantID != "" {
		config["tenant_id"] = in.TenantID
	}
	secret, err := json.Marshal(map[string]string{
		"tenant_id": in.TenantID, "username": in.Username,
		"password": in.Password,
		"token":    in.Token,
		"tls_ca":   in.TLSCA,
		"tls_cert": in.TLSCert,
		"tls_key":  in.TLSKey,
	})
	if err != nil {
		return err
	}
	executor, err := newHTTPExecutor(Target{Resource: resource.Resource{Config: config}, Secret: secret}, nil, 1<<20)
	if err != nil {
		return err
	}
	_, err = executor.get(ctx, "test "+kind+" connection", path, nil)
	return err
}

func TestPrometheusDraft(ctx context.Context, in ObservabilityDraftInput) error {
	return testObservabilityDraft(ctx, "Prometheus", "/api/v1/status/buildinfo", in)
}

func TestLokiDraft(ctx context.Context, in ObservabilityDraftInput) error {
	return testObservabilityDraft(ctx, "Loki", "/loki/api/v1/status/buildinfo", in)
}

func TestTempoDraft(ctx context.Context, in ObservabilityDraftInput) error {
	return testObservabilityDraft(ctx, "Tempo", "/ready", in)
}

func TestJaegerDraft(ctx context.Context, in ObservabilityDraftInput) error {
	return testObservabilityDraft(ctx, "Jaeger", "/", in)
}

func TestSkywalkingDraft(ctx context.Context, in ObservabilityDraftInput) error {
	return testObservabilityDraft(ctx, "Skywalking", "/healthCheck", in)
}

func TestAlertmanagerDraft(ctx context.Context, in ObservabilityDraftInput) error {
	return testObservabilityDraft(ctx, "Alertmanager", "/-/ready", in)
}
