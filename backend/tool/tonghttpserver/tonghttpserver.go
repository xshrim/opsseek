// Package tonghttpserver owns the TongHttpServer tool contract for both SSH and local MCP.
package tonghttpserver

import (
	"context"
	"errors"
	"opsseek/backend/tool/host"
)

const (
	Health     = "tonghttpserver_health"
	Config     = "tonghttpserver_config"
	Logs       = "tonghttpserver_logs"
	StubStatus = "tonghttpserver_stub_status"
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
		return nil, errors.New("unknown TongHttpServer tool")
	}
}
