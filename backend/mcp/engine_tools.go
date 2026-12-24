package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"opsseek/backend/engine"
	"opsseek/backend/resource"
	elasticsearch "opsseek/backend/tool/elasticsearch"
	mongodb "opsseek/backend/tool/mongodb"
	redis "opsseek/backend/tool/redis"
	"opsseek/backend/tool/relational"
	"opsseek/backend/toolcatalog"
)

// EngineProvider exposes MCP resources and Agent logical resources as
// context sources. Discovery and calls still pass through Service, which
// enforces resource scope, HTTPS, allowlists, timeouts and response bounds.
func (s *Service) EngineProvider() engine.ContextProvider {
	return mcpContextProvider{service: s}
}

type mcpContextProvider struct{ service *Service }

func validateAgentQuery(kind, name string, args map[string]any) error {
	if !strings.HasSuffix(name, "_query") && !strings.HasSuffix(name, "_explain") {
		return nil
	}
	encoded, err := json.Marshal(args)
	if err != nil {
		return err
	}
	switch strings.ToLower(kind) {
	case "postgresql", "mysql", "oceanbase", "oracle":
		var input relational.ReadOnlyQueryInput
		if err := json.Unmarshal(encoded, &input); err != nil {
			return err
		}
		dialect := relational.SQLDialect(strings.ToLower(kind))
		if dialect == "oceanbase" {
			dialect = relational.MySQL
			if strings.EqualFold(fmt.Sprint(args["mode"]), "oracle") {
				dialect = relational.Oracle
			}
		}
		query, _, _, queryErr := relational.NormalizeReadOnlyQuery(input, dialect)
		if strings.HasSuffix(name, "_explain") {
			query, queryErr = relational.NormalizeReadOnlySelect(input, dialect)
		}
		err = queryErr
		if err == nil {
			args["query"] = query
		}
	case "redis", "tongrds":
		var input redis.QueryInput
		if err := json.Unmarshal(encoded, &input); err != nil {
			return err
		}
		_, _, err = redis.ValidateReadOnlyCommand(input)
	case "mongodb":
		err = mongodb.ValidateQueryArguments(args)
	case "elasticsearch":
		err = elasticsearch.ValidateQueryArguments(args)
	}
	return err
}

func (mcpContextProvider) Kinds() []string {
	return []string{"MCP", "Host", "Docker", "Kubernetes", "Nacos", "Repository", "Redis", "MongoDB", "PostgreSQL", "Kafka", "RabbitMQ", "NATS", "Elasticsearch", "MinIO", "OceanBase", "Oracle", "MySQL", "TongRDS", "Prometheus", "Loki", "Tempo", "Jaeger", "Skywalking", "Alertmanager"}
}

func (mcpContextProvider) AccessModes() []string {
	return []string{"agent", "streamhttp", "streamable_http", "sse"}
}

func (p mcpContextProvider) Resolve(ctx context.Context, resource engine.ContextResource) ([]engine.Tool, []engine.ContextFact, error) {
	if p.service == nil {
		return nil, nil, fmt.Errorf("MCP service is unavailable")
	}
	transportResourceID := resource.ID
	if strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
		if resource.AgentRef == nil || strings.TrimSpace(*resource.AgentRef) == "" {
			return nil, nil, fmt.Errorf("agent resource requires an MCP association")
		}
		transportResourceID = strings.TrimSpace(*resource.AgentRef)
	}
	snapshot, err := p.service.Discover(ctx, transportResourceID)
	if err != nil {
		return nil, nil, fmt.Errorf("discover MCP tools: %w", err)
	}
	allowedAgentTools := agentToolNames(resource.Kind)
	tools := make([]engine.Tool, 0, len(snapshot.Tools))
	for _, discovered := range snapshot.Tools {
		item := discovered
		if strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			if _, allowed := allowedAgentTools[item.Name]; !allowed {
				continue
			}
		}
		inputSchema := item.InputSchema
		if strings.EqualFold(strings.TrimSpace(resource.Form), "agent") && strings.EqualFold(strings.TrimSpace(resource.Kind), "Docker") {
			inputSchema = dockerAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "Kubernetes") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = kubernetesAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "Host") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = hostAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "PostgreSQL") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = postgreSQLAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "MySQL") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = mysqlAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "Oracle") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = oracleAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "OceanBase") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = oceanBaseAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "RabbitMQ") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = rabbitMQAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "NATS") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = natsAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "MinIO") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = minIOAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "Redis") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = redisAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "TongRDS") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = redisAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "Nacos") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = nacosAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "Repository") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = repositoryAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "Kafka") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = kafkaAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "Elasticsearch") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = elasticsearchAgentSchema(inputSchema)
		} else if strings.EqualFold(strings.TrimSpace(resource.Kind), "MongoDB") && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = mongodbAgentSchema(inputSchema)
		} else if isObservabilityKind(resource.Kind) && strings.EqualFold(strings.TrimSpace(resource.Form), "agent") {
			inputSchema = observabilityAgentSchema(inputSchema)
		}
		tools = append(tools, engine.ToolFunc{
			Def: engine.ToolDefinition{
				Name: item.Name, Description: item.Description, ShortDescription: item.Description, InputSchema: inputSchema,
				Source: "mcp", ResourceID: resource.ID,
				// MCP metadata is untrusted and does not prove that a tool is read-only.
				ReadOnly: false,
			},
			Fn: func(runCtx context.Context, arguments map[string]any) (engine.ToolResult, error) {
				arguments = engine.DatabaseToolArguments(resource.Kind, resource.Binding, inputSchema, arguments)
				if err := rejectInternalLocatorArguments(resource.Kind, arguments); err != nil {
					return engine.ToolResult{}, err
				}
				callArguments, err := p.agentArguments(runCtx, resource, arguments)
				if err != nil {
					return engine.ToolResult{}, err
				}
				if err := validateAgentQuery(resource.Kind, item.Name, callArguments); err != nil {
					return engine.ToolResult{}, err
				}
				result, callErr := p.service.Call(runCtx, transportResourceID, item.Name, callArguments)
				if callErr != nil {
					return engine.ToolResult{}, callErr
				}
				output := engine.ToolResult{Output: result, Untrusted: true}
				if engine.IsDatabaseKind(resource.Kind) {
					output.Scope = map[string]any{"database": callArguments["database"], "service_name": callArguments["service_name"], "sid": callArguments["sid"], "schema": callArguments["schema"], "authentication": "resource diagnostic credentials", "application_attribution": "not_filtered; statistics may include other applications"}
				}
				return output, nil
			},
		})
	}
	fact := engine.ContextFact{ResourceID: resource.ID, Kind: resource.Kind, Summary: map[string]any{"server_name": snapshot.ServerName, "server_version": snapshot.ServerVersion, "tool_count": len(tools)}, Untrusted: true}
	if engine.IsDatabaseKind(resource.Kind) {
		fact.Summary["default_database"] = resource.Config["database"]
		fact.Summary["application_target"] = resource.Binding
		fact.Summary["authentication"] = "resource diagnostic credentials; binding username is not a login override"
		fact.Summary["statistics_scope"] = "tool-defined database or instance scope; not application-exclusive"
	}
	return tools, []engine.ContextFact{fact}, nil
}

func agentToolNames(kind string) map[string]struct{} {
	for _, group := range toolcatalog.List() {
		if !strings.EqualFold(strings.TrimSpace(group.Object), strings.TrimSpace(kind)) {
			continue
		}
		allowed := make(map[string]struct{}, len(group.Tools))
		for _, tool := range group.Tools {
			allowed[tool.Name] = struct{}{}
		}
		return allowed
	}
	return nil
}

func kubernetesAgentSchema(raw json.RawMessage) json.RawMessage {
	encoded := hideConnectionFields(raw, "kubeconfig", "connection_mode", "context", "profile", "server", "ca", "token", "client_cert", "client_key", "skip_tls_verify")
	var schema map[string]any
	if json.Unmarshal(encoded, &schema) != nil {
		return raw
	}
	if properties, ok := schema["properties"].(map[string]any); ok {
		properties["context"] = map[string]any{"type": "string", "description": "Kubeconfig context for this call; defaults to the resource or MCP Server context."}
	}
	result, err := json.Marshal(schema)
	if err != nil {
		return raw
	}
	return result
}

func hideConnectionFields(raw json.RawMessage, keys ...string) json.RawMessage {
	if len(raw) == 0 || len(keys) == 0 {
		return raw
	}
	var schema map[string]any
	if json.Unmarshal(raw, &schema) != nil {
		return raw
	}
	hidden := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		hidden[key] = struct{}{}
	}
	if properties, ok := schema["properties"].(map[string]any); ok {
		for key := range hidden {
			delete(properties, key)
		}
	}
	if required, ok := schema["required"].([]any); ok {
		kept := make([]any, 0, len(required))
		for _, value := range required {
			key, ok := value.(string)
			if !ok {
				kept = append(kept, value)
				continue
			}
			if _, remove := hidden[key]; !remove {
				kept = append(kept, value)
			}
		}
		if len(kept) == 0 {
			delete(schema, "required")
		} else {
			schema["required"] = kept
		}
	}
	encoded, err := json.Marshal(schema)
	if err != nil {
		return raw
	}
	return encoded
}

// dockerAgentArguments injects a Docker Agent's resource-owned connection
// settings into the forwarded MCP call. The model cannot override configured
// values, and TLS material never enters the model-facing tool schema.
func (p mcpContextProvider) dockerAgentArguments(ctx context.Context, contextResource engine.ContextResource, arguments map[string]any) (map[string]any, error) {
	return p.agentArguments(ctx, contextResource, arguments)
}

func (p mcpContextProvider) agentArguments(ctx context.Context, contextResource engine.ContextResource, arguments map[string]any) (map[string]any, error) {
	var secret map[string]any
	if p.service == nil || p.service.resources == nil {
		return p.agentArgumentsWithSecret(contextResource, arguments, nil)
	}
	reader, ok := p.service.resources.(interface {
		RevealSecret(context.Context, string) ([]byte, error)
	})
	if !ok || strings.TrimSpace(contextResource.ID) == "" {
		return p.agentArgumentsWithSecret(contextResource, arguments, nil)
	}
	raw, err := reader.RevealSecret(ctx, contextResource.ID)
	if err != nil {
		if errors.Is(err, resource.ErrNotFound) {
			return p.agentArgumentsWithSecret(contextResource, arguments, nil)
		}
		return nil, fmt.Errorf("read %s Agent resource secret: %w", contextResource.Kind, err)
	}
	if json.Unmarshal(raw, &secret) != nil {
		secret = nil
	}
	return p.agentArgumentsWithSecret(contextResource, arguments, secret)
}

// agentArgumentsWithSecret is shared by saved-resource execution and draft
// health checks. Both paths therefore pass the same resource-owned connection
// parameters to every tool, including the resource-specific health tool.
func (p mcpContextProvider) agentArgumentsWithSecret(contextResource engine.ContextResource, arguments, secret map[string]any) (result map[string]any, resultErr error) {
	defer func() {
		if resultErr == nil && strings.EqualFold(contextResource.Form, "agent") {
			result, resultErr = engine.DatabaseConnectionTarget(contextResource.Kind, result, contextResource.Binding)
		}
	}()
	kind := strings.TrimSpace(contextResource.Kind)
	if (!strings.EqualFold(kind, "Docker") && !strings.EqualFold(kind, "Kubernetes") && !strings.EqualFold(kind, "Host") && !strings.EqualFold(kind, "PostgreSQL") && !strings.EqualFold(kind, "MySQL") && !strings.EqualFold(kind, "Oracle") && !strings.EqualFold(kind, "OceanBase") && !strings.EqualFold(kind, "Redis") && !strings.EqualFold(kind, "TongRDS") && !strings.EqualFold(kind, "MongoDB") && !strings.EqualFold(kind, "Nacos") && !strings.EqualFold(kind, "Repository") && !strings.EqualFold(kind, "Kafka") && !strings.EqualFold(kind, "RabbitMQ") && !strings.EqualFold(kind, "NATS") && !strings.EqualFold(kind, "Elasticsearch") && !strings.EqualFold(kind, "MinIO") && !isObservabilityKind(kind)) || !strings.EqualFold(strings.TrimSpace(contextResource.Form), "agent") {
		return arguments, nil
	}
	if err := rejectInternalLocatorArguments(kind, arguments); err != nil {
		return nil, err
	}
	requestedKubernetesContext, _ := arguments["context"].(string)
	merged := make(map[string]any, len(arguments)+12)
	for key, value := range arguments {
		merged[key] = value
	}
	for key, value := range contextResource.Config {
		if value != nil {
			merged[key] = value
		}
	}
	setString := func(key string) {
		if value, ok := contextResource.Config[key].(string); ok && strings.TrimSpace(value) != "" {
			merged[key] = strings.TrimSpace(value)
		}
	}
	if strings.EqualFold(kind, "Kubernetes") {
		for _, key := range []string{"kubeconfig", "connection_mode", "context", "profile", "server", "ca", "token", "client_cert", "client_key"} {
			setString := func() {
				if value, ok := contextResource.Config[key].(string); ok && strings.TrimSpace(value) != "" {
					merged[key] = strings.TrimSpace(value)
				}
			}
			setString()
		}
		if value, ok := contextResource.Config["skip_tls_verify"].(bool); ok {
			merged["skip_tls_verify"] = value
		}
		if strings.TrimSpace(requestedKubernetesContext) != "" {
			merged["context"] = strings.TrimSpace(requestedKubernetesContext)
		}
	} else if strings.EqualFold(kind, "Host") {
		for _, key := range []string{"host", "port", "username", "auth_method", "password", "private_key", "passphrase", "known_hosts", "timeout_seconds"} {
			setString(key)
		}
	} else if strings.EqualFold(kind, "PostgreSQL") {
		for _, key := range []string{"host", "port", "database", "username", "password", "timeout_seconds"} {
			setString(key)
		}
	} else if strings.EqualFold(kind, "MySQL") {
		for _, key := range []string{"host", "port", "database", "username", "password", "timeout_seconds"} {
			setString(key)
		}
	} else if strings.EqualFold(kind, "Oracle") {
		for _, key := range []string{"host", "port", "service_name", "sid", "username", "password", "timeout_seconds", "tls"} {
			if value, ok := contextResource.Config[key]; ok && value != nil {
				merged[key] = value
			}
		}
	} else if strings.EqualFold(kind, "OceanBase") {
		for _, key := range []string{"host", "port", "mode", "database", "service_name", "username", "password", "timeout_seconds"} {
			if value, ok := contextResource.Config[key]; ok && value != nil {
				merged[key] = value
			}
		}
	} else if strings.EqualFold(kind, "RabbitMQ") {
		for _, key := range []string{"url", "timeout_seconds", "tls_insecure"} {
			if value, ok := contextResource.Config[key]; ok && value != nil {
				merged[key] = value
			}
		}
	} else if strings.EqualFold(kind, "NATS") {
		for _, key := range []string{"url", "monitoring_url", "timeout_seconds", "tls_insecure"} {
			if value, ok := contextResource.Config[key]; ok && value != nil {
				merged[key] = value
			}
		}
	} else if strings.EqualFold(kind, "MinIO") {
		for _, key := range []string{"endpoint", "region", "secure", "timeout_seconds"} {
			if value, ok := contextResource.Config[key]; ok && value != nil {
				merged[key] = value
			}
		}
	} else if strings.EqualFold(kind, "Redis") || strings.EqualFold(kind, "TongRDS") {
		for _, key := range []string{"host", "port", "database", "username", "password", "timeout_seconds"} {
			setString(key)
		}
	} else if strings.EqualFold(kind, "Nacos") {
		for _, key := range []string{"host", "port", "username", "password", "access_token", "tls_insecure", "timeout_seconds"} {
			setString(key)
		}
	} else if strings.EqualFold(kind, "Repository") {
		for _, key := range []string{"path", "url", "default_branch", "username", "password", "timeout_seconds", "storage_backend", "storage_key", "s3_endpoint", "s3_bucket", "s3_prefix"} {
			setString(key)
		}
	} else if strings.EqualFold(kind, "Kafka") {
		for _, key := range []string{"brokers", "tls_server_name", "tls_insecure", "timeout_seconds"} {
			if value, ok := contextResource.Config[key]; ok && value != nil {
				merged[key] = value
			}
		}
	} else if strings.EqualFold(kind, "Elasticsearch") {
		for _, key := range []string{"url", "tls_insecure", "timeout_seconds"} {
			if value, ok := contextResource.Config[key]; ok && value != nil {
				merged[key] = value
			}
		}
	} else if strings.EqualFold(kind, "MongoDB") {
		for _, key := range []string{"host", "port", "database", "auth_source", "timeout_seconds"} {
			if value, ok := contextResource.Config[key]; ok && value != nil {
				merged[key] = value
			}
		}
	} else if isObservabilityKind(kind) {
		for _, key := range []string{"url", "tenant_id", "timeout_seconds", "tls_insecure"} {
			if value, ok := contextResource.Config[key]; ok && value != nil {
				merged[key] = value
			}
		}
	} else {
		setString("host")
	}
	for _, key := range []string{"tls_ca", "tls_cert", "tls_key"} {
		// These values may be resource secrets; config support also permits
		// non-secret paths when a connector explicitly needs them.
		setString(key)
	}
	if value, ok := contextResource.Config["timeout"]; ok {
		merged["timeout"] = value
	}
	if value, ok := contextResource.Config["skip_tls_verify"].(bool); ok {
		merged["skip_tls_verify"] = value
	}
	var values map[string]any
	if secret != nil {
		values = secret
	}
	connectionMode, _ := contextResource.Config["connection_mode"].(string)
	if strings.EqualFold(kind, "Kubernetes") {
		if strings.EqualFold(strings.TrimSpace(connectionMode), "endpoint") {
			delete(merged, "kubeconfig")
		} else if _, configured := contextResource.Config["kubeconfig"]; !configured {
			if raw, ok := values["kubeconfig"].(string); ok && strings.TrimSpace(raw) != "" {
				merged["kubeconfig"] = strings.TrimSpace(raw)
			}
		}
	}
	keys := []string{"tls_ca", "tls_cert", "tls_key", "host"}
	if strings.EqualFold(kind, "Kubernetes") {
		keys = []string{"kubeconfig", "connection_mode", "context", "profile", "server", "ca", "token", "client_cert", "client_key"}
	} else if strings.EqualFold(kind, "Host") {
		keys = []string{"host", "port", "username", "auth_method", "password", "private_key", "passphrase", "known_hosts", "timeout_seconds"}
	} else if strings.EqualFold(kind, "PostgreSQL") {
		keys = []string{"host", "port", "database", "username", "password", "timeout_seconds"}
	} else if strings.EqualFold(kind, "MySQL") {
		keys = []string{"host", "port", "database", "username", "password", "timeout_seconds"}
	} else if strings.EqualFold(kind, "Oracle") {
		keys = []string{"host", "port", "service_name", "sid", "username", "password", "timeout_seconds"}
	} else if strings.EqualFold(kind, "OceanBase") {
		keys = []string{"host", "port", "mode", "database", "service_name", "username", "password", "timeout_seconds"}
	} else if strings.EqualFold(kind, "RabbitMQ") {
		keys = []string{"url", "username", "password", "timeout_seconds", "tls_insecure", "tls_ca", "tls_cert", "tls_key"}
	} else if strings.EqualFold(kind, "NATS") {
		keys = []string{"url", "monitoring_url", "username", "password", "token", "timeout_seconds", "tls_insecure", "tls_ca", "tls_cert", "tls_key"}
	} else if strings.EqualFold(kind, "MinIO") {
		keys = []string{"endpoint", "access_key", "secret_key", "session_token", "region", "timeout_seconds", "secure"}
	} else if strings.EqualFold(kind, "Redis") || strings.EqualFold(kind, "TongRDS") {
		keys = []string{"host", "port", "database", "username", "password", "timeout_seconds"}
	} else if strings.EqualFold(kind, "Nacos") {
		keys = []string{"host", "port", "username", "password", "access_token", "tls_insecure", "timeout_seconds"}
	} else if strings.EqualFold(kind, "Repository") {
		keys = []string{"path", "url", "default_branch", "timeout_seconds"}
	} else if strings.EqualFold(kind, "Kafka") {
		keys = []string{"brokers", "username", "password", "tls_server_name", "timeout_seconds"}
	} else if strings.EqualFold(kind, "Elasticsearch") {
		keys = []string{"url", "username", "password", "tls_insecure", "timeout_seconds"}
	} else if strings.EqualFold(kind, "MongoDB") {
		keys = []string{"host", "port", "database", "auth_source", "username", "password", "timeout_seconds"}
	} else if isObservabilityKind(kind) {
		keys = []string{"url", "token", "username", "password", "tenant_id", "timeout_seconds", "tls_insecure", "tls_ca", "tls_cert", "tls_key"}
	}
	for _, key := range keys {
		if strings.EqualFold(strings.TrimSpace(connectionMode), "endpoint") && key == "kubeconfig" {
			continue
		}
		if value, ok := values[key].(string); ok && strings.TrimSpace(value) != "" {
			// Explicit resource config wins over credential values.
			if _, configured := contextResource.Config[key]; !configured {
				merged[key] = strings.TrimSpace(value)
			}
		}
	}
	if _, configured := contextResource.Config["timeout"]; !configured {
		if value, ok := values["timeout"]; ok {
			merged["timeout"] = value
		}
	}
	if _, configured := contextResource.Config["skip_tls_verify"]; !configured {
		if value, ok := values["skip_tls_verify"].(bool); ok {
			merged["skip_tls_verify"] = value
		}
	}
	return merged, nil
}

func isObservabilityKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "prometheus", "loki", "tempo", "jaeger", "skywalking", "alertmanager":
		return true
	default:
		return false
	}
}

func rejectInternalLocatorArguments(kind string, arguments map[string]any) error {
	fields := map[string]struct{}{}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "docker":
		for _, key := range []string{"container_id", "container_name"} {
			fields[key] = struct{}{}
		}
	case "kubernetes":
		for _, key := range []string{"namespace", "workload_name", "pod", "name", "node", "container_name"} {
			fields[key] = struct{}{}
		}
	case "host":
		fields["process_command_line"] = struct{}{}
	}
	for key := range fields {
		value, ok := arguments[key].(string)
		if !ok {
			continue
		}
		if err := engine.RejectInternalIdentifier(key, value); err != nil {
			return err
		}
	}
	return nil
}

func dockerAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "daemon_type", "namespace", "host", "timeout", "tls_ca", "tls_cert", "tls_key", "skip_tls_verify")
}

func hostAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "host", "port", "username", "auth_method", "password", "private_key", "passphrase", "known_hosts", "timeout_seconds")
}

func postgreSQLAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "host", "port", "database", "username", "password", "timeout_seconds")
}

func repositoryAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "path", "url", "branch", "username", "password", "default_branch", "timeout_seconds", "storage_backend", "storage_key", "s3_endpoint", "s3_bucket", "s3_prefix")
}

func redisAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "host", "port", "database", "username", "password", "timeout_seconds")
}

func mysqlAgentSchema(raw json.RawMessage) json.RawMessage {
	return postgreSQLAgentSchema(raw)
}

func oracleAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "host", "port", "service_name", "sid", "username", "password", "timeout_seconds", "tls")
}
func oceanBaseAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "host", "port", "mode", "database", "service_name", "username", "password", "timeout_seconds")
}
func rabbitMQAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "url", "username", "password", "timeout_seconds", "tls_insecure")
}
func natsAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "url", "monitoring_url", "username", "password", "token", "timeout_seconds", "tls_insecure")
}
func minIOAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "endpoint", "access_key", "secret_key", "session_token", "region", "secure", "timeout_seconds")
}
func nacosAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "host", "port", "username", "password", "access_token", "tls_insecure", "timeout_seconds")
}

func kafkaAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "brokers", "username", "password", "tls_server_name", "tls_insecure", "timeout_seconds")
}

func elasticsearchAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "url", "username", "password", "tls_insecure", "timeout_seconds")
}

func mongodbAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "host", "port", "database", "auth_source", "username", "password", "timeout_seconds")
}

func observabilityAgentSchema(raw json.RawMessage) json.RawMessage {
	return hideConnectionFields(raw, "url", "token", "username", "password", "tenant_id", "timeout_seconds", "tls_insecure", "tls_ca", "tls_cert", "tls_key", "skip_tls_verify")
}
