package resource

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
)

// Credentials belong to a particular connection, never to an arbitrary
// destination supplied in a draft.
func SameConnection(item Resource, config map[string]any, agentRef *string) bool {
	if !reflect.DeepEqual(item.AgentRef, agentRef) {
		return false
	}
	if item.Kind == "Repository" && item.Form == "Git" {
		return reflect.DeepEqual(item.Config["url"], config["url"])
	}
	if item.Kind == "KnowledgeBase" {
		return reflect.DeepEqual(item.Config["base_url"], config["base_url"]) && reflect.DeepEqual(item.Config["source_type"], config["source_type"])
	}
	for _, key := range []string{
		"hosts", "host", "port", "url", "base_url", "monitoring_url", "endpoint", "server",
		"brokers", "namesrv_addrs", "broker_addr", "connection_mode", "auth_method", "username",
		"tls_server_name", "daemon_type", "namespace", "provider",
		"database", "mode", "service_name", "sid",
	} {
		a, _ := json.Marshal(item.Config[key])
		b, _ := json.Marshal(config[key])
		if string(a) != string(b) {
			return false
		}
	}
	return true
}

type SecretReader interface {
	RevealSecret(context.Context, string) ([]byte, error)
}

func ConnectionSecret(ctx context.Context, reader SecretReader, item Resource, config map[string]any, agentRef *string, changes map[string]any) (map[string]any, error) {
	fields := map[string]any{}
	if item.CredentialConfigured && SameConnection(item, config, agentRef) {
		if reader == nil {
			return nil, invalid("connection credential reader unavailable")
		}
		raw, err := reader.RevealSecret(ctx, item.ID)
		if err != nil {
			return nil, err
		}
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return nil, invalid("invalid connection credential")
		}
	}
	for key, value := range changes {
		if value == nil {
			delete(fields, key)
			continue
		}
		if value != "" {
			fields[key] = value
		}
	}
	if item.Kind == "MinIO" {
		delete(fields, "tls_insecure")
	}
	for _, pair := range [][2]string{{"tls_cert", "tls_key"}, {"client_cert", "client_key"}} {
		present := func(k string) bool { v, _ := fields[k].(string); return strings.TrimSpace(v) != "" }
		if present(pair[0]) != present(pair[1]) {
			return nil, invalid("client certificate and private key must be provided together")
		}
	}
	return fields, nil
}

func (s *Service) mergeConnectionPatch(ctx context.Context, item Resource, config map[string]any, agentRef *string, input *UpdateInput) error {
	if input.ClearCredential || (!supportsAccessMode(item.Kind) && item.Kind != "Artifact" && !(item.Kind == "Repository" && item.Form == "Git")) {
		return nil
	}
	if input.Credential == nil || input.Credential.Secret == nil {
		if item.CredentialConfigured && !SameConnection(item, config, agentRef) {
			return invalid("connection target changed, re-enter credentials or explicitly remove them")
		}
		return nil
	}
	var changes map[string]any
	if json.Unmarshal([]byte(*input.Credential.Secret), &changes) != nil || changes == nil {
		return invalid("invalid connection credential")
	}
	fields, err := ConnectionSecret(ctx, s, item, config, agentRef, changes)
	if err != nil {
		return err
	}
	if len(fields) == 0 {
		input.ClearCredential = true
		input.Credential = nil
		return nil
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	value := string(encoded)
	input.Credential.Secret = &value
	return nil
}
