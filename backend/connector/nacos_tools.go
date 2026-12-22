package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"opsseek/backend/engine"
	nt "opsseek/backend/tool/nacos"
	"strings"
)

func (s *Service) resolveNacosTools(ctx context.Context, item engine.ContextResource, add engineToolAdder) error {
	if strings.EqualFold(strings.TrimSpace(item.Form), "agent") {
		return fmt.Errorf("Nacos agent resources must use the MCP provider")
	}
	connection, err := s.nacosConnection(ctx, item)
	if err != nil {
		return err
	}
	register := func(name string, fn func(context.Context, map[string]any) (any, error)) {
		add(name, func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
			out, e := fn(runCtx, args)
			if e != nil {
				return engine.ToolResult{}, fmt.Errorf("%s: %w", name, e)
			}
			return engine.ToolResult{Output: out, Untrusted: true}, nil
		})
	}
	for _, tool := range nt.ListTools() {
		switch tool.Name {
		case "nacos_health":
			register(tool.Name, func(c context.Context, _ map[string]any) (any, error) {
				return nt.Health(c, connection)
			})
		case "nacos_server_state":
			register(tool.Name, func(c context.Context, _ map[string]any) (any, error) {
				return nt.Health(c, connection)
			})
		case "nacos_namespaces":
			register(tool.Name, func(c context.Context, _ map[string]any) (any, error) {
				return nt.Namespaces(c, connection)
			})
		case "nacos_services":
			register(tool.Name, func(c context.Context, a map[string]any) (any, error) {
				var i nt.ServicesInput
				return decodeNacos(c, a, &i, func() (nt.JSONOutput, error) {
					return nt.Services(c, connection, i)
				})
			})
		case "nacos_service_instances":
			register(tool.Name, func(c context.Context, a map[string]any) (any, error) {
				var i nt.ServiceInstancesInput
				return decodeNacos(c, a, &i, func() (nt.JSONOutput, error) {
					return nt.ServiceInstances(c, connection, i)
				})
			})
		case "nacos_configs":
			register(tool.Name, func(c context.Context, a map[string]any) (any, error) {
				var i nt.ConfigsInput
				return decodeNacos(c, a, &i, func() (nt.JSONOutput, error) {
					return nt.Configs(c, connection, i)
				})
			})
		case "nacos_config_detail":
			register(tool.Name, func(c context.Context, a map[string]any) (any, error) {
				var i nt.ConfigDetailInput
				return decodeNacos(c, a, &i, func() (nt.JSONOutput, error) {
					return nt.ConfigDetail(c, connection, i)
				})
			})
		}
	}
	return nil
}
func decodeNacos[T any](ctx context.Context, a map[string]any, out *T, fn func() (nt.JSONOutput, error)) (any, error) {
	b, e := json.Marshal(a)
	if e != nil {
		return nil, e
	}
	if e = json.Unmarshal(b, out); e != nil {
		return nil, e
	}
	return fn()
}
func (s *Service) nacosConnection(ctx context.Context, item engine.ContextResource) (nt.ConnectionInput, error) {
	in := nt.ConnectionInput{Host: stringValue(item.Config, "host"), Port: intValue(item.Config, "port"), Scheme: stringValue(item.Config, "scheme"), ContextPath: stringValue(item.Config, "context_path"), TimeoutSeconds: intValue(item.Config, "timeout_seconds")}
	secret, configured, e := s.resourceSecret(ctx, item.ID)
	if e != nil {
		return in, e
	}
	if !configured {
		return in, nil
	}
	var values map[string]any
	if e = json.Unmarshal(secret, &values); e != nil {
		return in, fmt.Errorf("decode Nacos credential: %w", e)
	}
	for _, k := range []string{"username", "password", "access_token"} {
		if v := stringValue(values, k); v != "" {
			switch k {
			case "username":
				in.Username = v
			case "password":
				in.Password = v
			case "access_token":
				in.AccessToken = v
			}
		}
	}
	if in.Host == "" {
		in.Host = stringValue(values, "host")
	}
	if in.Port == 0 {
		in.Port = intValue(values, "port")
	}
	return in, nil
}
