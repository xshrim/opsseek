package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"opsseek/backend/engine"
	host "opsseek/backend/tool/host"
	"strings"
)

func (s *Service) resolveHostTools(ctx context.Context, item engine.ContextResource, add engineToolAdder) error {
	if strings.EqualFold(strings.TrimSpace(item.Form), "agent") {
		return fmt.Errorf("Host agent resources must use the MCP provider")
	}
	connection, err := s.hostConnection(ctx, item)
	if err != nil {
		return err
	}
	add("host_info", func(ctx context.Context, args map[string]any) (engine.ToolResult, error) {
		input, err := decodeHost[host.InfoInput](args)
		if err != nil {
			return engine.ToolResult{}, err
		}
		input.ConnectionInput = connection
		return hostOutput(host.Info(ctx, input))
	})
	add("host_metrics", func(ctx context.Context, args map[string]any) (engine.ToolResult, error) {
		input, err := decodeHost[host.MetricsInput](args)
		if err != nil {
			return engine.ToolResult{}, err
		}
		input.ConnectionInput = connection
		return hostOutput(host.Metrics(ctx, input))
	})
	add("host_processes", func(ctx context.Context, args map[string]any) (engine.ToolResult, error) {
		input, err := decodeHost[host.ProcessesInput](args)
		if err != nil {
			return engine.ToolResult{}, err
		}
		input.ConnectionInput = connection
		return hostOutput(host.Processes(ctx, input))
	})
	add("host_process_listeners", func(ctx context.Context, args map[string]any) (engine.ToolResult, error) {
		input, err := decodeHost[host.ListenersInput](args)
		if err != nil {
			return engine.ToolResult{}, err
		}
		input.ConnectionInput = connection
		return hostOutput(host.Listeners(ctx, input))
	})
	add("host_file_logs", func(ctx context.Context, args map[string]any) (engine.ToolResult, error) {
		input, err := decodeHost[host.FileLogsInput](args)
		if err != nil {
			return engine.ToolResult{}, err
		}
		input.ConnectionInput = connection
		return hostOutput(host.FileLogs(ctx, input))
	})
	add("host_health", func(ctx context.Context, _ map[string]any) (engine.ToolResult, error) {
		return hostOutput(host.Health(ctx, connection))
	})
	return nil
}
func decodeHost[T any](args map[string]any) (T, error) {
	var value T
	raw, err := json.Marshal(args)
	if err != nil {
		return value, fmt.Errorf("encode Host tool arguments: %w", err)
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return value, fmt.Errorf("decode Host tool arguments: %w", err)
	}
	return value, nil
}
func hostOutput[T any](value T, err error) (engine.ToolResult, error) {
	if err != nil {
		return engine.ToolResult{}, err
	}
	return engine.ToolResult{Output: value, Untrusted: true}, nil
}
func (s *Service) hostConnection(ctx context.Context, item engine.ContextResource) (host.ConnectionInput, error) {
	input := host.ConnectionInput{}
	setHostInput(&input, item.Config)
	secret, configured, err := s.resourceSecret(ctx, item.ID)
	if err != nil {
		return host.ConnectionInput{}, connectorError(CategoryConfiguration, "read Host credential", false, err)
	}
	if !configured {
		return input, nil
	}
	var values map[string]any
	if json.Unmarshal(secret, &values) == nil {
		setHostInputIfEmpty(&input, values)
	}
	return input, nil
}
