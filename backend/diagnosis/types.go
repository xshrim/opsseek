package diagnosis

import (
	"encoding/json"
	"time"
)

type Status string

const (
	StatusQueued     Status = "queued"
	StatusPlanning   Status = "planning"
	StatusCollecting Status = "collecting"
	StatusAnalyzing  Status = "analyzing"
	StatusSucceeded  Status = "succeeded"
	StatusFailed     Status = "failed"
	StatusCancelled  Status = "cancelled"
)

type Session struct {
	Collaboration      int             `json:"collaboration"`
	ID                 string          `json:"id"`
	ScopeID            string          `json:"scope_id"`
	ApplicationID      string          `json:"application_id,omitempty"`
	ApplicationIDs     []string        `json:"application_ids,omitempty"`
	ProviderID         string          `json:"provider_id,omitempty"`
	ModelName          string          `json:"model_name,omitempty"`
	Title              string          `json:"title"`
	ErrorCode          string          `json:"error_code"`
	ErrorMessage       string          `json:"error_message"`
	ActorUserID        *string         `json:"actor_user_id,omitempty"`
	ScopeShared        bool            `json:"scope_shared"`
	Status             Status          `json:"status"`
	StartedAt          time.Time       `json:"started_at"`
	CompletedAt        *time.Time      `json:"completed_at,omitempty"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
	ApplicationContext json.RawMessage `json:"-"`
	SkillSnapshot      json.RawMessage `json:"-"`
}

type Target struct {
	SessionID  string    `json:"session_id"`
	ResourceID string    `json:"resource_id"`
	CreatedAt  time.Time `json:"created_at"`
}

type Message struct {
	ID                        string       `json:"id"`
	SessionID                 string       `json:"session_id"`
	Role                      string       `json:"role"`
	Content                   string       `json:"content"`
	SkillID                   string       `json:"skill_id,omitempty"`
	SkillVersionID            string       `json:"skill_version_id,omitempty"`
	SkillVersionDefault       bool         `json:"skill_version_default,omitempty"`
	ExpertVersionDefault      bool         `json:"expert_version_default,omitempty"`
	ExpertGroupVersionDefault bool         `json:"expert_group_version_default,omitempty"`
	ExpertID                  string       `json:"expert_id,omitempty"`
	ExpertVersionID           string       `json:"expert_version_id,omitempty"`
	ExpertGroupID             string       `json:"expert_group_id,omitempty"`
	ExpertGroupVersionID      string       `json:"expert_group_version_id,omitempty"`
	Links                     []string     `json:"links,omitempty"`
	Attachments               []Attachment `json:"attachments,omitempty"`
	CreatedAt                 time.Time    `json:"created_at"`
}

type Attachment struct {
	Name      string `json:"name"`
	MediaType string `json:"media_type,omitempty"`
	Content   string `json:"content"`
}

type Plan struct {
	ID        string     `json:"id"`
	SessionID string     `json:"session_id"`
	Summary   string     `json:"summary"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	Steps     []PlanStep `json:"steps,omitempty"`
}

type PlanStep struct {
	ID        string    `json:"id"`
	PlanID    string    `json:"plan_id"`
	Phase     string    `json:"phase"`
	Status    string    `json:"status"`
	Title     string    `json:"title"`
	Detail    string    `json:"detail"`
	Sequence  int       `json:"sequence"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Event struct {
	ID        int64           `json:"id"`
	SessionID string          `json:"session_id"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"created_at"`
}

type Evidence struct {
	ID               string          `json:"id"`
	SessionID        string          `json:"session_id"`
	RunID            string          `json:"run_id,omitempty"`
	Capability       string          `json:"capability"`
	ContentHash      string          `json:"content_hash"`
	TargetResourceID *string         `json:"target_resource_id,omitempty"`
	SourceResourceID *string         `json:"source_resource_id,omitempty"`
	CollectedAt      time.Time       `json:"collected_at"`
	WindowStart      *time.Time      `json:"window_start,omitempty"`
	WindowEnd        *time.Time      `json:"window_end,omitempty"`
	Summary          json.RawMessage `json:"summary"`
	Content          json.RawMessage `json:"content"`
	Partial          bool            `json:"partial"`
	Untrusted        bool            `json:"untrusted"`
	CreatedAt        time.Time       `json:"created_at"`
}

type PriorEvidence struct {
	Reference   string    `json:"reference"`
	Capability  string    `json:"capability"`
	CollectedAt time.Time `json:"collected_at"`
	Summary     string    `json:"summary"`
	Partial     bool      `json:"partial"`
	Untrusted   bool      `json:"untrusted"`
}

// Run is one completed answer attempt. A follow-up creates a new run so its
// evidence and causal conclusion never overwrite an earlier diagnosis.
type Run struct {
	TargetStates      json.RawMessage `json:"target_states,omitempty"`
	Collaboration     int             `json:"collaboration"`
	ID                string          `json:"id"`
	SessionID         string          `json:"session_id"`
	Sequence          int             `json:"sequence"`
	QuestionMessageID *string         `json:"question_message_id,omitempty"`
	Status            string          `json:"status"`
	StartedAt         time.Time       `json:"started_at"`
	CompletedAt       *time.Time      `json:"completed_at,omitempty"`
}

type CausalNode struct {
	ID             string   `json:"id"`
	Kind           string   `json:"kind"`
	Statement      string   `json:"statement"`
	Status         string   `json:"status"`
	Confidence     float64  `json:"confidence"`
	EvidenceIDs    []string `json:"evidence_ids,omitempty"`
	ObservationIDs []string `json:"observation_ids,omitempty"`
}

type CausalLink struct {
	From           string   `json:"from"`
	To             string   `json:"to"`
	Relation       string   `json:"relation"`
	Statement      string   `json:"statement,omitempty"`
	Status         string   `json:"status"`
	Confidence     float64  `json:"confidence"`
	EvidenceIDs    []string `json:"evidence_ids,omitempty"`
	ObservationIDs []string `json:"observation_ids,omitempty"`
}

// CausalChain is the user-facing projection of the richer diagnostic
// argument graph. Nodes and links only contain concise, auditable summaries;
// raw tool output remains in Evidence and the execution event timeline.
type CausalChain struct {
	ID        string       `json:"id"`
	SessionID string       `json:"session_id"`
	RunID     string       `json:"run_id"`
	Version   int          `json:"version"`
	Status    string       `json:"status"`
	Summary   string       `json:"summary"`
	Nodes     []CausalNode `json:"nodes"`
	Links     []CausalLink `json:"links"`
	CreatedAt time.Time    `json:"created_at"`
}

type Report struct {
	ID              string          `json:"id"`
	SessionID       string          `json:"session_id"`
	Status          string          `json:"status"`
	Conclusion      string          `json:"conclusion"`
	Recommendations json.RawMessage `json:"recommendations"`
	EvidenceIDs     []string        `json:"evidence_ids"`
	CreatedAt       time.Time       `json:"created_at"`
}

type Snapshot struct {
	Session      Session       `json:"session"`
	Targets      []Target      `json:"targets"`
	Messages     []Message     `json:"messages"`
	Plan         *Plan         `json:"plan,omitempty"`
	Evidence     []Evidence    `json:"evidence"`
	Runs         []Run         `json:"runs"`
	CausalChains []CausalChain `json:"causal_chains"`
	Report       *Report       `json:"report,omitempty"`
	Events       []Event       `json:"events,omitempty"`
}

type StartInput struct {
	Collaboration                                                                           int
	ScopeID, ActorUserID, Title, Question                                                   string
	ApplicationID                                                                           string
	ApplicationIDs                                                                          []string
	ProviderID, ModelName                                                                   string
	TargetResourceIDs                                                                       []string
	SkillID, SkillVersionID, ExpertID, ExpertVersionID, ExpertGroupID, ExpertGroupVersionID string
	SkillVersionDefault, ExpertVersionDefault, ExpertGroupVersionDefault                    bool
	Links                                                                                   []string
	Attachments                                                                             []Attachment
	ApplicationContext                                                                      json.RawMessage
	ScopeShared                                                                             bool
}

type AppendMessageInput struct {
	Role, Content                                                                           string
	SkillID, SkillVersionID, ExpertID, ExpertVersionID, ExpertGroupID, ExpertGroupVersionID string
	SkillVersionDefault, ExpertVersionDefault, ExpertGroupVersionDefault                    bool
	Links                                                                                   []string
	Attachments                                                                             []Attachment
}

type CreateEventInput struct {
	Type    string
	Payload any
}

type CreateEvidenceInput struct {
	RunID                                          string
	TargetResourceID, SourceResourceID, Capability string
	CollectedAt                                    time.Time
	WindowStart, WindowEnd                         *time.Time
	Summary, Content                               json.RawMessage
	Partial, Untrusted                             bool
}
