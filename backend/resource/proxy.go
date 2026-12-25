package resource

import (
	"context"
	"encoding/json"
	"opsseek/backend/tool/host"
	"strings"
)

func IsProxy(kind string) bool { return kind == "Nginx" || kind == "TongHttpServer" }

// proxyConfigForMode removes configuration owned by the other access mode.
// Resource updates use JSON merge patch semantics, so an explicit cleanup is
// required when a proxy switches between SSH Direct and MCP Agent access.
func proxyConfigForMode(config map[string]any, accessMode string) map[string]any {
	if accessMode == AccessModeAgent {
		result := map[string]any{}
		if replicas, ok := config["replica_refs"]; ok {
			result["replica_refs"] = replicas
		}
		return result
	}
	result := make(map[string]any, len(config))
	for key, value := range config {
		if key != "replica_refs" {
			result[key] = value
		}
	}
	return result
}

func ProxyNodes(config map[string]any, agentRef *string) ([]string, error) {
	key := "hosts"
	if agentRef != nil {
		key = "replica_refs"
	}
	var nodes []string
	if raw, ok := config[key]; ok {
		encoded, err := json.Marshal(raw)
		if err != nil || json.Unmarshal(encoded, &nodes) != nil {
			return nil, invalid("invalid proxy nodes")
		}
	}
	if agentRef != nil {
		nodes = append([]string{*agentRef}, nodes...)
	}
	if len(nodes) < 1 || len(nodes) > 16 {
		return nil, invalid("proxy requires between 1 and 16 nodes")
	}
	seen := map[string]bool{}
	for _, node := range nodes {
		if node == "" || strings.TrimSpace(node) != node || seen[node] || strings.ContainsAny(node, "/ \t\n\r@") || strings.EqualFold(node, "local") {
			return nil, invalid("invalid or duplicate proxy node")
		}
		seen[node] = true
	}
	return nodes, nil
}

func (s *Service) validateProxy(ctx context.Context, kind string, config map[string]any, agentRef *string) error {
	if !IsProxy(kind) {
		return nil
	}
	nodes, err := ProxyNodes(config, agentRef)
	if err != nil {
		return err
	}
	if agentRef != nil {
		for key := range config {
			if key != "replica_refs" {
				return invalid("Agent proxy settings belong on the MCP server")
			}
		}
		for _, id := range nodes[1:] {
			if _, _, err := s.normalizeAccess(ctx, "", kind, "Agent", &id); err != nil {
				return err
			}
		}
		return nil
	}
	if _, ok := config["replica_refs"]; ok {
		return invalid("Direct proxies require SSH hosts")
	}
	if config["username"] == nil || config["auth_method"] == nil {
		return invalid("SSH authentication required")
	}
	raw, _ := json.Marshal(config)
	var service host.WebServer
	if json.Unmarshal(raw, &service) != nil || service.Validate() != nil {
		return invalid("invalid service, config path, log path or stub_status address")
	}
	return nil
}
