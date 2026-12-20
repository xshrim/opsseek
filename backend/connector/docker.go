package connector

import (
	"context"
	"encoding/json"
	"strings"

	"opsseek/backend/mcpserver/docker/client"
)

type DockerDraftInput struct {
	DaemonType       string `json:"daemon_type"`
	DockerHost       string `json:"host"`
	Namespace        string `json:"namespace"`
	TimeoutSeconds   any    `json:"timeout"`
	DockerCA         string `json:"tls_ca"`
	DockerCert       string `json:"tls_cert"`
	DockerKey        string `json:"tls_key"`
	DockerSkipVerify bool   `json:"skip_tls_verify"`
}

func TestDockerDraft(ctx context.Context, input DockerDraftInput) error {
	ctx, cancel := context.WithTimeout(ctx, client.TimeoutSeconds(input.TimeoutSeconds))
	defer cancel()
	return client.PingDraft(ctx, client.ConnectionInput{
		DaemonType: input.DaemonType, Namespace: input.Namespace,
		DockerHost: input.DockerHost, DockerCA: input.DockerCA, DockerCert: input.DockerCert,
		DockerKey: input.DockerKey, DockerSkipVerify: input.DockerSkipVerify,
	})
}

type dockerAdapter struct {
	connection client.ConnectionInput
}

func newDockerAdapter(target Target) Adapter {
	connection := client.ConnectionInput{}
	setDockerConnectionFromMap(&connection, target.Resource.Config)
	var credentialValues map[string]any
	if json.Unmarshal(target.Secret, &credentialValues) == nil {
		setDockerConnectionFromMapIfEmpty(&connection, credentialValues)
	}
	return dockerAdapter{connection: connection}
}

func (dockerAdapter) Kind() string { return "Docker" }

func (adapter dockerAdapter) Capabilities() []Capability {
	if strings.EqualFold(adapter.connection.DaemonType, "containerd") {
		return []Capability{CapabilityDockerInfo, CapabilityDockerImages, CapabilityDockerContainers, CapabilityDockerInspect}
	}
	return []Capability{CapabilityDockerInfo, CapabilityDockerImages, CapabilityDockerContainers, CapabilityDockerLogs, CapabilityDockerInspect, CapabilityDockerStats}
}

func (adapter dockerAdapter) Test(ctx context.Context) error {
	return client.Ping(ctx, adapter.connection)
}
