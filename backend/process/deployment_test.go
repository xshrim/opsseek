package process

import (
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestComposeRolesAndSharedEnvironment(t *testing.T) {
	data, err := os.ReadFile("../../deploy/compose/docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	var compose struct {
		Services map[string]struct {
			Environment map[string]string
			Ports       []string
		}
	}
	if err := yaml.Unmarshal(data, &compose); err != nil {
		t.Fatal(err)
	}
	for name, role := range map[string]string{"server": "server", "worker": "worker", "scheduler": "scheduler", "app": "server,scheduler,worker"} {
		svc := compose.Services[name]
		if svc.Environment["OPSK_SERVICE_ROLES"] != role || svc.Environment["OPSK_LISTEN_PORT"] != "8080" {
			t.Errorf("%s roles or internal port incorrect", name)
		}
		for _, key := range []string{"OPSK_INSPECTION_SCHEDULE_INTERVAL", "OPSK_INSPECTION_WORKER_POLL_INTERVAL", "OPSK_INSPECTION_LEASE_DURATION", "OPSK_NOTIFICATION_QUEUE_POLL_INTERVAL", "OPSK_SHUTDOWN_TIMEOUT"} {
			if !strings.Contains(svc.Environment[key], "${"+key) {
				t.Errorf("%s does not forward %s", name, key)
			}
		}
		if name == "scheduler" {
			if _, exists := svc.Environment["OPSK_CREDENTIAL_KEY"]; exists {
				t.Error("scheduler must not receive resource credential key")
			}
			continue
		}
		for _, key := range []string{"OPSK_CREDENTIAL_KEY", "OPSK_STORAGE_BACKEND", "OPSK_STORAGE_S3_ENDPOINT", "OPSK_STORAGE_S3_SECRET_KEY", "OPSK_MCP_ENHANCED_SECURITY"} {
			if !strings.Contains(svc.Environment[key], "${"+key) || svc.Environment[key] != compose.Services["app"].Environment[key] {
				t.Errorf("%s does not share %s configuration", name, key)
			}
		}
		if name != "worker" && (len(svc.Ports) != 1 || svc.Ports[0] != "${OPSK_LISTEN_PORT:-8080}:8080") {
			t.Errorf("%s must publish the configurable host port to fixed internal port", name)
		}
	}
}
