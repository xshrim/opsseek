package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const targetPageSize = 16

var (
	ErrUnknownTarget  = errors.New("targets 中的编号未在本次执行登记，请从当前目标摘要或 list_resource_targets 重新选取")
	ErrTargetDisabled = errors.New("目标已停用，无法加载或调查")
)

type executionTarget struct {
	key, resourceID string
	name, kind      string
	TargetBinding
}

// TargetRegistry belongs to one execution. Delegation copies only the selected
// entries and keeps their keys, even when they are non-contiguous.
type TargetRegistry struct {
	mu         sync.RWMutex
	ordered    []executionTarget
	byKey      map[string]int
	byResource map[string][]int
	delegated  bool
}

func NewTargetRegistry() *TargetRegistry {
	return &TargetRegistry{byKey: make(map[string]int), byResource: make(map[string][]int)}
}

func (r *TargetRegistry) append(t executionTarget) {
	index := len(r.ordered)
	r.byKey[t.key] = index
	r.byResource[t.resourceID] = append(r.byResource[t.resourceID], index)
	r.ordered = append(r.ordered, t)
}

func (r *TargetRegistry) register(id string, b TargetBinding, coverage *executionCoverage, discovered bool) executionTarget {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, i := range r.byResource[id] {
		t := &r.ordered[i]
		if t.merge(b) {
			return *t
		}
	}
	// A discovery result without a locator must not widen a bound resource.
	if discovered && len(b.Locator) == 0 && len(r.byResource[id]) > 0 {
		return executionTarget{}
	}
	t := executionTarget{key: fmt.Sprintf("target_%d", len(r.ordered)+1), resourceID: id, TargetBinding: b}
	r.append(t)
	if coverage != nil {
		coverage.add(id, t.key)
	}
	return t
}

func (r *TargetRegistry) lookup(key string) (executionTarget, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	index, ok := r.byKey[key]
	if !ok {
		return executionTarget{}, ErrUnknownTarget
	}
	return r.ordered[index], nil
}

// Save only the display fields from the authorized target summary. The model
// still passes the original key and never supplies these labels itself.
func (r *TargetRegistry) rememberLabel(key string, item ContextResource) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if i, ok := r.byKey[key]; ok && r.ordered[i].resourceID == item.ID {
		r.ordered[i].name, r.ordered[i].kind = item.Name, item.Kind
	}
}

func (r *TargetRegistry) describeLoad(args, payload map[string]any) {
	if r == nil {
		return
	}
	key, err := singleTarget(args)
	if err != nil {
		return
	}
	t, err := r.lookup(key)
	if err != nil || t.name == "" || t.kind == "" {
		return
	}
	payload["resource"] = map[string]string{"target": key, "name": t.name, "kind": t.kind}
	payload["purpose"] = fmt.Sprintf("加载%s（%s）", t.name, t.kind)
}

func (r *TargetRegistry) Subset(keys []string) (*TargetRegistry, error) {
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: targets 不能为空", ErrToolInvalid)
	}
	child := NewTargetRegistry()
	child.delegated = true
	for _, key := range keys {
		t, err := r.lookup(key)
		if err != nil {
			return nil, err
		}
		if _, exists := child.byKey[key]; exists {
			return nil, fmt.Errorf("%w: targets 中的编号不能重复", ErrToolInvalid)
		}
		child.append(t)
	}
	return child, nil
}

func (r *TargetRegistry) ResourceIDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make([]string, 0, len(r.byResource))
	for i, t := range r.ordered {
		if i == r.byResource[t.resourceID][0] {
			ids = append(ids, t.resourceID)
		}
	}
	return ids
}

func (r *TargetRegistry) HasApplications() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.ContainsFunc(r.ordered, func(t executionTarget) bool { return len(t.Applications) > 0 })
}

func (r *TargetRegistry) page(offset int) ([]executionTarget, int) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	total := len(r.ordered)
	start := min(max(offset, 0), total)
	return slices.Clone(r.ordered[start:min(start+targetPageSize, total)]), total
}

func (request *Request) allowsResourceRead(def ToolDefinition) bool {
	return def.ReadOnly && agentToolAllowed(request.ResolvedExpert, request.AllowedTools, request.RestrictTools, def.Name)
}

type targetCapabilities struct {
	hints   []string
	canRead bool
}

func (request *Request) targetCapabilities(kind string) targetCapabilities {
	cfg := request.Context
	if cfg.RestrictKinds && !slices.ContainsFunc(cfg.AllowedKinds, func(k string) bool { return resourceKindMatches(k, kind) }) {
		return targetCapabilities{}
	}
	if request.RestrictTools && len(request.AllowedTools) == 0 {
		return targetCapabilities{}
	}
	var definitions []ToolDefinition
	if cfg.ToolCatalog != nil {
		definitions = cfg.ToolCatalog(kind)
	}
	// Dynamic providers may only declare their tools after loading.
	caps := targetCapabilities{canRead: len(definitions) == 0}
	for _, def := range definitions {
		if !request.allowsResourceRead(def) {
			continue
		}
		caps.canRead = true
		label := safeProgressText(def.ShortDescription, 40)
		if label != "" && !slices.Contains(caps.hints, label) {
			caps.hints = append(caps.hints, label)
			if len(caps.hints) == 6 {
				break
			}
		}
	}
	return caps
}

func (request *Request) targetSummary(page []executionTarget, items []ContextResource) map[string]any {
	byKind := make(map[string]targetCapabilities)
	byID := make(map[string]ContextResource, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	keys := make([]string, 0, len(page))
	details := make(map[string]any, len(page))
	remaining := modelToolBytes - 1024
	for _, t := range page {
		info := map[string]any{"status": "unavailable"}
		item, ok := byID[t.resourceID]
		var caps targetCapabilities
		if ok {
			request.Context.Targets.rememberLabel(t.key, item)
			info["name"], info["kind"], info["status"] = item.Name, item.Kind, item.Status
			if item.Status != "disabled" {
				var cached bool
				if caps, cached = byKind[item.Kind]; !cached {
					caps = request.targetCapabilities(item.Kind)
					byKind[item.Kind] = caps
				}
				if len(caps.hints) > 0 {
					info["capability_hints"] = caps.hints
				}
			}
			if len(t.Applications) > 0 {
				info["applications"] = t.Applications
			}
			if len(t.Locator) > 0 {
				info["locator"] = StripModelInternalIDs(redactValue(t.Locator))
			}
		}
		if cfg := request.Context; cfg.InvestigateApplication && cfg.coverage != nil {
			cfg.coverage.setCandidate(t.key, caps.canRead)
		}
		// Keep a single oversized target for paged observation readback.
		raw, _ := json.Marshal(info)
		remaining -= len(raw) + 2*len(t.key) + 8
		if remaining < 0 && len(keys) > 0 {
			break
		}
		keys = append(keys, t.key)
		details[t.key] = info
	}
	return map[string]any{"targets": keys, "details": details}
}

// Resolver errors can include internal IDs and provider configuration.
func targetLoadError(err error) error {
	switch _, code := acquisitionFailure(err); code {
	case "forbidden":
		return ErrToolDenied
	case "target_disabled":
		return ErrTargetDisabled
	case "timeout":
		return context.DeadlineExceeded
	case "cancelled":
		return context.Canceled
	case "tool_not_found":
		return ErrToolNotFound
	default:
		return errors.New("目标上下文加载失败，请检查资源配置和连接状态")
	}
}

func singleTarget(args map[string]any) (string, error) {
	var key string
	switch values := args["targets"].(type) {
	case []any:
		if len(values) == 1 {
			key, _ = values[0].(string)
		}
	case []string:
		if len(values) == 1 {
			key = values[0]
		}
	}
	if strings.TrimSpace(key) == "" {
		return "", fmt.Errorf("%w: targets 必须是仅含一个已登记编号的数组", ErrToolInvalid)
	}
	return key, nil
}

func (r *Runtime) setupDynamicContext(ctx context.Context, request *Request) (func(), error) {
	cfg := &request.Context
	registry := cfg.Targets
	if registry == nil {
		registry = NewTargetRegistry()
		cfg.Targets = registry
	}
	if cfg.TrackTargetStates {
		cfg.coverage = newExecutionCoverage()
	}
	if registry.delegated {
		if cfg.coverage != nil {
			for _, t := range registry.ordered {
				cfg.coverage.add(t.resourceID, t.key)
			}
		}
	} else {
		for _, id := range cfg.ResourceIDs {
			if strings.TrimSpace(id) == "" {
				return nil, fmt.Errorf("dynamic target id is required")
			}
			options := cfg.BindingOptions[id]
			if len(options) == 0 {
				options = []TargetBinding{{Locator: cfg.ResourceBindings[id]}}
			}
			for _, b := range options {
				registry.register(id, b, cfg.coverage, false)
			}
		}
	}
	discovery := !registry.delegated && slices.ContainsFunc(request.InternalTools, func(tool Tool) bool { return tool.Definition().Source == "diagnosis-scope" })
	if discovery {
		cfg.registerResources = func(resources []ContextResource) map[string]any {
			page := make([]executionTarget, 0, min(len(resources), targetPageSize))
			seen := map[string]int{}
			for _, item := range resources {
				if item.ID == "" || item.Status == "disabled" {
					continue
				}
				b := newTargetBinding(item.Binding, item.Application)
				t := registry.register(item.ID, b, cfg.coverage, true)
				if t.key == "" {
					continue
				}
				if i, ok := seen[t.key]; ok {
					if i < len(page) {
						page[i] = t
					}
					continue
				}
				seen[t.key] = len(seen)
				if len(page) < targetPageSize {
					page = append(page, t)
				}
			}
			output := request.targetSummary(page, resources)
			if len(seen) > len(output["targets"].([]string)) {
				output["more_targets"] = "请调用 list_resource_targets 分页查看其余已登记目标"
			}
			return output
		}
	}
	readPage := func(ctx context.Context, offset int) map[string]any {
		page, total := registry.page(offset)
		ids := make([]string, 0, len(page))
		for _, t := range page {
			if !slices.Contains(ids, t.resourceID) {
				ids = append(ids, t.resourceID)
			}
		}
		var metadata ResolvedContext
		if len(ids) > 0 {
			result, err := r.resolver.Resolve(ctx, ContextRequest{ResourceIDs: ids, MetadataOnly: true, AllowedKinds: cfg.AllowedKinds, RestrictKinds: cfg.RestrictKinds})
			defer result.close()
			if err == nil {
				metadata = result
			}
		}
		output := request.targetSummary(page, metadata.Resources)
		output["total"] = total
		if end := offset + len(output["targets"].([]string)); end < total {
			output["next_offset"] = end
		}
		return output
	}
	active := &ResolvedContext{}
	cfg.dynamicMu = &sync.RWMutex{}
	_, cfg.dynamicResourceCount = registry.page(0)
	if cfg.dynamicResourceCount > 0 && (cfg.dynamicResourceCount <= targetPageSize || cfg.ToolCatalog != nil) {
		active.targetSummary = readPage(ctx, 0)
		if raw, _ := json.Marshal(active.targetSummary); len(raw) > modelToolBytes {
			active.targetSummary = map[string]any{"total": cfg.dynamicResourceCount, "next_offset": 0}
		}
	}
	cfg.ResourceIDs = nil
	request.ResolvedContext = active
	request.InternalTools = append(request.InternalTools, ToolFunc{Def: ToolDefinition{
		Name: "list_resource_targets", Source: "engine-context", ReadOnly: true,
		Description: "分页查看本次执行的 targets 和对应详情。用 next_offset 继续。",
		InputSchema: []byte(`{"type":"object","properties":{"offset":{"type":"integer","minimum":0}},"additionalProperties":false}`),
	}, Fn: func(ctx context.Context, args map[string]any) (ToolResult, error) {
		offset := 0
		if raw, ok := args["offset"]; ok {
			n, err := strconv.Atoi(fmt.Sprint(raw))
			if err != nil || n < 0 {
				return ToolResult{}, fmt.Errorf("%w: offset 应为非负整数", ErrToolInvalid)
			}
			offset = n
		}
		return ToolResult{Output: readPage(ctx, offset), Untrusted: true}, ctx.Err()
	}})
	request.InternalTools = append(request.InternalTools, ToolFunc{Def: ToolDefinition{
		Name: "load_resource_context", Source: "engine-context", ReadOnly: true,
		Description: "从 targets 选择一个原样传入，加载该目标的只读工具。每次只加载一个。",
		InputSchema: []byte(`{"type":"object","properties":{"targets":{"type":"array","minItems":1,"maxItems":1,"items":{"type":"string","maxLength":40}}},"required":["targets"],"additionalProperties":false}`),
	}, Fn: func(ctx context.Context, args map[string]any) (ToolResult, error) {
		key, err := singleTarget(args)
		if err != nil {
			return ToolResult{}, err
		}
		if len(args) != 1 {
			return ToolResult{}, fmt.Errorf("%w: 加载时只传 targets 数组", ErrToolInvalid)
		}
		t, err := registry.lookup(key)
		if err != nil {
			return ToolResult{}, err
		}
		cfg.dynamicMu.Lock()
		defer cfg.dynamicMu.Unlock()
		if active.target == key {
			return ToolResult{Output: map[string]any{"targets": []string{key}, "already_loaded": true}}, nil
		}
		resolved, err := r.resolver.Resolve(ctx, ContextRequest{
			ResourceIDs: []string{t.resourceID}, ResourceBindings: map[string]map[string]any{t.resourceID: t.Locator},
			AllowedKinds: cfg.AllowedKinds, RestrictKinds: cfg.RestrictKinds,
		})
		if err != nil {
			err = targetLoadError(err)
		}
		if err == nil && (len(resolved.Resources) != 1 || resolved.Resources[0].ID != t.resourceID) {
			err = ErrToolNotFound
		}
		if err == nil && resolved.Resources[0].Status == "disabled" {
			err = ErrTargetDisabled
		}
		if err != nil {
			resolved.close()
			if cfg.coverage != nil {
				cfg.coverage.loadFailed(key, err)
			}
			return ToolResult{}, err
		}
		resolved.Tools = slices.DeleteFunc(resolved.Tools, func(def ToolDefinition) bool { return !request.allowsResourceRead(def) })
		active.close()
		*active = resolved
		active.target = key
		if cfg.coverage != nil {
			cfg.coverage.loaded(key, len(resolved.Tools) > 0)
		}
		item := resolved.Resources[0]
		registry.rememberLabel(key, item)
		return ToolResult{Output: map[string]any{"targets": []string{key}, "resource": map[string]string{"name": item.Name, "kind": item.Kind}, "tool_count": len(resolved.Tools), "facts": summarizeObservation(resolved.Facts)}, SkillContext: &SkillSelectionContext{ResourceIDs: []string{item.ID}, ObjectKinds: []string{item.Kind}}}, nil
	}})
	return active.close, nil
}
