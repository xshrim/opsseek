package connector

import (
	"context"
	"errors"
	"strings"

	natstool "opsseek/backend/tool/nats"
)

type natsAdapter struct{ connection natstool.ConnectionInput }

func newNATSAdapter(target Target, _ Limits) (Adapter, error) {
	in := natstool.ConnectionInput{URL: configString(target.Resource.Config, "url"), MonitoringURL: configString(target.Resource.Config, "monitoring_url"), TimeoutSeconds: configInt(target.Resource.Config, "timeout_seconds"), TLSInsecure: configBool(target.Resource.Config, "tls_insecure")}
	secret := secretFields(target.Secret)
	in.Username, in.Password, in.Token = strings.TrimSpace(secret["username"]), secret["password"], secret["token"]
	in.TLSCA, in.TLSCert, in.TLSKey = secret["tls_ca"], secret["tls_cert"], secret["tls_key"]
	if in.URL == "" {
		return nil, connectorError(CategoryConfiguration, "configure NATS", false, errors.New("url is required"))
	}
	return &natsAdapter{connection: in}, nil
}

func (a *natsAdapter) Kind() string               { return "NATS" }
func (a *natsAdapter) Capabilities() []Capability { return nil }
func (a *natsAdapter) Test(ctx context.Context) error {
	_, err := natstool.Health(ctx, a.connection)
	return natsError("test NATS connection", err)
}

func natsError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return connectorError(CategoryTimeout, operation, true, err)
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "authorization") || strings.Contains(message, "authentication") || strings.Contains(message, "permission") {
		return connectorError(CategoryAuthentication, operation, false, err)
	}
	return connectorError(CategoryUpstream, operation, true, err)
}
