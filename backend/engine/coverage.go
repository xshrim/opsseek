package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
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

type trackedTarget struct {
	TargetExecutionState
	canRead      bool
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
	byKey   map[string]*trackedTarget
}

func newExecutionCoverage() *executionCoverage {
	return &executionCoverage{byKey: make(map[string]*trackedTarget)}
}

// Registry registration takes the registry lock before the coverage lock.
func (c *executionCoverage) needsApplicationRead(registry *TargetRegistry) bool {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	pending := false
	for _, binding := range registry.ordered {
		if len(binding.Applications) == 0 {
			continue
		}
		target := c.byKey[binding.key]
		if target == nil {
			continue
		}
		if hasCompleteObservation(target.observations) {
			return false
		}
		if target.canRead && (target.Status == "pending" || target.Status == "context_loaded") {
			pending = true
		}
	}
	return pending
}

func (c *executionCoverage) add(id, key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	target := &trackedTarget{
		TargetExecutionState: TargetExecutionState{ResourceID: id, Targets: []string{key}, Status: "pending"},
		observations:         make(map[string]bool), latestCalls: make(map[checkOperation]checkAcquisition),
	}
	c.targets = append(c.targets, target)
	c.byKey[key] = target
}

func (c *executionCoverage) loadFailed(key string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	target := c.byKey[key]
	_, code := acquisitionFailure(err)
	target.Status, target.ErrorCode = "failed", code
	if code == "forbidden" || code == "cancelled" {
		target.Status = code
	}
}

func (c *executionCoverage) setCandidate(key string, canRead bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if target := c.byKey[key]; target != nil && target.Status == "pending" {
		target.canRead = canRead
	}
}

func (c *executionCoverage) loaded(key string, canRead bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if target := c.byKey[key]; target != nil && (target.Status == "pending" || target.Status == "failed" || target.Status == "forbidden" || target.Status == "context_loaded") {
		target.Status, target.ErrorCode = "context_loaded", ""
		target.canRead = canRead
	}
}

func (c *executionCoverage) observe(observation ToolObservation) {
	c.mu.Lock()
	defer c.mu.Unlock()
	target := c.byKey[observation.Target]
	if target == nil || target.ResourceID != observation.ResourceID {
		return
	}
	target.Status, target.ErrorCode, target.EvidenceIDs = "running", "", nil
	if observation.ErrorCode == "forbidden" || observation.ErrorCode == "cancelled" {
		target.Status, target.ErrorCode = observation.ErrorCode, observation.ErrorCode
	}
	target.ToolCalls++
	eligible := observation.EvidenceID != "" && observation.Status == StatusSucceeded && !observation.Result.Truncated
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

func (c *executionCoverage) finishTool() Tool {
	return ToolFunc{Def: ToolDefinition{
		Name: "finish_resource_check", Source: "engine-context", ReadOnly: true,
		Description: "记录已检查目标的结论。系统自动关联该目标的采集记录。若存在未完成、部分或失败的检查，将 status 设为 incomplete。",
		InputSchema: []byte(`{"type":"object","properties":{"targets":{"type":"array","minItems":1,"maxItems":1,"items":{"type":"string","maxLength":40}},"status":{"type":"string","enum":["complete","incomplete"]}},"required":["targets","status"],"additionalProperties":false}`),
	}, Fn: func(_ context.Context, args map[string]any) (ToolResult, error) {
		key, err := singleTarget(args)
		if err != nil {
			return ToolResult{}, err
		}
		status, _ := args["status"].(string)
		if len(args) != 2 || status != "complete" && status != "incomplete" {
			return ToolResult{}, ErrToolInvalid
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		target := c.byKey[key]
		if target == nil {
			return ToolResult{}, ErrUnknownTarget
		}
		if status == "complete" {
			if !hasCompleteObservation(target.observations) || target.Status != "running" {
				return ToolResult{}, fmt.Errorf("%w: target requires a completed resource observation", ErrToolInvalid)
			}
			for _, acquisition := range target.latestCalls {
				if !acquisition.eligible {
					return ToolResult{}, fmt.Errorf("%w: the target still contains incomplete acquisitions", ErrToolInvalid)
				}
			}
			target.Status, target.ErrorCode = "succeeded", ""
		} else if target.ErrorCode == "" {
			target.Status, target.ErrorCode = "failed", "check_incomplete"
		}
		return ToolResult{Output: map[string]any{"targets": []string{key}, "status": target.Status}}, nil
	}}
}

func (c *executionCoverage) snapshot(cancelled, requireExplicitCompletion bool) []TargetExecutionState {
	c.mu.Lock()
	defer c.mu.Unlock()
	states := make([]TargetExecutionState, 0, len(c.targets))
	byResource := make(map[string]int)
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
		for id, complete := range target.observations {
			if id != "" && (state.Status != "succeeded" || complete) {
				state.EvidenceIDs = append(state.EvidenceIDs, id)
			}
		}
		// Checkpoints and retries operate on resources, not individual bindings.
		if i, ok := byResource[state.ResourceID]; ok {
			combined := &states[i]
			combined.Targets = append(combined.Targets, state.Targets...)
			combined.ToolCalls += state.ToolCalls
			combined.EvidenceIDs = append(combined.EvidenceIDs, state.EvidenceIDs...)
			if coveragePriority(state.Status) > coveragePriority(combined.Status) {
				combined.Status, combined.ErrorCode = state.Status, state.ErrorCode
			}
			continue
		}
		byResource[state.ResourceID] = len(states)
		states = append(states, state)
	}
	for _, state := range states {
		slices.Sort(state.EvidenceIDs)
	}
	return states
}

func coveragePriority(status string) int {
	switch status {
	case "forbidden":
		return 5
	case "cancelled":
		return 4
	case "failed":
		return 3
	case "not_checked":
		return 2
	case "context_loaded":
		return 1
	default:
		return 0
	}
}

func hasCompleteObservation(observations map[string]bool) bool {
	for _, complete := range observations {
		if complete {
			return true
		}
	}
	return false
}
