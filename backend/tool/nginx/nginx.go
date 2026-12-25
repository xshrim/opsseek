// Package nginx owns the Nginx tool contract for both SSH and local MCP.
package nginx

import (
	"context"
	"errors"
	"opsseek/backend/tool/host"
)

const (
	Health     = "nginx_health"
	Config     = "nginx_config"
	Logs       = "nginx_logs"
	StubStatus = "nginx_stub_status"
)

func Execute(ctx context.Context, service host.WebServer, ssh *host.ConnectionInput, name string, query host.WebQuery) (map[string]any, error) {
	switch name {
	case Health:
		return service.Read(ctx, ssh, "health", host.WebQuery{})
	case Config:
		return service.Read(ctx, ssh, "config", host.WebQuery{})
	case Logs:
		return service.Read(ctx, ssh, "logs", query)
	case StubStatus:
		return service.Read(ctx, ssh, "stub_status", host.WebQuery{})
	default:
		return nil, errors.New("unknown Nginx tool")
	}
}
