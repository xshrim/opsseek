package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"opsseek/backend/engine"
	"opsseek/backend/mcpserver/docker/client"
	dockertool "opsseek/backend/tool/docker"
	"strings"
)

func (s *Service) resolveDockerTools(ctx context.Context, item engine.ContextResource, add engineToolAdder) error {
	if strings.EqualFold(strings.TrimSpace(item.Form), "agent") {
		return fmt.Errorf("Docker agent resources must use the MCP provider")
	}
	connection, err := s.dockerConnection(ctx, item)
	if err != nil {
		return err
	}
	containerdMode := strings.EqualFold(connection.DaemonType, "containerd")
	add("docker_health", func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
		input, err := decodeDockerInput[dockertool.DockerInfoInput](args)
		if err != nil {
			return engine.ToolResult{}, err
		}
		input.ConnectionInput = connection
		return dockerOutput(dockertool.Health(runCtx, input))
	})
	add("docker_info", func(runCtx context.Context, args map[ // resolveDockerTools binds the protocol-neutral Docker implementation to one
	// logical Direct resource. Connection fields are adapter-owned and overwrite
	// any same-named values supplied by the model.
	// Docker credentials may be supplied as a JSON object. Config values win,
	// so a credential cannot silently redirect an explicitly configured resource.
	string]any) (engine.ToolResult, error) {
		input, err := decodeDockerInput[dockertool.DockerInfoInput](args)
		if err != nil {
			return engine.ToolResult{}, err
		}
		input.ConnectionInput = connection
		return dockerOutput(dockertool.Info(runCtx, input))
	})
	add("docker_images", func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
		input, err := decodeDockerInput[dockertool.ListImagesInput](args)
		if err != nil {
			return engine.ToolResult{}, err
		}
		input.ConnectionInput = connection
		return dockerOutput(dockertool.Images(runCtx, input))
	})
	add("docker_containers", func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
		input, err := decodeDockerInput[dockertool.ListContainersInput](args)
		if err != nil {
			return engine.ToolResult{}, err
		}
		input.ConnectionInput = connection
		return dockerOutput(dockertool.Containers(runCtx, input))
	})
	if !containerdMode {
		add("docker_container_logs", func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
			input, err := decodeDockerInput[dockertool.ContainerLogsInput](args)
			if err != nil {
				return engine.ToolResult{}, err
			}
			input.ConnectionInput = connection
			return dockerOutput(dockertool.ContainerLogs(runCtx, input))
		})
	}
	if !containerdMode {
		add("docker_container_file", func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
			input, err := decodeDockerInput[dockertool.ContainerFileInput](args)
			if err != nil {
				return engine.ToolResult{}, err
			}
			input.ConnectionInput = connection
			return dockerOutput(dockertool.ContainerFile(runCtx, input))
		})
	}
	add("docker_container_inspect", func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
		input, err := decodeDockerInput[dockertool.ContainerInspectInput](args)
		if err != nil {
			return engine.ToolResult{}, err
		}
		input.ConnectionInput = connection
		return dockerOutput(dockertool.ContainerInspect(runCtx, input))
	})
	if !containerdMode {
		add("docker_container_listeners", func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
			input, err := decodeDockerInput[dockertool.ContainerListenersInput](args)
			if err != nil {
				return engine.ToolResult{}, err
			}
			input.ConnectionInput = connection
			return dockerOutput(dockertool.ContainerListeners(runCtx, input))
		})
	}
	if !containerdMode {
		add("docker_container_stats", func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
			input, err := decodeDockerInput[dockertool.ContainerStatsInput](args)
			if err != nil {
				return engine.ToolResult{}, err
			}
			input.ConnectionInput = connection
			return dockerOutput(dockertool.ContainerStats(runCtx, input))
		})
	}
	return nil
}
func decodeDockerInput[T any](args map[string]any) (T, error) {
	var input T
	encoded, err := json.Marshal(args)
	if err != nil {
		return input, fmt.Errorf("encode Docker tool arguments: %w", err)
	}
	if err := json.Unmarshal(encoded, &input); err != nil {
		return input, fmt.Errorf("decode Docker tool arguments: %w", err)
	}
	return input, nil
}
func dockerOutput[T any](value T, err error) (engine.ToolResult, error) {
	if err != nil {
		return engine.ToolResult{}, err
	}
	return engine.ToolResult{Output: value, Untrusted: true}, nil
}
func (s *Service) dockerConnection(ctx context.Context, item engine.ContextResource) (client.ConnectionInput, error) {
	connection := client.ConnectionInput{}
	setDockerConnectionFromMap(&connection, item.Config)
	secret, configured, err := s.resourceSecret(ctx, item.ID)
	if err != nil {
		return client.ConnectionInput{}, connectorError(CategoryConfiguration, "read Docker credential", false, err)
	}
	if !configured {
		return connection, nil
	}
	var credentialValues map[string]any
	if json.Unmarshal(secret, &credentialValues) == nil {
		setDockerConnectionFromMapIfEmpty(&connection, credentialValues)
	}
	return connection, nil
}
func setDockerConnectionFromMap(connection *client.ConnectionInput, values map[string]any) {
	if connection == nil {
		return
	}
	connection.DaemonType = stringValue(values, "daemon_type")
	connection.Namespace = stringValue(values, "namespace")
	connection.DockerHost = stringValue(values, "host")
	connection.TimeoutSeconds = values["timeout"]
	connection.DockerCA = stringValue(values, "tls_ca")
	connection.DockerCert = stringValue(values, "tls_cert")
	connection.DockerKey = stringValue(values, "tls_key")
	connection.DockerSkipVerify = boolValue(values, "skip_tls_verify")
}
func setDockerConnectionFromMapIfEmpty(connection *client.ConnectionInput, values map[string]any) {
	if connection == nil {
		return
	}
	if connection.DaemonType == "" {
		connection.DaemonType = stringValue(values, "daemon_type")
	}
	if connection.Namespace == "" {
		connection.Namespace = stringValue(values, "namespace")
	}
	if connection.DockerHost == "" {
		connection.DockerHost = stringValue(values, "host")
	}
	if client.TimeoutSeconds(connection.TimeoutSeconds) <= 0 {
		connection.TimeoutSeconds = values["timeout"]
	}
	if connection.DockerCA == "" {
		connection.DockerCA = stringValue(values, "tls_ca")
	}
	if connection.DockerCert == "" {
		connection.DockerCert = stringValue(values, "tls_cert")
	}
	if connection.DockerKey == "" {
		connection.DockerKey = stringValue(values, "tls_key")
	}
	if !connection.DockerSkipVerify {
		connection.DockerSkipVerify = boolValue(values, "skip_tls_verify")
	}
}
func stringValue(values map[string]any, key string) string {
	value, _ := values[key].(string)
	return strings.TrimSpace(value)
}
func boolValue(values map[string]any, key string) bool {
	value, _ := values[key].(bool)
	return value
}
