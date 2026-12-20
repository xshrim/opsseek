package connector

import (
	"context"

	kt "opsseek/backend/tool/kafka"
)

type KafkaDraftInput struct {
	Brokers        []string `json:"brokers"`
	Username       string   `json:"username,omitempty"`
	Password       string   `json:"password,omitempty"`
	TLS            bool     `json:"tls,omitempty"`
	TLSServerName  string   `json:"tls_server_name,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
}

func TestKafkaDraft(ctx context.Context, input KafkaDraftInput) error {
	_, err := kt.Health(ctx, kt.ConnectionInput{Brokers: input.Brokers, Username: input.Username, Password: input.Password, TLS: input.TLS, TLSServerName: input.TLSServerName, TimeoutSeconds: input.TimeoutSeconds})
	return err
}
