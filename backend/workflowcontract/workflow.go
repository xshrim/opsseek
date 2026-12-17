package workflowcontract

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

var (
	ErrInvalid = errors.New("workflow is invalid")
	ErrCycle   = errors.New("workflow contains a cycle")
)

type Definition struct {
	Version int    `json:"version"`
	Nodes   []Node `json:"nodes"`
	Edges   []Edge `json:"edges"`
	Enabled bool   `json:"enabled"`
}

type Node struct {
	ID             string         `json:"id"`
	Type           string         `json:"type"`
	Name           string         `json:"name"`
	Config         map[string]any `json:"config,omitempty"`
	Retry          RetryPolicy    `json:"retry,omitempty"`
	TimeoutSeconds int            `json:"timeout_seconds,omitempty"`
}

type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type RetryPolicy struct {
	MaxAttempts int `json:"max_attempts,omitempty"`
	BackoffSecs int `json:"backoff_seconds,omitempty"`
}

func Parse(config map[string]any) (Definition, error) {
	raw, err := json.Marshal(config)
	if err != nil {
		return Definition{}, fmt.Errorf("%w: config is not JSON", ErrInvalid)
	}
	var definition Definition
	if err := json.Unmarshal(raw, &definition); err != nil {
		return Definition{}, fmt.Errorf("%w: config cannot be decoded", ErrInvalid)
	}
	return definition, nil
}

func (d Definition) Validate() ([]string, error) {
	if d.Version < 1 || len(d.Nodes) == 0 {
		return nil, fmt.Errorf("%w: positive version and at least one node are required", ErrInvalid)
	}
	nodes := make(map[string]Node, len(d.Nodes))
	for _, node := range d.Nodes {
		id := strings.TrimSpace(node.ID)
		if id == "" || strings.TrimSpace(node.Name) == "" {
			return nil, fmt.Errorf("%w: node id and name are required", ErrInvalid)
		}
		if !validNodeType(node.Type) {
			return nil, fmt.Errorf("%w: unsupported node type %q", ErrInvalid, node.Type)
		}
		if _, exists := nodes[id]; exists {
			return nil, fmt.Errorf("%w: duplicate node id %q", ErrInvalid, id)
		}
		if node.TimeoutSeconds < 0 || node.TimeoutSeconds > 3600 {
			return nil, fmt.Errorf("%w: node %q timeout is out of range", ErrInvalid, id)
		}
		if node.Retry.MaxAttempts < 0 || node.Retry.MaxAttempts > 10 || node.Retry.BackoffSecs < 0 || node.Retry.BackoffSecs > 3600 {
			return nil, fmt.Errorf("%w: node %q retry policy is out of range", ErrInvalid, id)
		}
		nodes[id] = node
	}
	children := make(map[string][]string, len(nodes))
	parents := make(map[string][]string, len(nodes))
	for _, edge := range d.Edges {
		from, to := strings.TrimSpace(edge.From), strings.TrimSpace(edge.To)
		if from == "" || to == "" || from == to {
			return nil, fmt.Errorf("%w: edge endpoints are invalid", ErrInvalid)
		}
		if _, ok := nodes[from]; !ok {
			return nil, fmt.Errorf("%w: edge references unknown node %q", ErrInvalid, from)
		}
		if _, ok := nodes[to]; !ok {
			return nil, fmt.Errorf("%w: edge references unknown node %q", ErrInvalid, to)
		}
		children[from] = append(children[from], to)
		parents[to] = append(parents[to], from)
	}
	order, err := topologicalOrder(nodes, children)
	if err != nil {
		return nil, err
	}
	ancestors := make(map[string]map[string]struct{}, len(nodes))
	for _, id := range order {
		ancestors[id] = make(map[string]struct{})
		for _, parent := range parents[id] {
			ancestors[id][parent] = struct{}{}
			for ancestor := range ancestors[parent] {
				ancestors[id][ancestor] = struct{}{}
			}
		}
		if err := validateReferences(nodes[id].Config, nodes, ancestors[id]); err != nil {
			return nil, fmt.Errorf("%w: node %q config: %v", ErrInvalid, id, err)
		}
	}
	return order, nil
}

func ResolveReferences(config map[string]any, outputs map[string]any) (map[string]any, error) {
	if config == nil {
		return map[string]any{}, nil
	}
	resolved, err := resolveValue(config, outputs)
	if err != nil {
		return nil, err
	}
	result, ok := resolved.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: node config is not an object", ErrInvalid)
	}
	return result, nil
}

func validNodeType(value string) bool {
	switch value {
	case "agent", "skill", "tool", "retrieval", "parallel", "approval":
		return true
	default:
		return false
	}
}

func topologicalOrder(nodes map[string]Node, children map[string][]string) ([]string, error) {
	indegree := make(map[string]int, len(nodes))
	for id := range nodes {
		indegree[id] = 0
	}
	for _, targets := range children {
		for _, target := range targets {
			indegree[target]++
		}
	}
	ready := make([]string, 0, len(nodes))
	for id, degree := range indegree {
		if degree == 0 {
			ready = append(ready, id)
		}
	}
	sort.Strings(ready)
	order := make([]string, 0, len(nodes))
	for len(ready) > 0 {
		id := ready[0]
		ready = ready[1:]
		order = append(order, id)
		targets := append([]string(nil), children[id]...)
		sort.Strings(targets)
		for _, target := range targets {
			indegree[target]--
			if indegree[target] == 0 {
				ready = append(ready, target)
			}
		}
		sort.Strings(ready)
	}
	if len(order) != len(nodes) {
		return nil, ErrCycle
	}
	return order, nil
}

func validateReferences(value any, nodes map[string]Node, ancestors map[string]struct{}) error {
	switch current := value.(type) {
	case map[string]any:
		if raw, isReference := current["$ref"]; isReference {
			if len(current) != 1 {
				return fmt.Errorf("output reference object must only contain $ref")
			}
			nodeID, _, err := parseReference(raw)
			if err != nil {
				return err
			}
			if _, ok := nodes[nodeID]; !ok {
				return fmt.Errorf("output reference names unknown node %q", nodeID)
			}
			if _, ok := ancestors[nodeID]; !ok {
				return fmt.Errorf("output reference node %q must be an upstream dependency", nodeID)
			}
			return nil
		}
		for _, child := range current {
			if err := validateReferences(child, nodes, ancestors); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range current {
			if err := validateReferences(child, nodes, ancestors); err != nil {
				return err
			}
		}
	}
	return nil
}

func resolveValue(value any, outputs map[string]any) (any, error) {
	switch current := value.(type) {
	case map[string]any:
		if raw, isReference := current["$ref"]; isReference {
			if len(current) != 1 {
				return nil, fmt.Errorf("%w: output reference object must only contain $ref", ErrInvalid)
			}
			nodeID, path, err := parseReference(raw)
			if err != nil {
				return nil, err
			}
			result, ok := outputs[nodeID]
			if !ok {
				return nil, fmt.Errorf("%w: output from node %q is unavailable", ErrInvalid, nodeID)
			}
			return resolvePath(result, path)
		}
		resolved := make(map[string]any, len(current))
		for key, child := range current {
			item, err := resolveValue(child, outputs)
			if err != nil {
				return nil, err
			}
			resolved[key] = item
		}
		return resolved, nil
	case []any:
		resolved := make([]any, len(current))
		for index, child := range current {
			item, err := resolveValue(child, outputs)
			if err != nil {
				return nil, err
			}
			resolved[index] = item
		}
		return resolved, nil
	default:
		return value, nil
	}
}

func parseReference(value any) (string, []any, error) {
	reference, ok := value.(map[string]any)
	if !ok {
		return "", nil, fmt.Errorf("%w: $ref must contain node and optional path", ErrInvalid)
	}
	nodeID, ok := reference["node"].(string)
	if !ok || strings.TrimSpace(nodeID) == "" {
		return "", nil, fmt.Errorf("%w: $ref.node is required", ErrInvalid)
	}
	for key := range reference {
		if key != "node" && key != "path" {
			return "", nil, fmt.Errorf("%w: unsupported $ref field %q", ErrInvalid, key)
		}
	}
	var path []any
	if raw, exists := reference["path"]; exists {
		segments, ok := raw.([]any)
		if !ok {
			return "", nil, fmt.Errorf("%w: $ref.path must be an array", ErrInvalid)
		}
		for _, segment := range segments {
			switch item := segment.(type) {
			case string:
				path = append(path, item)
			case float64:
				if item < 0 || item != float64(int(item)) {
					return "", nil, fmt.Errorf("%w: $ref path index must be a non-negative integer", ErrInvalid)
				}
				path = append(path, int(item))
			default:
				return "", nil, fmt.Errorf("%w: $ref path segments must be strings or indexes", ErrInvalid)
			}
		}
	}
	return nodeID, path, nil
}

func resolvePath(value any, path []any) (any, error) {
	for _, segment := range path {
		switch key := segment.(type) {
		case string:
			object, ok := value.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%w: output path key %q does not address an object", ErrInvalid, key)
			}
			var exists bool
			value, exists = object[key]
			if !exists {
				return nil, fmt.Errorf("%w: output path key %q is missing", ErrInvalid, key)
			}
		case int:
			array, ok := value.([]any)
			if !ok || key >= len(array) {
				return nil, fmt.Errorf("%w: output path index %d is out of range", ErrInvalid, key)
			}
			value = array[key]
		}
	}
	return value, nil
}
