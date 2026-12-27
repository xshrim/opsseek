package knowledge

import (
	"context"
	"errors"
	"strings"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/resource"
)

// CheckConnection probes the configured source without reading documents or triggering indexing.
func (r ResourceRetriever) CheckConnection(ctx context.Context, item resource.Resource, fields map[string]any) error {
	cfg := item.Config
	source := resource.KnowledgeBaseSource{ID: item.ID, ScopeID: item.ScopeID, SourceType: stringValue(cfg["source_type"]), BaseURL: stringValue(cfg["base_url"]), DatasetID: stringValue(cfg["dataset_id"]), SearchMethod: stringValue(cfg["search_method"])}
	if source.SourceType != "local" && source.SourceType != "dify" {
		return errors.New("unknown knowledge source")
	}
	if source.SourceType == "dify" && source.DatasetID == "" {
		return errors.New("Dify Dataset ID is required")
	}
	query := engine.KnowledgeQuery{KnowledgeBaseIDs: []string{source.ID}, Query: "connection test", TopK: 1, MaxContentBytes: 64 << 10}
	switch item.Form {
	case "Agent":
		if item.AgentRef == nil || r.Resources == nil {
			return errors.New("MCP association required")
		}
		source.AgentRef = *item.AgentRef
		if use, ok := authorization.ResourceUseFilterFromContext(ctx); ok {
			ctx = authorization.WithResourceFilter(ctx, use)
		}
		server, err := r.Resources.Get(ctx, source.AgentRef)
		if err != nil {
			return err
		}
		if server.Kind != "MCP" || server.Status != "active" {
			return errors.New("associated MCP is unavailable or disabled")
		}
		// A draft must never select an arbitrary MCP operation.
		source.SearchTool = "knowledge_search"
		if source.SourceType == "local" && item.ID == "" {
			if r.CheckAgentTool == nil {
				return errors.New("MCP tool discovery unavailable")
			}
			return r.CheckAgentTool(ctx, source.AgentRef, source.SearchTool)
		}
		_, err = r.retrieveAgent(ctx, query, source)
		return err
	case "Direct":
		if item.AgentRef != nil {
			return errors.New("unexpected MCP association")
		}
		if source.SourceType == "dify" {
			return r.checkDify(ctx, query, source, fields)
		}
		provider, model := stringValue(cfg["embedding_provider_id"]), stringValue(cfg["embedding_model"])
		if provider == "" || model == "" {
			return errors.New("embedding provider and model are required")
		}
		if r.Pool == nil || r.Embedder == nil {
			return errors.New("embedding service unavailable")
		}
		if err := r.validateProviderScope(ctx, item.ScopeID, provider); err != nil {
			return err
		}
		vectors, err := r.Embedder.Embed(ctx, item.ScopeID, provider, model, []string{query.Query})
		if err != nil {
			return err
		}
		if len(vectors) != 1 || len(vectors[0]) != embeddingDimensions {
			return errors.New("invalid embedding vector")
		}
		return nil
	default:
		return errors.New("invalid knowledge base form")
	}
}

func (r ResourceRetriever) checkDify(ctx context.Context, query engine.KnowledgeQuery, source resource.KnowledgeBaseSource, fields map[string]any) error {
	key := stringValue(fields["api_key"])
	if key == "" {
		key = stringValue(fields["token"])
	}
	if strings.TrimSpace(source.BaseURL) == "" {
		return errors.New("Dify API base URL is required")
	}
	_, err := r.queryDify(ctx, query, source, key)
	return err
}
