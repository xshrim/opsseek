package diagnosis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/resource"
	resourcetool "opsseek/backend/tool"
)

type scopeQueryReader interface {
	DiagnosticScopeTeams(context.Context, string, int, int) (application.DiagnosticScopePage[application.DiagnosticScopeTeam], error)
	DiagnosticScopeProjects(context.Context, string, string, int, int) (application.DiagnosticScopePage[application.DiagnosticScopeProject], error)
	DiagnosticScopeApplications(context.Context, string, string, string, string, int, int) (application.DiagnosticScopePage[application.DiagnosticScopeApplication], error)
	DiagnosticApplicationContextByLocator(context.Context, string, string, string) (application.DiagnosticContext, error)
}

type topologyReader interface {
	Topology(context.Context, string) (application.Topology, error)
}

const scopeToolSource = "diagnosis-scope"

func scopeToolDefinition(name, description string, schema json.RawMessage) engine.ToolDefinition {
	return engine.ToolDefinition{Name: name, ShortDescription: description, Source: scopeToolSource, ReadOnly: true, Description: resourcetool.StandardDescription(description), InputSchema: schema}
}

func (s *Service) diagnosticScopeTools(authorizationContext context.Context, scopeID string) []engine.Tool {
	reader, ok := s.applications.(scopeQueryReader)
	if !ok || strings.TrimSpace(scopeID) == "" {
		return nil
	}
	if filter, ok := authorization.ResourceFilterFromContext(authorizationContext); ok &&
		(filter.Permission == authorization.DiagnosisStart || filter.Permission == authorization.DiagnosisRead) {
		authorizationContext = authorization.WithScopeFilter(authorizationContext, authorization.ScopeFilter{
			SubjectID: filter.SubjectID, Permission: filter.Permission, ScopeIDs: filter.ScopeIDs,
		})
	}
	tools := []engine.Tool{
		engine.ToolFunc{Def: scopeToolDefinition("diagnosis_scope_topology", "读取当前项目的结构化拓扑，包括应用、实例运行时、关联资源和依赖边。仅用于当前范围确实是项目且问题需要理解项目关系时；不用于列出团队或项目清单。", json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)), Fn: func(ctx context.Context, _ map[string]any) (engine.ToolResult, error) {
			reader, ok := s.applications.(topologyReader)
			if !ok {
				return engine.ToolResult{}, fmt.Errorf("project topology is unavailable")
			}
			scopeReader, ok := s.applications.(interface {
				DiagnosticScopeContext(context.Context, string) (application.DiagnosticScopeContext, error)
			})
			if !ok {
				return engine.ToolResult{}, fmt.Errorf("current scope context is unavailable")
			}
			scope, err := scopeReader.DiagnosticScopeContext(withAuthorizationContext(ctx, authorizationContext), scopeID)
			if err != nil || scope.ProjectID == "" {
				return engine.ToolResult{}, fmt.Errorf("project topology requires a project scope")
			}
			topology, err := reader.Topology(withAuthorizationContext(ctx, authorizationContext), scope.ProjectID)
			if err != nil {
				return engine.ToolResult{}, err
			}
			names := make(map[string]string, len(topology.Nodes))
			nodes := make([]map[string]any, 0, len(topology.Nodes))
			facts := &engine.SkillSelectionContext{}
			for _, node := range topology.Nodes {
				if node.Kind == "application" {
					facts.ObjectKinds = []string{"application"}
				}
				names[node.ID] = node.Name
				nodes = append(nodes, map[string]any{"kind": node.Kind, "name": node.Name, "project_name": node.ProjectName, "resource_kind": node.ResourceKind, "metadata": node.Metadata})
			}
			edges := make([]map[string]any, 0, len(topology.Edges))
			for _, edge := range topology.Edges {
				edges = append(edges, map[string]any{"source_name": names[edge.SourceID], "target_name": names[edge.TargetID], "relation": edge.Relation, "metadata": edge.Metadata})
			}
			raw, err := json.Marshal(map[string]any{"nodes": nodes, "edges": edges})
			if err != nil {
				return engine.ToolResult{}, err
			}
			value, err := sanitizeModelJSON(raw)
			if err != nil {
				return engine.ToolResult{}, err
			}
			return engine.ToolResult{Output: value, Untrusted: true, SkillContext: facts}, nil
		}},
		engine.ToolFunc{Def: scopeToolDefinition("diagnosis_scope_teams", "列出当前诊断范围内可见的团队及其项目数量。平台范围使用此工具开始了解组织结构；支持分页。", json.RawMessage(`{"type":"object","properties":{"offset":{"type":"integer","minimum":0,"maximum":1000000,"description":"从零开始，使用上一页返回的 next_offset 继续。"},"limit":{"type":"integer","minimum":1,"maximum":100}},"additionalProperties":false}`)), Fn: func(ctx context.Context, args map[string]any) (engine.ToolResult, error) {
			page, err := reader.DiagnosticScopeTeams(withAuthorizationContext(ctx, authorizationContext), scopeID, scopeToolInt(args, "offset", 0), scopeToolInt(args, "limit", 30))
			if err != nil {
				return engine.ToolResult{}, err
			}
			return engine.ToolResult{Output: page, Untrusted: true}, nil
		}},
		engine.ToolFunc{Def: scopeToolDefinition("diagnosis_scope_projects", "列出当前诊断范围内可见的项目及应用数量。team_name 只能填写团队名称，不能填写项目名称；不要传内部 ID。", json.RawMessage(`{"type":"object","properties":{"team_name":{"type":"string","maxLength":200,"description":"团队名称（不是项目名称），用于缩小项目范围；不是数据库内部 ID。"},"offset":{"type":"integer","minimum":0,"maximum":1000000,"description":"从零开始，使用上一页返回的 next_offset 继续。"},"limit":{"type":"integer","minimum":1,"maximum":100}},"additionalProperties":false}`)), Fn: func(ctx context.Context, args map[string]any) (engine.ToolResult, error) {
			page, err := reader.DiagnosticScopeProjects(withAuthorizationContext(ctx, authorizationContext), scopeID, scopeToolString(args, "team_name"), scopeToolInt(args, "offset", 0), scopeToolInt(args, "limit", 30))
			if err != nil {
				return engine.ToolResult{}, err
			}
			return engine.ToolResult{Output: page, Untrusted: true}, nil
		}},
		engine.ToolFunc{Def: scopeToolDefinition("diagnosis_scope_applications", "列出团队或项目中的应用摘要（不是单个应用详情）。用户问‘某团队/当前团队有哪些应用’时必须调用本工具并填写 team_name；问‘某项目/当前项目有哪些应用’时调用本工具并填写 project_name。team_name 只能是实际团队名称，project_name 只能是实际项目名称。不要用 diagnosis_application_context 查询团队或项目的应用清单。结果支持分页，limit 最大 100。", json.RawMessage(`{"type":"object","properties":{"team_name":{"type":"string","maxLength":200,"description":"团队名称。列出某团队有哪些应用时填写团队名；绝不能填写项目名。"},"project_name":{"type":"string","maxLength":200,"description":"项目名称。列出某项目有哪些应用时填写项目名；绝不能填写团队名。"},"project_id":{"type":"string","maxLength":100,"description":"项目编码，可与 project_name 组合过滤；不是数据库内部 ID。"},"offset":{"type":"integer","minimum":0,"maximum":1000000,"description":"从零开始的分页偏移量；使用上一页返回的 next_offset 继续。"},"limit":{"type":"integer","minimum":1,"maximum":100,"description":"本页最多返回的应用数量，最大为 100。"}},"additionalProperties":false}`)), Fn: func(ctx context.Context, args map[string]any) (engine.ToolResult, error) {
			page, err := reader.DiagnosticScopeApplications(withAuthorizationContext(ctx, authorizationContext), scopeID, scopeToolString(args, "team_name"), scopeToolString(args, "project_name"), scopeToolString(args, "project_id"), scopeToolInt(args, "offset", 0), scopeToolInt(args, "limit", 30))
			if err != nil {
				return engine.ToolResult{}, err
			}
			result := engine.ToolResult{Output: page, Untrusted: true}
			if len(page.Items) > 0 {
				result.SkillContext = &engine.SkillSelectionContext{ObjectKinds: []string{"application"}}
			}
			return result, nil
		}},
		engine.ToolFunc{Def: scopeToolDefinition("diagnosis_application_context", "仅用于读取一个已知具体应用的配置和拓扑，且 application_context 尚未包含该应用时才调用。绝不能用于列出团队/项目中的应用、统计应用或查找应用清单；这些问题必须调用 diagnosis_scope_applications。参数只能是一个明确的应用名称或编码，绝不能把团队名、项目名或 targets 中的资源名称作为应用名称查询。未找到应用只表示该应用候选不存在；应继续按用户问题使用其他匹配工具。", json.RawMessage(`{"type":"object","properties":{"application_name":{"type":"string","maxLength":200,"description":"应用名称；仅用于查应用，不能填资源名称"},"application_id":{"type":"string","maxLength":100,"description":"应用编码；仅用于查应用"}},"anyOf":[{"required":["application_name"]},{"required":["application_id"]}],"additionalProperties":false}`)), Fn: func(ctx context.Context, args map[string]any) (engine.ToolResult, error) {
			authorizedCtx := withAuthorizationContext(ctx, authorizationContext)
			name, id := scopeToolString(args, "application_name"), scopeToolString(args, "application_id")
			if name == "" && id == "" {
				return engine.ToolResult{}, fmt.Errorf("application_name or application_id is required")
			}
			item, err := reader.DiagnosticApplicationContextByLocator(authorizedCtx, scopeID, name, id)
			if err != nil {
				if errors.Is(err, application.ErrNotFound) {
					return engine.ToolResult{Output: map[string]any{
						"found":       false,
						"object_type": "application",
						"lookup":      map[string]string{"application_name": name, "application_id": id},
						"next_step":   "This only rules out this application candidate. Check the current targets and details and continue with the matching resource-specific tools; do not conclude that a resource with the same name is missing.",
					}, Untrusted: true}, nil
				}
				return engine.ToolResult{}, err
			}
			raw, err := json.Marshal(item)
			if err != nil {
				return engine.ToolResult{}, err
			}
			sanitized, err := sanitizeModelJSON(raw)
			if err != nil {
				return engine.ToolResult{}, err
			}
			facts := &engine.SkillSelectionContext{ObjectKinds: []string{"application"}}
			resources := make([]engine.ContextResource, 0, len(item.Resources))
			resourceIDs := make([]string, 0, len(item.Resources))
			for _, resource := range item.Resources {
				facts.ResourceIDs = append(facts.ResourceIDs, resource.ID)
				if resource.Status != "disabled" {
					resourceIDs = append(resourceIDs, resource.ID)
				}
			}
			if s.resources != nil && len(resourceIDs) > 0 {
				resolved, resolveErr := s.resources.GetMetadataMany(authorizedCtx, resourceIDs)
				resolvedByID := make(map[string]resource.Resource, len(resolved))
				if resolveErr == nil {
					for _, entry := range resolved {
						resolvedByID[entry.ID] = entry
					}
				}
				for _, applicationResource := range item.Resources {
					entry, exists := resolvedByID[applicationResource.ID]
					if !exists || applicationResource.Status == "disabled" || entry.Status == "disabled" || !resourceVisible(authorizedCtx, entry.ScopeID, entry.ID, true) {
						continue
					}
					resources = append(resources, engine.ContextResource{Application: item.Application.Name, ID: applicationResource.ID, Name: applicationResource.Name, Kind: applicationResource.Kind, Status: applicationResource.Status, Binding: applicationResource.Binding})
				}
			}
			return engine.ToolResult{Output: sanitized, Untrusted: true, SkillContext: facts, DiscoveredResources: resources}, nil
		}},
	}
	if _, ok := s.applications.(topologyReader); !ok {
		return tools[1:]
	}
	return tools
}

// The model SDK owns the tool context and is not required to preserve HTTP
// context values. Reattach only server-resolved authorization filters while
// retaining the SDK context's cancellation and deadline.
func withAuthorizationContext(ctx, source context.Context) context.Context {
	if filter, ok := authorization.ResourceFilterFromContext(source); ok {
		ctx = authorization.WithResourceFilter(ctx, filter)
	}
	if filter, ok := authorization.ResourceUseFilterFromContext(source); ok {
		ctx = authorization.WithResourceUseFilter(ctx, filter)
	}
	if filter, ok := authorization.ResourceReadFilterFromContext(source); ok {
		ctx = authorization.WithResourceReadFilter(ctx, filter)
	}
	if filter, ok := authorization.ScopeFilterFromContext(source); ok {
		ctx = authorization.WithScopeFilter(ctx, filter)
	}
	for _, permission := range []authorization.Permission{authorization.SkillExecute, authorization.ExpertUse, authorization.ExpertGroupUse} {
		if filter, ok := authorization.CapabilityFilterFromContext(source, permission); ok {
			ctx = authorization.WithCapabilityFilter(ctx, filter)
		}
	}
	return ctx
}

func scopeToolString(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return strings.TrimSpace(value)
}

func scopeToolInt(args map[string]any, key string, fallback int) int {
	switch value := args[key].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	default:
		return fallback
	}
}
