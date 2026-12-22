package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"opsseek/backend/engine"
	tt "opsseek/backend/tool/tongrds"
	"strings"
)

func (s *Service) resolveTongRDSTools(ctx context.Context, item engine.ContextResource, add engineToolAdder) error {
	if strings.EqualFold(strings.TrimSpace(item.Form), "agent") {
		return fmt.Errorf("TongRDS agent resources must use the MCP provider")
	}
	connection, err := s.tongRDSConnection(ctx, item)
	if err != nil {
		return err
	}
	register := func(name string, fn func(context.Context, tt.ConnectionInput) (any, error)) {
		add(name, func(runCtx context.Context, _ map[string]any) (engine.ToolResult, error) {
			out, err := fn(runCtx, connection)
			if err != nil {
				return engine.ToolResult{}, tongRDSToolError(name, err)
			}
			return engine.ToolResult{Output: out, Untrusted: true}, nil
		})
	}
	for _, tool := range tt.ListTools() {
		switch tool.Name {
		case "tongrds_health":
			register(tool.Name, func(c context.Context, i tt.ConnectionInput) (any, error) {
				return tt.Health(c, i)
			})
		case "tongrds_memory":
			register(tool.Name, func(c context.Context, i tt.ConnectionInput) (any, error) {
				return tt.Memory(c, i)
			})
		case "tongrds_clients":
			register(tool.Name, func(c context.Context, i tt.ConnectionInput) (any, error) {
				return tt.Clients(c, i)
			})
		case "tongrds_replication":
			register(tool.Name, func(c context.Context, i tt.ConnectionInput) (any, error) {
				return tt.Replication(c, i)
			})
		case "tongrds_slowlog":
			register(tool.Name, func(c context.Context, i tt.ConnectionInput) (any, error) {
				return tt.Slowlog(c, i)
			})
		case "tongrds_database_info":
			register(tool.Name, func(c context.Context, i tt.ConnectionInput) (any, error) {
				return tt.DatabaseInfo(c, i)
			})
		case "tongrds_query":
			add(tool.Name, func(c context.Context, args map[string]any) (engine.ToolResult, error) {
				var input tt.QueryInput
				raw, err := json.Marshal(args)
				if err != nil {
					return engine.ToolResult{}, err
				}
				if err := json.Unmarshal(raw, &input); err != nil {
					return engine.ToolResult{}, err
				}
				out, err := tt.Query(c, connection, input)
				if err != nil {
					return engine.ToolResult{}, tongRDSToolError(tool.Name, err)
				}
				return engine.ToolResult{Output: out, Untrusted: true}, nil
			})
		}
	}
	return nil
}
func tongRDSToolError(name string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", name, err)
}
func (s *Service) tongRDSConnection(ctx context.Context, item engine.ContextResource) (tt.ConnectionInput, error) {
	in := tt.ConnectionInput{Host: stringValue(item.Config, "host"), Port: intValue(item.Config, "port"), Database: intValue(item.Config, "database"), TimeoutSeconds: intValue(item.Config, "timeout_seconds")}
	secret, configured, err := s.resourceSecret(ctx, item.ID)
	if err != nil || !configured {
		return in, err
	}
	var values map[string]any
	if err := json.Unmarshal(secret, &values); err != nil {
		return in, fmt.Errorf("decode TongRDS credential: %w", err)
	}
	in.Username, in.Password = stringValue(values, "username"), stringValue(values, "password")
	if in.Host == "" {
		in.Host = stringValue(values, "host")
	}
	if in.Port == 0 {
		in.Port = intValue(values, "port")
	}
	if in.Database == 0 {
		in.Database = intValue(values, "database")
	}
	if in.TimeoutSeconds == 0 {
		in.TimeoutSeconds = intValue(values, "timeout_seconds")
	}
	return in, nil
}
