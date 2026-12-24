package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"opsseek/backend/engine"
	natstool "opsseek/backend/tool/nats"
)

func (s *Service) resolveNATSTools(ctx context.Context, item engine.ContextResource, add engineToolAdder) error {
	if strings.EqualFold(strings.TrimSpace(item.Form), "agent") {
		return fmt.Errorf("NATS agent resources must use the MCP provider")
	}
	in := natstool.ConnectionInput{URL: stringValue(item.Config, "url"), MonitoringURL: stringValue(item.Config, "monitoring_url"), TimeoutSeconds: intValue(item.Config, "timeout_seconds"), TLSInsecure: configBool(item.Config, "tls_insecure")}
	raw, configured, err := s.resourceSecret(ctx, item.ID)
	if err != nil {
		return err
	}
	if configured {
		var values map[string]any
		if err = json.Unmarshal(raw, &values); err != nil {
			return err
		}
		in.Username, in.Password, in.Token = stringValue(values, "username"), stringValue(values, "password"), stringValue(values, "token")
		in.TLSCA, in.TLSCert, in.TLSKey = stringValue(values, "tls_ca"), stringValue(values, "tls_cert"), stringValue(values, "tls_key")
	}
	for _, info := range natstool.ListTools() {
		name := info.Name
		add(name, func(callCtx context.Context, args map[string]any) (engine.ToolResult, error) {
			var output any
			var callErr error
			switch name {
			case "nats_health":
				output, callErr = natstool.Health(callCtx, in)
			case "nats_server_info":
				output, callErr = natstool.ServerInfo(callCtx, in)
			case "nats_connections":
				output, callErr = natstool.Connections(callCtx, in)
			case "nats_jetstream_status":
				output, callErr = natstool.JetStreamStatus(callCtx, in)
			case "nats_streams":
				output, callErr = natstool.Streams(callCtx, in, intValue(args, "limit"))
			case "nats_stream_info":
				output, callErr = natstool.StreamInfo(callCtx, in, stringValue(args, "stream"))
			case "nats_consumers":
				output, callErr = natstool.Consumers(callCtx, in, stringValue(args, "stream"), intValue(args, "limit"))
			case "nats_consumer_info":
				output, callErr = natstool.ConsumerInfo(callCtx, in, stringValue(args, "stream"), stringValue(args, "consumer"))
			}
			if callErr != nil {
				return engine.ToolResult{}, natsError(name, callErr)
			}
			return engine.ToolResult{Output: output, Untrusted: true}, nil
		})
	}
	return nil
}
