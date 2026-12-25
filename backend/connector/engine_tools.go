package connector

import (
	"context"
	"fmt"
	"opsseek/backend/engine"
	"opsseek/backend/toolcatalog"
	"strings"
	"time"
)

// EngineProvider exposes connector tools without resolving credentials until
// the resource is selected for an execution.
func (s *Service) EngineProvider() engine.ContextProvider {
	return connectorContextProvider{service: s}
}

type connectorContextProvider struct{ service *Service }

func (connectorContextProvider) Kinds() []string {
	return []string{"Artifact", "Nginx", "TongHttpServer", "Host", "Docker", "Kubernetes", "Nacos", "Repository", "Prometheus", "Loki", "Tempo", "Jaeger", "Skywalking", "Alertmanager", "PostgreSQL", "MySQL", "Oracle", "OceanBase", "Redis", "TongRDS", "MongoDB", "Kafka", "RocketMQ", "RabbitMQ", "NATS", "Elasticsearch", "MinIO"}
}

type engineToolAdder func(string, func(context.Context, map[string]any) (engine.ToolResult, error))

func (connectorContextProvider) AccessModes() []string {
	return []string{"generic", "docker", "helm", "direct", "git", "bundle", "virtual_machine", "containerized", "cloud_native", "虚拟机", "容器化", "云原生"}
}
func (p connectorContextProvider) Resolve(ctx context.Context, resource engine.ContextResource) ([]engine.Tool, []engine.ContextFact, error) {
	if p.service == nil || p.service.resources == nil {
		return nil, nil, fmt.Errorf("connector service is unavailable")
	}
	item, err := p.service.resources.Get(ctx, resource.ID)
	if err != nil {
		return nil, nil, err
	}
	if item.Kind != resource.Kind {
		return nil, nil, fmt.Errorf("resource kind changed while resolving context")
	}
	tools := make([]engine.Tool, 0, 4)
	var cleanup func() error
	var registrationErr error
	add := engineToolAdder(func(name string, fn func(context.Context, map[string]any) (engine.ToolResult, error)) {
		if registrationErr != nil {
			return
		}
		contract, ok := toolcatalog.LookupObject(resource.Kind, name)
		if !ok {
			registrationErr = fmt.Errorf("tool %q has no registered contract for resource type %q", name, resource.Kind)
			return
		}
		schema := contract.InputSchema
		if engine.IsDatabaseKind(resource.Kind) {
			invoke := fn
			fn = func(ctx context.Context, args map[string]any) (engine.ToolResult, error) {
				args = engine.DatabaseToolArguments(resource.Kind, resource.Binding, schema, args)
				result, err := invoke(ctx, args)
				if err != nil {
					return result, fmt.Errorf("database target %v (resource diagnostic credentials; no fallback): %w", resource.Binding, err)
				}
				return result, nil
			}
		}
		tools = append(tools, engine.ToolFunc{Def: engine.ToolDefinition{Name: contract.Name, Description: contract.Description, ShortDescription: contract.ShortDescription, InputSchema: contract.InputSchema, Source: "connector", ResourceID: resource.ID, ReadOnly: contract.ReadOnly}, Fn: fn})
	})
	switch resource.Kind {
	case "Artifact":
		add("artifact_health", func(ctx context.Context, _ map[string]any) (engine.ToolResult, error) {
			return p.service.artifactHealth(ctx, resource.ID)
		})
	case "Host":
		if err := p.service.resolveHostTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "Nginx", "TongHttpServer":
		if err := p.service.resolveWebTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "Docker":
		if err := p.service.resolveDockerTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "Prometheus":
		add("prometheus_health", func(runCtx context.Context, _ map[string]any) (engine.ToolResult, error) {
			return healthResult(p.service, runCtx, resource.ID)
		})
		add("prometheus_query_metrics", func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
			query, err := parseMetricsQuery(args)
			if err != nil {
				return engine.ToolResult{}, err
			}
			return evidenceResult(p.service.QueryMetrics(runCtx, resource.ID, query))
		})
		add("prometheus_get_alerts", func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
			return evidenceResult(p.service.GetAlerts(runCtx, resource.ID, AlertsQuery{ActiveOnly: boolArg(args, "active_only", true)}))
		})
	case "Loki":
		add("loki_health", func(runCtx context.Context, _ map[string]any) (engine.ToolResult, error) {
			return healthResult(p.service, runCtx, resource.ID)
		})
		add("loki_query_logs", func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
			query, err := parseLogsQuery(args)
			if err != nil {
				return engine.ToolResult{}, err
			}
			return evidenceResult(p.service.QueryLogs(runCtx, resource.ID, query))
		})
	case "Tempo", "Jaeger", "Skywalking", "Alertmanager":
		healthTool, _ := toolcatalog.HealthToolName(resource.Kind)
		queryName := strings.ToLower(resource.Kind) + "_trace"
		if resource.Kind == "Alertmanager" {
			queryName = "alertmanager_get_alerts"
		}
		add(queryName, func(ctx context.Context, args map[string]any) (engine.ToolResult, error) {
			adapter, err := p.service.prepare(ctx, item)
			if err != nil {
				return engine.ToolResult{}, err
			}
			source, ok := adapter.(*observabilityHealthAdapter)
			if !ok {
				return engine.ToolResult{}, ErrUnsupported
			}
			out, err := source.query(ctx, stringValue(args, "trace_id"))
			return engine.ToolResult{Output: out, Untrusted: true}, err
		})
		add(healthTool, func(runCtx context.Context, _ map[string]any) (engine.ToolResult, error) {
			return healthResult(p.service, runCtx, resource.ID)
		})
	case "Kubernetes":
		if err := p.service.resolveKubernetesTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "PostgreSQL":
		if err := p.service.resolvePostgreSQLTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "Redis":
		if err := p.service.resolveRedisTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "TongRDS":
		if err := p.service.resolveTongRDSTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "MongoDB":
		if err := p.service.resolveMongoDBTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "MySQL":
		if err := p.service.resolveMySQLTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "Oracle":
		if err := p.service.resolveOracleTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "OceanBase":
		if err := p.service.resolveOceanBaseTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "RabbitMQ":
		if err := p.service.resolveRabbitMQTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "NATS":
		if err := p.service.resolveNATSTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "MinIO":
		if err := p.service.resolveMinIOTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "Nacos":
		if err := p.service.resolveNacosTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "Repository":
		if err := p.service.resolveRepositoryTools(ctx, resource, add, func(value func() error) {
			cleanup = value
		}); err != nil {
			return nil, nil, err
		}
	case "Kafka":
		if err := p.service.resolveKafkaTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "RocketMQ":
		if err := p.service.resolveRocketMQTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	case "Elasticsearch":
		if err := p.service.resolveElasticsearchTools(ctx, resource, add); err != nil {
			return nil, nil, err
		}
	}
	if registrationErr != nil {
		if cleanup != nil {
			_ = cleanup()
		}
		return nil, nil, registrationErr
	}
	if cleanup != nil {
		for i, tool := range tools {
			if item, ok := tool.(engine.ToolFunc); ok {
				item.CloseFn = cleanup
				tools[i] = item
			}
		}
	}
	facts := make([]engine.ContextFact, 0, 1)
	if engine.IsDatabaseKind(resource.Kind) {
		facts = append(facts, engine.ContextFact{ResourceID: resource.ID, Kind: resource.Kind, Summary: map[string]any{"default_database": resource.Config["database"], "default_service_name": resource.Config["service_name"], "application_target": resource.Binding, "authentication": "resource diagnostic credentials; binding username is not a login override", "statistics_scope": "tool-defined database or instance scope; not application-exclusive"}})
	}
	if resource.Kind == "Kafka" || resource.Kind == "RocketMQ" {
		var result engine.ToolResult
		var collectErr error
		switch resource.Kind {
		case "Kafka":
			result, collectErr = evidenceResult(p.service.InspectKafka(ctx, resource.ID))
		case "RocketMQ":
			result, collectErr = evidenceResult(p.service.InspectRocketMQ(ctx, resource.ID))
		}
		if collectErr != nil {
			return nil, nil, collectErr
		}
		facts = append(facts, engine.ContextFact{ResourceID: resource.ID, Kind: resource.Kind, Data: result.Output, Untrusted: true})
	}
	return tools, facts, nil
}

func evidenceResult(evidence Evidence, err error) (engine.ToolResult, error) {
	if err != nil {
		return engine.ToolResult{}, err
	}
	return engine.ToolResult{Output: evidence, Untrusted: true}, nil
}

func healthResult(service *Service, ctx context.Context, resourceID string) (engine.ToolResult, error) {
	item, adapter, err := service.adapter(ctx, resourceID)
	if err != nil {
		return engine.ToolResult{}, err
	}
	if err := service.executeForResource(ctx, item, adapter.Test); err != nil {
		return engine.ToolResult{}, err
	}
	return engine.ToolResult{Output: map[string]any{"status": "healthy"}, Untrusted: true}, nil
}
func parseMetricsQuery(args map[string]any) (MetricsQuery, error) {
	start, err := timeArg(args, "start")
	if err != nil {
		return MetricsQuery{}, err
	}
	end, err := timeArg(args, "end")
	if err != nil {
		return MetricsQuery{}, err
	}
	step := time.Duration(int64Arg(args, "step_seconds")) * time.Second
	return MetricsQuery{Query: stringArg(args, "query"), Start: start, End: end, Step: step}, nil
}
func parseLogsQuery(args map[string]any) (LogsQuery, error) {
	start, err := timeArg(args, "start")
	if err != nil {
		return LogsQuery{}, err
	}
	end, err := timeArg(args, "end")
	if err != nil {
		return LogsQuery{}, err
	}
	return LogsQuery{Query: stringArg(args, "query"), Start: start, End: end, Limit: int(int64Arg(args, "limit"))}, nil
}
func stringArg(args map[string]any, name string) string {
	value, _ := args[name].(string)
	return strings.TrimSpace(value)
}
func boolArg(args map[string]any, name string, fallback bool) bool {
	value, ok := args[name].(bool)
	if !ok {
		return fallback
	}
	return value
}
func int64Arg(args map[string]any, name string) int64 {
	switch value := args[name].(type) {
	case int:
		return int64(value)
	case int64:
		return value
	case float64:
		return int64(value)
	default:
		return 0
	}
}
func timeArg(args map[string]any, name string) (time.Time, error) {
	value := stringArg(args, name)
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s must be RFC3339: %w", name, err)
	}
	return parsed, nil
}
