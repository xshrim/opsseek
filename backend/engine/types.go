// Package engine provides the shared execution contract for AI-powered
// features. Provider and resource resolution stays outside this package.
package engine

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/adk/v2/model"
)

// Purpose mirrors llm.Purpose without coupling the execution package to the
// provider implementation.
type Purpose string

const (
	PurposeGeneral    Purpose = "general"
	PurposeDiagnosis  Purpose = "diagnosis"
	PurposeInspection Purpose = "inspection"
	PurposeWorkflow   Purpose = "workflow"
)

type Profile string

const (
	ProfileInteractive Profile = "interactive"
	ProfileDiagnosis   Profile = "diagnosis"
	ProfileSkill       Profile = "skill"
	ProfileInspection  Profile = "inspection"
	ProfileWorkflow    Profile = "workflow"
)

type Status string

const (
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
)

var (
	ErrRunnerUnavailable = errors.New("Engine runner is unavailable")
	ErrInvalidRequest    = errors.New("Engine request is invalid")
	ErrAlreadyRunning    = errors.New("Engine execution is already queued or running")
)

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }
func (e *ValidationError) Unwrap() error { return ErrInvalidRequest }

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type BindingOptions map[string][]TargetBinding

type TargetBinding struct {
	Locator      map[string]any
	Applications []string
}

func (b *TargetBinding) merge(other TargetBinding) bool {
	if (len(b.Locator) > 0 || len(other.Locator) > 0) && !reflect.DeepEqual(b.Locator, other.Locator) {
		return false
	}
	for _, name := range other.Applications {
		if !slices.Contains(b.Applications, name) {
			b.Applications = append(slices.Clone(b.Applications), name)
		}
	}
	return true
}

func newTargetBinding(locator map[string]any, application string) TargetBinding {
	option := TargetBinding{Locator: locator}
	if application != "" {
		option.Applications = []string{application}
	}
	return option
}

func (b BindingOptions) Add(id string, binding map[string]any, application string) {
	option := newTargetBinding(binding, application)
	for i := range b[id] {
		if b[id][i].merge(option) {
			return
		}
	}
	b[id] = append(b[id], option)
}

type ContextRequest struct {
	Targets          *TargetRegistry           `json:"-"`
	BindingOptions   BindingOptions            `json:"-"`
	ResourceIDs      []string                  `json:"resource_ids,omitempty"`
	ResourceBindings map[string]map[string]any `json:"-"`
	KnowledgeBaseIDs []string                  `json:"knowledge_base_ids,omitempty"`
	AllowedKinds     []string                  `json:"-"`
	RestrictKinds    bool                      `json:"-"`
	MetadataOnly     bool                      `json:"-"`
	// DynamicResources enables single-resource resolution after the Agent
	// selects an ID from this server-owned, authorized set.
	DynamicResources bool `json:"-"`
	// TrackTargetStates records loaded context and tool observations without
	// requiring every target to reach a completed check state.
	TrackTargetStates      bool                          `json:"-"`
	InvestigateApplication bool                          `json:"-"`
	ToolCatalog            func(string) []ToolDefinition `json:"-"`
	dynamicResourceCount   int
	registerResources      func([]ContextResource) map[string]any
	dynamicMu              *sync.RWMutex
	coverage               *executionCoverage
}

// ToolDeclaration is the provider-neutral tool contract supplied by an
// optional execution plan. Engine owns invocation, policy and audit; plan
// sources only declare what may be exposed to the model.
type ToolDeclaration struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
}

// ExecutionPlan is the complete, immutable instruction contract for one
// execution. Skill and future plan sources may produce it, but never execute
// it. This keeps the Agent Loop and all model/tool policy in Engine.
type ExecutionPlan struct {
	RestrictTools   bool              `json:"restrict_tools"`
	SourceSkillID   string            `json:"source_skill_id,omitempty"`
	SourceVersionID string            `json:"source_version_id,omitempty"`
	ContentSHA256   string            `json:"-"`
	Name            string            `json:"name"`
	Description     string            `json:"description,omitempty"`
	Instruction     string            `json:"instruction"`
	InputSchema     json.RawMessage   `json:"input_schema,omitempty"`
	OutputSchema    json.RawMessage   `json:"output_schema,omitempty"`
	Tools           []ToolDeclaration `json:"tools,omitempty"`
	Capabilities    []string          `json:"capabilities,omitempty"`
	AllowedTools    []string          `json:"allowed_tools,omitempty"`
	ToolHints       []string          `json:"tool_hints,omitempty"`
}

// PlanResolver resolves an optional plan source. It is deliberately narrower
// than a runner: resolving a plan has no model calls or side effects.
type PlanResolver interface {
	ResolvePlan(context.Context, string, string, string) (ExecutionPlan, error)
}

// BuiltinPlanResolver resolves a trusted platform skill by its stable package
// identifier. Automatic activation is deliberately unavailable to user skills.
type BuiltinPlanResolver interface {
	ResolveBuiltinPlan(context.Context, string, string) (ExecutionPlan, error)
}

type BuiltinPlanVersionResolver interface {
	ResolveBuiltinPlanVersion(context.Context, string, string, string) (ExecutionPlan, error)
}

type SkillSelectionContext struct {
	ResourceIDs    []string
	ObjectKinds    []string
	Purpose        Purpose
	Question       string
	Versions       map[string]string
	Catalog        []BuiltinSkillSummary
	PreviousSkills []SkillActivationReference
}

// SkillActivationReference identifies a built-in skill that was already
// loaded earlier in the same conversation. The next execution may reuse its
// instructions without emitting a second activation action.
type SkillActivationReference struct {
	ID        string
	VersionID string
}

type BuiltinSkillResolver interface {
	ResolveBuiltinSkills(context.Context, string, SkillSelectionContext) ([]BuiltinSkillSummary, []AutomaticSkill, error)
}

type BuiltinSkillSummary struct {
	SkillID           string `json:"skill_id,omitempty"`
	Source            string `json:"source,omitempty"`
	ID                string `json:"id"`
	VersionID         string `json:"version_id"`
	Description       string `json:"description"`
	ApplicableObjects string `json:"applicable_objects"`
	Tags              string `json:"tags"`
}

// AutomaticSkill is a server-owned diagnostic routing decision. It is never
// accepted from the public request payload.
type AutomaticSkill struct {
	SkillID   string
	ID        string
	Reason    string
	VersionID string
	Preload   bool
	Carryover bool
}

type SkillRecommendation struct {
	ID        string `json:"id"`
	VersionID string `json:"version_id,omitempty"`
	Reason    string `json:"reason"`
	Score     int    `json:"score,omitempty"`
}

// Expert is a versioned expert prompt contract. It
// narrows the tools and model capabilities an execution may use; it never
// carries provider credentials or an upstream URL.
type Expert struct {
	ExpertID             string          `json:"expert_id"`
	ExpertVersionID      string          `json:"expert_version_id,omitempty"`
	Revision             int64           `json:"-"`
	ScopeID              string          `json:"scope_id"`
	Name                 string          `json:"name"`
	Version              int             `json:"version"`
	Description          string          `json:"description"`
	Capabilities         []string        `json:"capabilities,omitempty"`
	AllowedTools         []string        `json:"allowed_tools,omitempty"`
	InputSchema          json.RawMessage `json:"input_schema,omitempty"`
	OutputSchema         json.RawMessage `json:"output_schema,omitempty"`
	Enabled              bool            `json:"enabled"`
	SkillBindings        []SkillBinding  `json:"skill_bindings,omitempty"`
	AuxiliaryResourceIDs []string        `json:"auxiliary_resource_ids,omitempty"`
	KnowledgeBaseIDs     []string        `json:"knowledge_base_ids,omitempty"`
}

// SkillBinding pins the exact published skill revision an expert was reviewed
// against. It is a policy reference only; Engine remains the sole executor.
type SkillBinding struct {
	SkillID        string `json:"skill_id"`
	SkillVersionID string `json:"skill_version_id"`
}

// ExpertResolver resolves and authorizes an expert for an execution
// scope. Implementations should return only active, permitted profiles.
type ExpertResolver interface {
	Resolve(context.Context, string, string) (Expert, error)
}

type ExpertVersionResolver interface {
	ResolveVersion(context.Context, string, string, string) (Expert, error)
}

type ExpertGroupMember struct {
	Position       int    `json:"position"`
	Responsibility string `json:"responsibility,omitempty"`
	Expert         Expert `json:"expert"`
}

type ExpertGroup struct {
	GroupID              string              `json:"group_id"`
	ExpertGroupVersionID string              `json:"expert_group_version_id,omitempty"`
	Revision             int64               `json:"-"`
	ScopeID              string              `json:"scope_id"`
	Name                 string              `json:"name"`
	Version              int                 `json:"version"`
	Description          string              `json:"description"`
	AuxiliaryResourceIDs []string            `json:"auxiliary_resource_ids,omitempty"`
	KnowledgeBaseIDs     []string            `json:"knowledge_base_ids,omitempty"`
	Members              []ExpertGroupMember `json:"members"`
}

type ExpertGroupResolver interface {
	ResolveGroup(context.Context, string, string) (ExpertGroup, error)
}

type ExpertGroupVersionResolver interface {
	ResolveGroupVersion(context.Context, string, string, string) (ExpertGroup, error)
}

type Requirements struct {
	Capabilities  []string `json:"capabilities,omitempty"`
	MinContext    int      `json:"min_context,omitempty"`
	StructuredOut bool     `json:"structured_output,omitempty"`
	Streaming     bool     `json:"streaming,omitempty"`
}

type Budget struct {
	MaxIterations  int           `json:"max_iterations,omitempty"`
	MaxToolCalls   int           `json:"max_tool_calls,omitempty"`
	MaxTokens      int64         `json:"max_tokens,omitempty"`
	MaxOutputBytes int           `json:"max_output_bytes,omitempty"`
	Timeout        time.Duration `json:"timeout,omitempty"`
	// NoExecutionTimeout keeps an interactive execution alive until it reaches
	// another budget boundary or is explicitly cancelled.
	NoExecutionTimeout bool `json:"-"`
	// MaxOutputTokens caps one provider response independently from the
	// cumulative execution token budget. Zero lets the selected model decide.
	MaxOutputTokens int `json:"max_output_tokens,omitempty"`
}

func DefaultBudget() Budget {
	// Long-running diagnosis may require many model/tool turns. Keep a finite
	// upper bound, but leave enough time for the execution loop to react to
	// real environment feedback instead of failing after a couple of minutes.
	return Budget{MaxIterations: 100, MaxToolCalls: 100, MaxTokens: 1000000, MaxOutputTokens: 128000, MaxOutputBytes: 64 << 10, Timeout: 30 * time.Minute}
}

type Request struct {
	ExecutionID          string                 `json:"execution_id,omitempty"`
	ActorID              string                 `json:"actor_id,omitempty"`
	ScopeID              string                 `json:"scope_id"`
	Purpose              Purpose                `json:"purpose,omitempty"`
	ProviderID           string                 `json:"provider_id,omitempty"`
	ModelName            string                 `json:"model_name,omitempty"`
	Profile              Profile                `json:"profile"`
	Task                 string                 `json:"task,omitempty"`
	Messages             []Message              `json:"messages,omitempty"`
	Input                map[string]any         `json:"input,omitempty"`
	Context              ContextRequest         `json:"context,omitempty"`
	SkillID              string                 `json:"skill_id,omitempty"`
	SkillVersionID       string                 `json:"skill_version_id,omitempty"`
	AutomaticSkills      []AutomaticSkill       `json:"-"`
	SkillSelection       *SkillSelectionContext `json:"-"`
	ExpertID             string                 `json:"expert_id,omitempty"`
	ExpertVersionID      string                 `json:"expert_version_id,omitempty"`
	ExpertGroupID        string                 `json:"expert_group_id,omitempty"`
	ExpertGroupVersionID string                 `json:"expert_group_version_id,omitempty"`
	WorkflowID           string                 `json:"workflow_id,omitempty"`
	Instruction          string                 `json:"instruction,omitempty"`
	InputSchema          json.RawMessage        `json:"input_schema,omitempty"`
	OutputSchema         json.RawMessage        `json:"output_schema,omitempty"`
	AllowedTools         []string               `json:"allowed_tools,omitempty"`
	RestrictTools        bool                   `json:"restrict_tools,omitempty"`
	Requirements         Requirements           `json:"requirements,omitempty"`
	Budget               Budget                 `json:"budget,omitempty"`
	Stream               bool                   `json:"stream,omitempty"`
	PreferStream         bool                   `json:"-"`

	EventSink       EventSink        `json:"-"`
	ResolvedContext *ResolvedContext `json:"-"`
	ToolGateway     *PolicyGateway   `json:"-"`
	// LocatorHints are server-owned external object locators derived from the
	// selected application's bindings. They are never serialized into prompts.
	LocatorHints           map[string]map[string]any                   `json:"-"`
	ResolvedExpert         *Expert                                     `json:"-"`
	ResolvedExpertGroup    *ExpertGroup                                `json:"-"`
	Investigation          *InvestigationPolicy                        `json:"-"`
	InternalTools          []Tool                                      `json:"-"`
	ObservationSink        func(ToolObservation)                       `json:"-"`
	RecommendSkills        func(ToolObservation) []SkillRecommendation `json:"-"`
	EvidenceSink           EvidenceSink                                `json:"-"`
	RequireEvidenceStorage bool                                        `json:"-"`
	CoveragePolicy         *CoveragePolicy                             `json:"-"`
	// EvidenceReferences are server-supplied evidence from delegated steps of this run.
	EvidenceReferences []EvidenceReference `json:"-"`
	EvidenceAccess     EvidenceAccess      `json:"-"`
	deferCompletion    bool
}

// ToolObservation is emitted after a generic context tool returns. Business
// adapters may turn it into domain evidence without coupling Engine to a
// Connector or Skill package.
type ToolObservation struct {
	Target          string         `json:"-"`
	ExecutionID     string         `json:"execution_id"`
	EvidenceID      string         `json:"evidence_id"`
	Type            string         `json:"type"`
	ToolName        string         `json:"tool_name"`
	ResourceID      string         `json:"resource_id"`
	KnowledgeBaseID string         `json:"knowledge_base_id,omitempty"`
	DocumentID      string         `json:"document_id,omitempty"`
	DocumentTitle   string         `json:"document_title,omitempty"`
	ChunkID         string         `json:"chunk_id,omitempty"`
	SourceURI       string         `json:"source_uri,omitempty"`
	Score           float64        `json:"score,omitempty"`
	PositionStart   int            `json:"position_start,omitempty"`
	PositionEnd     int            `json:"position_end,omitempty"`
	Iteration       int            `json:"iteration,omitempty"`
	CallID          string         `json:"call_id,omitempty"`
	CallSequence    int            `json:"call_sequence,omitempty"`
	Arguments       map[string]any `json:"-"`
	ErrorCode       string         `json:"error_code,omitempty"`
	CollectedAt     time.Time      `json:"collected_at"`
	Status          Status         `json:"status"`
	ObservationID   string         `json:"observation_id,omitempty"`
	Result          ToolResult     `json:"result"`
}

// EvidenceSink persists an execution-scoped observation and returns its stable
// evidence identifier before the next model turn can reference it.
type EvidenceSink func(context.Context, ToolObservation) (string, error)

// EvidenceAccess rechecks all supplied evidence in one authorization operation.
// Results are keyed by evidence ID so callers must explicitly authorize every citation.
type EvidenceAccess func(context.Context, []EvidenceReference) map[string]bool

type EvidenceReference struct {
	Target          string    `json:"-"`
	ExecutionID     string    `json:"execution_id,omitempty"`
	ID              string    `json:"id"`
	Type            string    `json:"type"`
	Source          string    `json:"source"`
	ResourceID      string    `json:"resource_id,omitempty"`
	KnowledgeBaseID string    `json:"knowledge_base_id,omitempty"`
	DocumentID      string    `json:"document_id,omitempty"`
	DocumentTitle   string    `json:"document_title,omitempty"`
	ChunkID         string    `json:"chunk_id,omitempty"`
	SourceURI       string    `json:"source_uri,omitempty"`
	PositionStart   int       `json:"position_start,omitempty"`
	PositionEnd     int       `json:"position_end,omitempty"`
	Score           float64   `json:"score,omitempty"`
	ObservationID   string    `json:"observation_id,omitempty"`
	Status          Status    `json:"status"`
	CollectedAt     time.Time `json:"collected_at"`
	Summary         string    `json:"summary"`
	CallID          string    `json:"call_id,omitempty"`
	CallSequence    int       `json:"call_sequence,omitempty"`
	Partial         bool      `json:"partial,omitempty"`
	ErrorCode       string    `json:"error_code,omitempty"`
}

func (r *Request) Normalize() error {
	if r == nil {
		return &ValidationError{Message: "request is required"}
	}
	r.ExecutionID = strings.TrimSpace(r.ExecutionID)
	r.ActorID = strings.TrimSpace(r.ActorID)
	r.ScopeID = strings.TrimSpace(r.ScopeID)
	r.ProviderID = strings.TrimSpace(r.ProviderID)
	r.ModelName = strings.TrimSpace(r.ModelName)
	r.Task = strings.TrimSpace(r.Task)
	r.SkillID = strings.TrimSpace(r.SkillID)
	r.SkillVersionID = strings.TrimSpace(r.SkillVersionID)
	for index := range r.AutomaticSkills {
		r.AutomaticSkills[index].ID = strings.TrimSpace(r.AutomaticSkills[index].ID)
		r.AutomaticSkills[index].Reason = strings.TrimSpace(r.AutomaticSkills[index].Reason)
		r.AutomaticSkills[index].VersionID = strings.TrimSpace(r.AutomaticSkills[index].VersionID)
		if r.AutomaticSkills[index].ID == "" {
			return &ValidationError{Message: "automatic skill id is required"}
		}
	}
	r.ExpertID = strings.TrimSpace(r.ExpertID)
	r.ExpertVersionID = strings.TrimSpace(r.ExpertVersionID)
	r.ExpertGroupID = strings.TrimSpace(r.ExpertGroupID)
	r.ExpertGroupVersionID = strings.TrimSpace(r.ExpertGroupVersionID)
	r.WorkflowID = strings.TrimSpace(r.WorkflowID)
	if r.ScopeID == "" {
		return &ValidationError{Message: "scope_id is required"}
	}
	if r.ExpertID != "" && r.ExpertGroupID != "" {
		return &ValidationError{Message: "expert_id and expert_group_id are mutually exclusive"}
	}
	if r.Profile == "" {
		r.Profile = ProfileInteractive
	}
	if r.Purpose == "" {
		r.Purpose = PurposeGeneral
	}
	switch r.Purpose {
	case PurposeGeneral, PurposeDiagnosis, PurposeInspection, PurposeWorkflow:
	default:
		return &ValidationError{Message: "purpose is unsupported"}
	}
	switch r.Profile {
	case ProfileInteractive, ProfileDiagnosis, ProfileSkill, ProfileInspection, ProfileWorkflow:
	default:
		return &ValidationError{Message: "profile is unsupported"}
	}
	if r.Task == "" && len(r.Messages) == 0 {
		return &ValidationError{Message: "task or messages is required"}
	}
	r.Budget.setDefaults()
	if r.Budget.Timeout > 30*time.Minute {
		return &ValidationError{Message: "timeout must not exceed 30 minutes"}
	}
	return nil
}

type Event struct {
	Sequence    int64          `json:"sequence"`
	ExecutionID string         `json:"execution_id"`
	ScopeID     string         `json:"-"`
	ActorID     string         `json:"-"`
	Type        string         `json:"type"`
	Status      Status         `json:"status,omitempty"`
	Timestamp   time.Time      `json:"timestamp"`
	Payload     map[string]any `json:"payload,omitempty"`
}

// EventContextCompacted marks a context-window compaction boundary. It is a
// lifecycle event, not a tool invocation, and does not affect tool budgets.
const EventContextCompacted = "context.compacted"

type EventSink func(Event) error

type Result struct {
	Investigations     []InvestigationUsage   `json:"-"`
	ExecutionID        string                 `json:"execution_id"`
	Status             Status                 `json:"status"`
	Output             string                 `json:"output,omitempty"`
	PromptTokens       int64                  `json:"prompt_tokens,omitempty"`
	CompletionTokens   int64                  `json:"completion_tokens,omitempty"`
	Estimated          bool                   `json:"estimated,omitempty"`
	TotalTokens        int64                  `json:"total_tokens,omitempty"`
	ToolCallCount      int                    `json:"tool_call_count,omitempty"`
	TargetStates       []TargetExecutionState `json:"target_states,omitempty"`
	Evidence           []EvidenceReference    `json:"evidence,omitempty"`
	CitedEvidenceIDs   []string               `json:"cited_evidence_ids,omitempty"`
	EvidenceIncomplete bool                   `json:"evidence_incomplete,omitempty"`
	Coverage           CoverageReport         `json:"coverage,omitempty"`
	ErrorCode          string                 `json:"error_code,omitempty"`
	ErrorMessage       string                 `json:"error_message,omitempty"`
}

// CoveragePolicy describes the minimum collection contract for one execution.
// It reports gaps without turning every partial investigation into a runtime
// failure. Domain adapters decide whether a reported gap is acceptable.
type CoveragePolicy struct {
	RequireEvidence   bool
	RequireAllTargets bool
}

type CoverageReport struct {
	Complete        bool     `json:"complete"`
	TargetCount     int      `json:"target_count"`
	ObservedTargets int      `json:"observed_targets"`
	EvidenceCount   int      `json:"evidence_count"`
	MissingTargets  []string `json:"missing_targets,omitempty"`
}

type TargetExecutionState struct {
	ResourceID  string   `json:"resource_id"`
	Targets     []string `json:"targets,omitempty"`
	Status      string   `json:"status"`
	ToolCalls   int      `json:"tool_calls"`
	ErrorCode   string   `json:"error_code,omitempty"`
	EvidenceIDs []string `json:"evidence_ids,omitempty"`
}

type Runner interface {
	Run(context.Context, Request) (Result, error)
}

type StreamingRunner interface {
	RunStream(context.Context, Request, EventSink) (Result, error)
}

type Engine interface {
	Name() string
	Execute(context.Context, Request) (Result, error)
	Stream(context.Context, Request) (<-chan Event, error)
	Cancel(context.Context, string) error
}

// ExecutionAdmission reserves one local slot for a complete execution tree.
// Nested calls using the returned context reuse the same runtime permit.
type ExecutionAdmission interface {
	AcquireExecution(context.Context) (context.Context, func(), error)
}

// ModelBuildResult is the provider-independent model handle consumed by the
// generic AgentRunner. Provider resolution and credential loading remain in
// the llm package; the execution runtime only receives a model client and
// the capabilities of the selected model.
type ModelBuildResult struct {
	Client              model.LLM
	ProviderID          string
	ProviderName        string
	ProviderRevision    time.Time
	ModelName           string
	Capabilities        []string
	ContextWindowTokens int
	MaxOutputTokens     int
	// Temperature is the selected provider model's generation parameter. It is
	// applied to every model request by the runner instead of being left only
	// in the resource configuration.
	Temperature float64
}

// ModelBuilder resolves an Provider and model for one execution. Keeping
// this as a small function avoids coupling the execution package to the
// provider/resource persistence implementation.
type ModelBuilder func(context.Context, string, string, string, Purpose) (ModelBuildResult, error)
