package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
)

const TargetBatchSize = 8

// RunTargetBatches assigns every target to a fixed batch under bounded concurrency.
func RunTargetBatches[T any](targets []string, run func(int, []string) T) []T {
	batches := slices.Collect(slices.Chunk(targets, TargetBatchSize))
	results := make([]T, len(batches))
	var workers sync.WaitGroup
	jobs := make(chan int)
	for range min(3, len(batches)) {
		workers.Go(func() {
			for index := range jobs {
				results[index] = run(index, batches[index])
			}
		})
	}
	for index := range batches {
		jobs <- index
	}
	close(jobs)
	workers.Wait()
	return results
}

func (r *Runtime) setupDynamicContext(ctx context.Context, request *Request) (func(), error) {
	targetRequest := request.Context
	refs := make(map[string]string, len(targetRequest.ResourceIDs))
	orderedRefs := make([]string, 0, len(targetRequest.ResourceIDs))
	byID := make(map[string]string, len(targetRequest.ResourceIDs))
	bindings := maps.Clone(targetRequest.ResourceBindings)
	if bindings == nil {
		bindings = make(map[string]map[string]any)
	}
	coverage := newExecutionCoverage()
	for _, id := range targetRequest.ResourceIDs {
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("dynamic target id is required")
		}
		if byID[id] != "" {
			continue
		}
		ref := fmt.Sprintf("target_%d", len(refs)+1)
		refs[ref], byID[id] = id, ref
		orderedRefs = append(orderedRefs, ref)
		coverage.add(id, ref)
	}
	const pageSize = 16
	readSummaries := func(ctx context.Context, page []string) []ContextResource {
		ids := make([]string, 0, len(page))
		refsByID := make(map[string]string, len(page))
		for _, ref := range page {
			id := refs[ref]
			ids = append(ids, id)
			refsByID[id] = ref
		}
		result, err := r.resolver.Resolve(ctx, ContextRequest{
			ResourceIDs: ids, MetadataOnly: true,
			AllowedKinds: targetRequest.AllowedKinds, RestrictKinds: targetRequest.RestrictKinds,
		})
		defer result.close()
		byID := make(map[string]ContextResource, len(result.Resources))
		if err == nil {
			for _, item := range result.Resources {
				byID[item.ID] = item
			}
		}
		items := make([]ContextResource, 0, len(page))
		for _, id := range ids {
			entry := ContextResource{ID: refsByID[id], Status: "unavailable"}
			if item, ok := byID[id]; ok {
				entry.Name, entry.Kind, entry.Status = item.Name, item.Kind, item.Status
			}
			items = append(items, entry)
		}
		return items
	}
	active := &ResolvedContext{}
	lock := &sync.RWMutex{}
	activeID := ""
	discoveryEnabled := !targetRequest.RequireCoverage && slices.ContainsFunc(request.InternalTools, func(item Tool) bool {
		return item.Definition().Source == "diagnosis-scope"
	})
	if discoveryEnabled {
		request.Context.registerResources = func(resources []ContextResource) []map[string]string {
			targets := make([]map[string]string, 0, min(len(resources), pageSize))
			lock.Lock()
			defer lock.Unlock()
			for _, item := range resources {
				if len(targets) >= pageSize || item.ID == "" || item.Status == "disabled" {
					continue
				}
				ref := byID[item.ID]
				if ref == "" {
					// Only server-returned discovery results can extend this set.
					ref = fmt.Sprintf("target_%d", len(refs)+1)
					refs[ref], byID[item.ID] = item.ID, ref
					orderedRefs = append(orderedRefs, ref)
					if len(item.Binding) > 0 {
						bindings[item.ID] = item.Binding
					}
					coverage.add(item.ID, ref)
				}
				targets = append(targets, map[string]string{"resource_ref": ref, "name": item.Name, "kind": item.Kind})
			}
			return targets
		}
	}
	request.Context.dynamicResourceCount = len(refs)
	request.Context.dynamicMu = lock
	if len(orderedRefs) <= pageSize {
		active.Resources = readSummaries(ctx, orderedRefs)
	}
	if len(orderedRefs) > pageSize || discoveryEnabled {
		request.InternalTools = append(request.InternalTools, ToolFunc{Def: ToolDefinition{
			Name: "list_resource_targets", Source: "engine-context", ReadOnly: true,
			Description: "分页查看当前登记的目标摘要及 resource_ref。使用 next_offset 继续。",
			InputSchema: []byte(`{"type":"object","properties":{"offset":{"type":"integer","minimum":0}},"additionalProperties":false}`),
		}, Fn: func(listCtx context.Context, args map[string]any) (ToolResult, error) {
			lock.RLock()
			defer lock.RUnlock()
			offset := 0
			if value, ok := args["offset"].(float64); ok {
				offset = int(min(max(value, 0), float64(len(orderedRefs))))
			}
			end := min(offset+pageSize, len(orderedRefs))
			items := readSummaries(listCtx, orderedRefs[offset:end])
			targets := make([]map[string]string, 0, len(items))
			for _, item := range items {
				targets = append(targets, map[string]string{"resource_ref": item.ID, "name": item.Name, "kind": item.Kind, "status": item.Status})
			}
			output := map[string]any{"targets": targets, "total": len(orderedRefs)}
			if end < len(orderedRefs) {
				output["next_offset"] = end
			}
			return ToolResult{Output: output, Untrusted: true}, listCtx.Err()
		}})
	}
	if request.Context.TrackTargetStates || request.Context.RequireCoverage {
		request.Context.coverage = coverage
	}
	request.Context.ResourceIDs = nil
	request.ResolvedContext = active
	request.InternalTools = append(request.InternalTools, ToolFunc{Def: ToolDefinition{
		Name: "load_resource_context", Source: "engine-context", ReadOnly: true,
		Description: "按需加载当前范围内一个授权目标的原生只读工具和事实。",
		InputSchema: []byte(`{"type":"object","properties":{"resource_ref":{"type":"string","maxLength":40}},"required":["resource_ref"],"additionalProperties":false}`),
	}, Fn: func(loadCtx context.Context, args map[string]any) (ToolResult, error) {
		ref, _ := args["resource_ref"].(string)
		lock.Lock()
		defer lock.Unlock()
		id, ok := refs[ref]
		if !ok {
			return ToolResult{}, ErrToolDenied
		}
		if activeID == id {
			return ToolResult{Output: map[string]any{"resource_ref": ref, "already_loaded": true}}, nil
		}
		resolved, err := r.resolver.Resolve(loadCtx, ContextRequest{
			ResourceIDs: []string{id}, ResourceBindings: bindings,
			AllowedKinds: targetRequest.AllowedKinds, RestrictKinds: targetRequest.RestrictKinds,
		})
		if err == nil && (len(resolved.Resources) != 1 || resolved.Resources[0].ID != id) {
			err = ErrToolNotFound
		}
		if err == nil && resolved.Resources[0].Status == "disabled" {
			err = ErrToolDenied
		}
		if err != nil {
			resolved.close()
			coverage.loadFailed(id, err)
			return ToolResult{}, err
		}
		resolved.Tools = slices.DeleteFunc(resolved.Tools, func(def ToolDefinition) bool { return !def.ReadOnly })
		active.close()
		*active = resolved
		activeID = id
		coverage.markLoaded(id)
		item := resolved.Resources[0]
		return ToolResult{Output: map[string]any{
			"resource_ref": ref, "resource": map[string]string{"name": item.Name, "kind": item.Kind},
			"tool_count": len(resolved.Tools), "facts": summarizeObservation(resolved.Facts),
		}}, nil
	}})
	if request.Context.RequireCoverage {
		request.InternalTools = append(request.InternalTools, coverage.finishTool(refs))
	}
	return active.close, nil
}

type trackedTarget struct {
	TargetExecutionState
	observations map[string]bool
	latestCalls  map[checkOperation]checkAcquisition
}

type checkOperation struct {
	tool         string
	argumentHash [32]byte
}

type checkAcquisition struct {
	sequence int
	eligible bool
}

type executionCoverage struct {
	mu      sync.Mutex
	targets []*trackedTarget
	byID    map[string]*trackedTarget
}

func newExecutionCoverage() *executionCoverage {
	return &executionCoverage{byID: make(map[string]*trackedTarget)}
}

func (c *executionCoverage) add(id, ref string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	target := &trackedTarget{
		TargetExecutionState: TargetExecutionState{ResourceID: id, Ref: ref, Status: "pending"},
		observations:         make(map[string]bool), latestCalls: make(map[checkOperation]checkAcquisition),
	}
	c.targets = append(c.targets, target)
	c.byID[id] = target
}

func (c *executionCoverage) loadFailed(id string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	target := c.byID[id]
	_, code := acquisitionFailure(err)
	target.Status, target.ErrorCode = "failed", code
	if code == "forbidden" || code == "cancelled" {
		target.Status = code
	}
}

func (c *executionCoverage) markLoaded(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if target := c.byID[id]; target != nil && target.Status != "cancelled" {
		target.Status, target.ErrorCode = "context_loaded", ""
	}
}

func (c *executionCoverage) observe(observation ToolObservation) {
	c.mu.Lock()
	defer c.mu.Unlock()
	target := c.byID[observation.ResourceID]
	if target == nil {
		return
	}
	target.Status, target.ErrorCode, target.EvidenceIDs = "running", "", nil
	if observation.ErrorCode == "forbidden" || observation.ErrorCode == "cancelled" {
		target.Status, target.ErrorCode = observation.ErrorCode, observation.ErrorCode
	}
	target.ToolCalls++
	eligible := observation.Status == StatusSucceeded && !observation.Result.Truncated
	target.observations[observation.EvidenceID] = eligible
	// A newer successful retry resolves an earlier acquisition failure of
	// the same operation. Parallel responses may finish out of order.
	sequence := observation.CallSequence
	args, _ := json.Marshal(observation.Arguments)
	operation := checkOperation{tool: observation.ToolName, argumentHash: sha256.Sum256(args)}
	if previous := target.latestCalls[operation]; sequence >= previous.sequence {
		target.latestCalls[operation] = checkAcquisition{sequence: sequence, eligible: eligible}
	}
}

func (c *executionCoverage) finishTool(refs map[string]string) Tool {
	return ToolFunc{Def: ToolDefinition{
		Name: "finish_resource_check", Source: "engine-context", ReadOnly: true,
		Description: "记录已检查目标的结论。提交同一目标的有效证据 ID。若存在未完成、部分或失败的检查，将 status 设为 incomplete。",
		InputSchema: []byte(`{"type":"object","properties":{"resource_ref":{"type":"string"},"status":{"type":"string","enum":["complete","incomplete"]},"evidence_ids":{"type":"array","items":{"type":"string"},"maxItems":64}},"required":["resource_ref","status","evidence_ids"],"additionalProperties":false}`),
	}, Fn: func(_ context.Context, args map[string]any) (ToolResult, error) {
		ref, _ := args["resource_ref"].(string)
		status, _ := args["status"].(string)
		refsRaw, _ := args["evidence_ids"].([]any)
		c.mu.Lock()
		defer c.mu.Unlock()
		target := c.byID[refs[ref]]
		if target == nil {
			return ToolResult{}, ErrToolDenied
		}
		var ids []string
		for _, raw := range refsRaw {
			id, _ := raw.(string)
			eligible, ok := target.observations[id]
			if strings.TrimSpace(id) == "" || !ok || status == "complete" && !eligible {
				return ToolResult{}, fmt.Errorf("%w: cite evidence for this target and completion status", ErrToolInvalid)
			}
			ids = append(ids, id)
		}
		if status == "complete" {
			if len(ids) == 0 || target.Status != "running" {
				return ToolResult{}, fmt.Errorf("%w: target requires a completed resource observation", ErrToolInvalid)
			}
			for _, acquisition := range target.latestCalls {
				if !acquisition.eligible {
					return ToolResult{}, fmt.Errorf("%w: the target still contains incomplete acquisitions", ErrToolInvalid)
				}
			}
			target.Status, target.ErrorCode = "succeeded", ""
		} else {
			target.Status, target.ErrorCode = "failed", "check_incomplete"
		}
		target.EvidenceIDs = ids
		return ToolResult{Output: map[string]any{"resource_ref": ref, "status": target.Status}}, nil
	}}
}

func (c *executionCoverage) snapshot(cancelled, requireExplicitCompletion bool) []TargetExecutionState {
	c.mu.Lock()
	defer c.mu.Unlock()
	states := make([]TargetExecutionState, 0, len(c.targets))
	for _, target := range c.targets {
		state := target.TargetExecutionState
		switch state.Status {
		case "pending":
			state.Status, state.ErrorCode = "not_checked", "not_checked"
			if cancelled {
				state.Status, state.ErrorCode = "cancelled", "cancelled"
			}
		case "context_loaded":
			if cancelled {
				state.Status, state.ErrorCode = "cancelled", "cancelled"
			} else if requireExplicitCompletion {
				state.Status, state.ErrorCode = "failed", "outcome_not_recorded"
			}
		case "running":
			if cancelled {
				state.Status, state.ErrorCode = "cancelled", "cancelled"
			} else if !requireExplicitCompletion && hasCompleteObservation(target.observations) {
				state.Status, state.ErrorCode = "observed", ""
			} else {
				state.Status, state.ErrorCode = "failed", "outcome_not_recorded"
			}
		}
		if len(state.EvidenceIDs) == 0 {
			for id := range target.observations {
				if id != "" {
					state.EvidenceIDs = append(state.EvidenceIDs, id)
				}
			}
			slices.Sort(state.EvidenceIDs)
		}
		states = append(states, state)
	}
	return states
}

func hasCompleteObservation(observations map[string]bool) bool {
	for _, complete := range observations {
		if complete {
			return true
		}
	}
	return false
}
