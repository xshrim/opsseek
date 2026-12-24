package connector

import (
	"context"
	"encoding/json"
	"errors"

	nt "opsseek/backend/tool/nacos"
)

type nacosAdapter struct{ input nt.ConnectionInput }

func newNacosAdapter(target Target, limits Limits) (Adapter, error) {
	in := nt.ConnectionInput{Host: configString(target.Resource.Config, "host"), Port: configPort(target.Resource.Config, 8848), TLSInsecure: configBool(target.Resource.Config, "tls_insecure"), TimeoutSeconds: intValue(target.Resource.Config, "timeout_seconds")}
	if in.Host == "" {
		return nil, connectorError(CategoryConfiguration, "configure Nacos", false, errors.New("host is required"))
	}
	if len(target.Secret) > 0 {
		var values map[string]any
		if json.Unmarshal(target.Secret, &values) == nil {
			in.Username = stringValue(values, "username")
			in.Password = stringValue(values, "password")
			in.AccessToken = stringValue(values, "access_token")
			in.TLSCA = stringValue(values, "tls_ca")
			in.TLSCert = stringValue(values, "tls_cert")
			in.TLSKey = stringValue(values, "tls_key")
		}
	}
	if limits.Timeout > 0 && in.TimeoutSeconds == 0 {
		in.TimeoutSeconds = int(limits.Timeout.Seconds())
	}
	return &nacosAdapter{input: in}, nil
}
func (a *nacosAdapter) Kind() string               { return "Nacos" }
func (a *nacosAdapter) Capabilities() []Capability { return []Capability{CapabilityNacosHealth} }
func (a *nacosAdapter) Test(ctx context.Context) error {
	_, err := nt.Health(ctx, a.input)
	if err != nil {
		return connectorError(CategoryUpstream, "test Nacos connection", true, err)
	}
	return nil
}
