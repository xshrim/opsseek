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
			Environment []string
			EnvFile     []string `yaml:"env_file"`
			Ports       []string
		}
	}
	if err := yaml.Unmarshal(data, &compose); err != nil {
		t.Fatal(err)
	}
	for name, role := range map[string]string{"server": "server", "worker": "worker", "scheduler": "scheduler", "app": "server,scheduler,worker"} {
		svc := compose.Services[name]
		if environmentValue(svc.Environment, "OPSK_SERVICE_ROLES") != role {
			t.Errorf("%s roles incorrect", name)
		}
		if len(svc.EnvFile) != 0 {
			t.Errorf("%s must not use env_file", name)
		}
		if environmentValue(svc.Environment, "OPSK_DB_HOST") != "${OPSK_DB_HOST:-postgres:5432}" {
			t.Errorf("%s must use the Compose database topology default", name)
		}
		if environmentValue(svc.Environment, "OPSK_LISTEN_PORT") != "${OPSK_LISTEN_PORT:-8080}" {
			t.Errorf("%s must use the configured listen port", name)
		}
		if environmentValue(svc.Environment, "OPSK_ENVIRONMENT") != "${OPSK_ENVIRONMENT:-development}" {
			t.Errorf("%s must use the configured environment", name)
		}
		expected := map[string]struct{}{
			"OPSK_SERVICE_ROLES": {}, "OPSK_ENVIRONMENT": {}, "OPSK_DB_HOST": {}, "OPSK_DB_NAME": {}, "OPSK_DB_USER": {}, "OPSK_DB_PASSWORD": {},
			"OPSK_BASE_PATH": {}, "OPSK_LOG_FORMAT": {}, "OPSK_OTEL_ENDPOINT": {},
		}
		expected["OPSK_LISTEN_PORT"] = struct{}{}
		if name == "scheduler" || name == "app" {
			for key, defaultValue := range map[string]string{"MODE": "off", "HOUR_UTC": "19", "BATCH": "500", "DEBUG_DAYS": "7", "CREDENTIAL_DAYS": "30", "JOB_DAYS": "30"} {
				key = "OPSK_HISTORY_" + key
				expected[key] = struct{}{}
				if environmentValue(svc.Environment, key) != "${"+key+":-"+defaultValue+"}" {
					t.Errorf("%s has unexpected default for %s", name, key)
				}
			}
		}
		for key := range environmentKeys(svc.Environment) {
			if _, ok := expected[key]; !ok {
				t.Errorf("%s declares unexpected environment variable %s", name, key)
			}
		}
		for key := range expected {
			if !hasEnvironment(svc.Environment, key) {
				t.Errorf("%s must declare environment variable %s", name, key)
			}
		}
		if (name == "server" || name == "app") && (len(svc.Ports) != 1 || svc.Ports[0] != "${OPSK_LISTEN_PORT:-8080}:${OPSK_LISTEN_PORT:-8080}") {
			t.Errorf("%s must publish the configured listen port", name)
		}
		if name != "server" && name != "app" && len(svc.Ports) != 0 {
			t.Errorf("%s must not publish a host port", name)
		}
	}
	if _, exists := compose.Services["nats"]; exists {
		t.Error("Compose must not provide an embedded NATS service")
	}
}

func hasEnvironment(entries []string, key string) bool {
	for _, entry := range entries {
		if strings.SplitN(entry, "=", 2)[0] == key {
			return true
		}
	}
	return false
}

func environmentKeys(entries []string) map[string]struct{} {
	keys := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		keys[strings.SplitN(entry, "=", 2)[0]] = struct{}{}
	}
	return keys
}

func environmentValue(entries []string, key string) string {
	for _, entry := range entries {
		parts := strings.SplitN(entry, "=", 2)
		if parts[0] == key && len(parts) == 2 {
			return parts[1]
		}
	}
	return ""
}
