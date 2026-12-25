package mcp

import (
	"context"
	"encoding/json"
	"opsseek/backend/engine"
	"opsseek/backend/resource"
	"opsseek/backend/tool/host"
	"opsseek/backend/tool/nginx"
	"opsseek/backend/tool/tonghttpserver"
	"opsseek/backend/toolcatalog"
)

func (s *Service) checkProxy(ctx context.Context, kind string, ref *string, config map[string]any) error {
	nodes, err := resource.ProxyNodes(config, ref)
	if err != nil {
		return err
	}
	return host.CheckReplicas(ctx, nodes, func(c context.Context, id string) error { return s.testAgentHealth(c, kind, id, map[string]any{}) })
}

func (s *Service) proxyTools(item engine.ContextResource) ([]engine.Tool, []engine.ContextFact, error) {
	nodes, err := resource.ProxyNodes(item.Config, item.AgentRef)
	if err != nil {
		return nil, nil, err
	}
	var tools []engine.Tool
	for _, tool := range toolcatalog.ListObject(item.Kind) {
		contract := tool
		tools = append(tools, engine.ToolFunc{Def: engine.ToolDefinition{Name: contract.Name, Description: contract.Description, ShortDescription: contract.ShortDescription, Source: "mcp", ResourceID: item.ID, InputSchema: contract.InputSchema, ReadOnly: contract.ReadOnly},
			Fn: func(ctx context.Context, args map[string]any) (engine.ToolResult, error) {
				var q struct {
					Replica int `json:"replica"`
					host.WebQuery
				}
				raw, err := json.Marshal(args)
				if err != nil {
					return engine.ToolResult{}, err
				}
				if err = json.Unmarshal(raw, &q); err != nil {
					return engine.ToolResult{}, err
				}
				params := map[string]any{}
				if contract.Name == nginx.Logs || contract.Name == tonghttpserver.Logs {
					if q.Log != "" {
						params["log"] = q.Log
					}
					if q.Lines != 0 {
						params["lines"] = q.Lines
					}
				}
				out, err := host.ReadReplicas(ctx, nodes, q.Replica, func(c context.Context, id string) (any, error) { return s.Call(c, id, contract.Name, params) })
				return engine.ToolResult{Output: out, Untrusted: true}, err
			}})
	}
	return tools, []engine.ContextFact{{ResourceID: item.ID, Kind: item.Kind, Summary: map[string]any{"replicas": len(nodes)}}}, nil
}
