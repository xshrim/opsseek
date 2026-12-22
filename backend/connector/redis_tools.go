package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"opsseek/backend/engine"
	rt "opsseek/backend/tool/redis"
	"strings"
)

func (s *Service) resolveRedisTools(ctx context.Context, item engine.ContextResource, add engineToolAdder) error {
	if strings.EqualFold(strings.TrimSpace(item.Form), "agent") {
		return fmt.Errorf("Redis agent resources must use the MCP provider")
	}
	connection, err := s.redisConnection(ctx, item)
	if err != nil {
		return err
	}
	register := func(name string, fn func(context.Context, rt.ConnectionInput) (any, error)) {
		add(name, func(runCtx context.Context, _ map[string]any) (engine.ToolResult, error) {
			out, e := fn(runCtx, connection)
			if e != nil {
				return engine.ToolResult{}, redisToolError(name, e)
			}
			return engine.ToolResult{Output: out, Untrusted: true}, nil
		})
	}
	for _, tool := range rt.ListTools() {
		switch tool.Name {
		case "redis_health":
			register(tool.Name, func(c context.Context, i rt.ConnectionInput) (any, error) {
				return rt.Health(c, i)
			})
		case "redis_memory":
			register(tool.Name, func(c context.Context, i rt.ConnectionInput) (any, error) {
				return rt.Memory(c, i)
			})
		case "redis_clients":
			register(tool.Name, func(c context.Context, i rt.ConnectionInput) (any, error) {
				return rt.Clients(c, i)
			})
		case "redis_replication":
			register(tool.Name, func(c context.Context, i rt.ConnectionInput) (any, error) {
				return rt.Replication(c, i)
			})
		case "redis_slowlog":
			register(tool.Name, func(c context.Context, i rt.ConnectionInput) (any, error) {
				return rt.Slowlog(c, i)
			})
		case "redis_database_info":
			register(tool.Name, func(c context.Context, i rt.ConnectionInput) (any, error) {
				return rt.DatabaseInfo(c, i)
			})
		case "redis_query":
			add(tool.Name, func(c context.Context, args map[string]any) (engine.ToolResult, error) {
				var input rt.QueryInput
				raw, err := json.Marshal(args)
				if err != nil {
					return engine.ToolResult{}, err
				}
				if err := json.Unmarshal(raw, &input); err != nil {
					return engine.ToolResult{}, err
				}
				out, err := rt.Query(c, connection, input)
				if err != nil {
					return engine.ToolResult{}, redisToolError(tool.Name, err)
				}
				return engine.ToolResult{Output: out, Untrusted: true}, nil
			})
		}
	}
	return nil
}
func redisToolError(name string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", name, err)
}
func (s *Service) redisConnection(ctx context.Context, item engine.ContextResource) (rt.ConnectionInput, error) {
	in := rt.ConnectionInput{Host: stringValue(item.Config, "host"), Port: intValue(item.Config, "port"), Database: intValue(item.Config, "database"), TimeoutSeconds: intValue(item.Config, "timeout_seconds")}
	secret, configured, e := s.resourceSecret(ctx, item.ID)
	if e != nil {
		return in, e
	}
	if !configured {
		return in, nil
	}
	var values map[string]any
	if e := json.Unmarshal(secret, &values); e != nil {
		return in, fmt.Errorf("decode Redis credential: %w", e)
	}
	in.Username = stringValue(values, "username")
	in.Password = stringValue(values, "password")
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
