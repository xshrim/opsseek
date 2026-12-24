package connector

import (
	"context"

	kt "opsseek/backend/tool/kafka"
)

type KafkaDraftInput struct {
	Brokers        []string `json:"brokers"`
	Username       string   `json:"username,omitempty"`
	Password       string   `json:"password,omitempty"`
	TLSServerName  string   `json:"tls_server_name,omitempty"`
	TLSCA          string   `json:"tls_ca,omitempty"`
	TLSCert        string   `json:"tls_cert,omitempty"`
	TLSKey         string   `json:"tls_key,omitempty"`
	TLSInsecure    bool     `json:"tls_insecure,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
}

func TestKafkaDraft(ctx context.Context, input KafkaDraftInput) error {
	_, err := kt.Health(ctx, kt.ConnectionInput{
		Brokers: input.Brokers, Username: input.Username, Password: input.Password,
		TLSServerName: input.TLSServerName, TLSCA: input.TLSCA, TLSCert: input.TLSCert,
		TLSKey: input.TLSKey, TLSInsecure: input.TLSInsecure, TimeoutSeconds: input.TimeoutSeconds,
	})
	return err
}
