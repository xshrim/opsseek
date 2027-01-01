package engine

import (
	"slices"
	"sync"
)

type trackedTarget struct {
	TargetExecutionState
	canRead      bool
	observations map[string]bool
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
		observations:         make(map[string]bool),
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
	ref := EvidenceReference{ID: observation.EvidenceID, Status: observation.Status, Partial: observation.Result.Truncated, Type: observation.Type, KnowledgeBaseID: observation.KnowledgeBaseID}
	if target == nil || target.ResourceID != observation.ResourceID || ref.isKnowledge() {
		return
	}
	target.Status, target.ErrorCode, target.EvidenceIDs = "running", "", nil
	if observation.ErrorCode == "forbidden" || observation.ErrorCode == "cancelled" {
		target.Status, target.ErrorCode = observation.ErrorCode, observation.ErrorCode
	}
	target.ToolCalls++
	target.observations[observation.EvidenceID] = ref.Complete()
}

func (c *executionCoverage) snapshot(cancelled bool) []TargetExecutionState {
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
			}
		case "running":
			if cancelled {
				state.Status, state.ErrorCode = "cancelled", "cancelled"
			} else if hasCompleteObservation(target.observations) {
				state.Status, state.ErrorCode = "observed", ""
			} else {
				state.Status, state.ErrorCode = "failed", "outcome_not_recorded"
			}
		}
		for id := range target.observations {
			if id != "" {
				state.EvidenceIDs = append(state.EvidenceIDs, id)
			}
		}
		// Preserve observations when other bindings for this resource were unused.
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
	case "observed":
		return 2
	case "not_checked":
		return 0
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
