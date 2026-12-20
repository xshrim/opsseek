package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"opsseek/backend/workflowcontract"
)

// WorkflowNodeType identifies the bounded operations that can appear in a
// persisted Engine workflow. Implementations execute the node through the
// normal Engine, Tool Gateway and approval boundaries.
type WorkflowNodeType string

const (
	WorkflowNodeAgent     WorkflowNodeType = "agent"
	WorkflowNodeSkill     WorkflowNodeType = "skill"
	WorkflowNodeTool      WorkflowNodeType = "tool"
	WorkflowNodeRetrieval WorkflowNodeType = "retrieval"
	WorkflowNodeParallel  WorkflowNodeType = "parallel"
	WorkflowNodeApproval  WorkflowNodeType = "approval"
)

// Workflow is a scope-owned, versioned DAG. Nodes are immutable once an
// execution starts; edits create a new version at the resource layer.
type Workflow struct {
	ID          string         `json:"id"`
	ScopeID     string         `json:"scope_id"`
	Name        string         `json:"name"`
	Version     int            `json:"version"`
	Description string         `json:"description,omitempty"`
	Nodes       []WorkflowNode `json:"nodes"`
	Edges       []WorkflowEdge `json:"edges"`
	Enabled     bool           `json:"enabled"`
}

// WorkflowFromResource converts the generic Resource config into the typed
// workflow contract and performs the same validation used before execution.
func WorkflowFromResource(id, scopeID, name string, config map[string]any) (Workflow, error) {
	raw, err := json.Marshal(config)
	if err != nil {
		return Workflow{}, fmt.Errorf("%w: workflow config is not JSON", ErrWorkflowInvalid)
	}
	var workflow Workflow
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&workflow); err != nil {
		return Workflow{}, fmt.Errorf("%w: workflow config is invalid", ErrWorkflowInvalid)
	}
	workflow.ID, workflow.ScopeID, workflow.Name = strings.TrimSpace(id), strings.TrimSpace(scopeID), strings.TrimSpace(name)
	if err := workflow.Validate(); err != nil {
		return Workflow{}, err
	}
	return workflow, nil
}

// ValidateWorkflowConfig validates a resource config before it has resource
// metadata available. Resource services use this to reject cyclic graphs at
// write time instead of waiting until the first run.
func ValidateWorkflowConfig(config map[string]any) error {
	_, err := WorkflowFromResource("workflow", "scope", "workflow", config)
	return err
}

type WorkflowNode struct {
	attempt     int
	path        string
	ID          string           `json:"id"`
	Type        WorkflowNodeType `json:"type"`
	Name        string           `json:"name"`
	Config      map[string]any   `json:"config,omitempty"`
	Retry       RetryPolicy      `json:"retry,omitempty"`
	TimeoutSecs int              `json:"timeout_seconds,omitempty"`
}

type WorkflowEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type RetryPolicy struct {
	MaxAttempts int `json:"max_attempts,omitempty"`
	BackoffSecs int `json:"backoff_seconds,omitempty"`
}

var (
	ErrWorkflowInvalid = errors.New("workflow is invalid")
	ErrWorkflowCycle   = errors.New("workflow contains a cycle")
)

// Validate checks all structural invariants before a workflow can be stored
// or executed. It deliberately does not interpret node-specific config.
func (w Workflow) Validate() error {
	if strings.TrimSpace(w.ID) == "" || strings.TrimSpace(w.ScopeID) == "" || strings.TrimSpace(w.Name) == "" {
		return fmt.Errorf("%w: id, scope_id and name are required", ErrWorkflowInvalid)
	}
	_, err := w.Order()
	return err
}

func (w Workflow) Order() ([]WorkflowNode, error) {
	definition := workflowcontract.Definition{Version: w.Version, Enabled: w.Enabled}
	definition.Nodes = make([]workflowcontract.Node, 0, len(w.Nodes))
	for _, node := range w.Nodes {
		definition.Nodes = append(definition.Nodes, workflowcontract.Node{ID: node.ID, Type: string(node.Type), Name: node.Name, Config: node.Config, Retry: workflowcontract.RetryPolicy(node.Retry), TimeoutSeconds: node.TimeoutSecs})
	}
	for _, edge := range w.Edges {
		definition.Edges = append(definition.Edges, workflowcontract.Edge{From: edge.From, To: edge.To})
	}
	ids, err := definition.Validate()
	if err != nil {
		if errors.Is(err, workflowcontract.ErrCycle) {
			return nil, fmt.Errorf("%w: %v", ErrWorkflowCycle, err)
		}
		return nil, fmt.Errorf("%w: %v", ErrWorkflowInvalid, err)
	}
	nodes := make(map[string]WorkflowNode, len(w.Nodes))
	for _, node := range w.Nodes {
		nodes[node.ID] = node
	}
	order := make([]WorkflowNode, 0, len(ids))
	for _, id := range ids {
		order = append(order, nodes[id])
	}
	return order, nil
}

type WorkflowRunStatus string

const (
	WorkflowRunPending         WorkflowRunStatus = "pending"
	WorkflowRunQueued          WorkflowRunStatus = "queued"
	WorkflowRunRunning         WorkflowRunStatus = "running"
	WorkflowRunWaitingApproval WorkflowRunStatus = "waiting_approval"
	WorkflowRunSucceeded       WorkflowRunStatus = "succeeded"
	WorkflowRunFailed          WorkflowRunStatus = "failed"
	WorkflowRunCancelled       WorkflowRunStatus = "cancelled"
)

func validWorkflowTransition(from, to WorkflowRunStatus) bool {
	if from == to {
		return true
	}
	switch from {
	case WorkflowRunPending, WorkflowRunQueued:
		return to == WorkflowRunQueued || to == WorkflowRunRunning || to == WorkflowRunCancelled
	case WorkflowRunRunning:
		return to == WorkflowRunWaitingApproval || to == WorkflowRunSucceeded || to == WorkflowRunFailed || to == WorkflowRunCancelled
	case WorkflowRunWaitingApproval:
		return to == WorkflowRunQueued || to == WorkflowRunRunning || to == WorkflowRunFailed || to == WorkflowRunCancelled
	default:
		return false
	}
}

// WorkflowRun tracks resumable execution state. State transitions are kept
// explicit so persistence layers can reject stale or invalid updates.
type WorkflowRun struct {
	ID              string            `json:"id"`
	WorkflowID      string            `json:"workflow_id"`
	WorkflowVersion int               `json:"workflow_version"`
	ExecutionID     string            `json:"execution_id"`
	ScopeID         string            `json:"scope_id"`
	CreatedBy       string            `json:"created_by,omitempty"`
	Status          WorkflowRunStatus `json:"status"`
	CurrentNodeID   string            `json:"current_node_id,omitempty"`
	Attempt         int               `json:"attempt"`
	ErrorCode       string            `json:"error_code,omitempty"`
	ErrorMessage    string            `json:"error_message,omitempty"`
	Input           map[string]any    `json:"input,omitempty"`
	State           map[string]any    `json:"state,omitempty"`
	CreatedAt       time.Time         `json:"created_at,omitempty"`
	UpdatedAt       time.Time         `json:"updated_at,omitempty"`
	CompletedAt     *time.Time        `json:"completed_at,omitempty"`
}

func (r WorkflowRun) Transition(to WorkflowRunStatus) (WorkflowRun, error) {
	if !validWorkflowTransition(r.Status, to) {
		return r, fmt.Errorf("%w: cannot transition from %s to %s", ErrWorkflowInvalid, r.Status, to)
	}
	r.Status = to
	return r, nil
}
