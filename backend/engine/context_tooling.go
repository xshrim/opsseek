package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"opsseek/backend/resource"
)

// ContextTooling composes providers for resource context
// resolution and tool execution. Callers should pass the same authorization
// context used by the API/Worker request to Resolve and Invoke.
type ContextTooling struct {
	Resolver ResourceContextResolver
	Gateway  *PolicyGateway
}

// FixedResourceToolInvoker invokes one named tool for a resource through the
// provider selected by that resource's own access mode. Callers provide only
// a fixed, server-owned operation and arguments; they never choose transport.
type FixedResourceToolInvoker interface {
	InvokeFixed(context.Context, ContextResource, string, map[string]any) (ToolResult, error)
}

type ResourceToolInvoker struct{ Providers []ContextProvider }

func NewResourceToolInvoker(providers ...ContextProvider) ResourceToolInvoker {
	return ResourceToolInvoker{Providers: providers}
}

func (i ResourceToolInvoker) InvokeFixed(ctx context.Context, resource ContextResource, name string, arguments map[string]any) (ToolResult, error) {
	provider, ok := providerFor(i.Providers, resource)
	if !ok {
		return ToolResult{}, fmt.Errorf("no context provider is available for resource %s", resource.ID)
	}
	tools, _, err := provider.Resolve(ctx, resource)
	if err != nil {
		return ToolResult{}, err
	}
	defer func() {
		for _, tool := range tools {
			if closer, ok := tool.(interface{ Close() error }); ok {
				_ = closer.Close()
			}
		}
	}()
	for _, tool := range tools {
		if sameFixedToolName(tool.Definition().Name, name) {
			return tool.Invoke(ctx, arguments)
		}
	}
	return ToolResult{}, fmt.Errorf("resource %s does not provide required tool %q", resource.ID, name)
}

func sameFixedToolName(got, wanted string) bool {
	got = strings.TrimSpace(got)
	wanted = strings.TrimSpace(wanted)
	if strings.EqualFold(got, wanted) {
		return true
	}
	return strings.EqualFold(strings.TrimPrefix(got, "connector."), wanted) || strings.EqualFold(got, strings.TrimPrefix(wanted, "connector."))
}

func NewContextTooling(resources ContextResourceReader, providers ...ContextProvider) *ContextTooling {
	tooling := &ContextTooling{}
	// Host metrics can spend up to ten seconds sampling between two remote
	// snapshots, plus several SSH reads per pass.
	tooling.Gateway = NewPolicyGateway(func(ctx context.Context, call ToolCall, definition ToolDefinition) error {
		if definition.ResourceID != call.ResourceID {
			return fmt.Errorf("tool resource does not match call resource")
		}
		item, err := resources.Get(ctx, call.ResourceID)
		if err != nil {
			return ErrToolDenied
		}
		return AuthorizeResourceUse(ctx, item)
	}, 60*time.Second, 0, 0)
	tooling.Resolver = NewResourceContextResolver(resources, providers...)
	tooling.Resolver.Authorize = AuthorizeResourceUse
	return tooling
}

// ResourceServiceReader adapts the existing resource service/store contract to
// the dependency-light ContextResourceReader used by Engine.
type ResourceServiceReader struct {
	Reader interface {
		Get(context.Context, string) (resource.Resource, error)
		GetMetadataMany(context.Context, []string) ([]resource.Resource, error)
	}
}

func (r ResourceServiceReader) GetMetadataMany(ctx context.Context, ids []string) ([]ContextResource, error) {
	if r.Reader == nil {
		return nil, fmt.Errorf("resource service is unavailable")
	}
	resources, err := r.Reader.GetMetadataMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	items := make([]ContextResource, 0, len(resources))
	for _, item := range resources {
		items = append(items, ContextResource{ID: item.ID, ScopeID: item.ScopeID, Kind: item.Kind, Name: item.Name, Status: item.Status, Form: item.Form, AgentRef: item.AgentRef})
	}
	return items, nil
}

func (r ResourceServiceReader) Get(ctx context.Context, id string) (ContextResource, error) {
	if r.Reader == nil {
		return ContextResource{}, fmt.Errorf("resource service is unavailable")
	}
	item, err := r.Reader.Get(ctx, id)
	if err != nil {
		return ContextResource{}, err
	}
	return ContextResource{ID: item.ID, ScopeID: item.ScopeID, Kind: item.Kind, Name: item.Name, Status: item.Status, Form: item.Form, AgentRef: item.AgentRef, Config: item.Config}, nil
}

// EvidenceResourceReader fetches source metadata without reading resource secrets.
type EvidenceResourceReader interface {
	GetMetadataMany(context.Context, []string) ([]resource.Resource, error)
}

// EvidencePermissions checks each distinct source once. Knowledge references
// use the knowledge base as their source. Scope policy stays with the caller.
func EvidencePermissions(ctx context.Context, items []EvidenceReference, reader EvidenceResourceReader, visible func(scopeID, resourceID string) bool) map[string]bool {
	permitted := make(map[string]bool, len(items))
	bySource := make(map[string][]string)
	var ids []string
	for _, e := range items {
		id := e.ResourceID
		if e.KnowledgeBaseID != "" {
			id = e.KnowledgeBaseID
		}
		if id == "" {
			permitted[e.ID] = true
			continue
		}
		if _, seen := bySource[id]; !seen {
			ids = append(ids, id)
		}
		bySource[id] = append(bySource[id], e.ID)
	}
	if len(ids) == 0 || reader == nil || visible == nil {
		return permitted
	}
	resources, err := reader.GetMetadataMany(ctx, ids)
	if err != nil {
		return permitted
	}
	for _, r := range resources {
		if r.Status == "disabled" || !visible(r.ScopeID, r.ID) {
			continue
		}
		for _, id := range bySource[r.ID] {
			permitted[id] = true
		}
	}
	return permitted
}
