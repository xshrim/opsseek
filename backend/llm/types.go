package llm

import "time"

const ProviderKind = "Provider"

// Purpose identifies the execution scenario whose routed provider is used.
type Purpose string

const (
	PurposeGeneral    Purpose = "general"
	PurposeDiagnosis  Purpose = "diagnosis"
	PurposeInspection Purpose = "inspection"
	PurposeWorkflow   Purpose = "workflow"
)

func (p Purpose) String() string { return string(p) }

type ProviderModel struct {
	Name                string   `json:"name"`
	ContextWindowTokens int      `json:"context_window_tokens"`
	MaxOutputTokens     int      `json:"max_output_tokens,omitempty"`
	Temperature         float64  `json:"temperature,omitempty"`
	TemperatureMutable  bool     `json:"temperature_mutable,omitempty"`
	Tags                []string `json:"tags,omitempty"`
	// Capabilities is retained for old configurations and execution callers.
	// New catalog payloads use Tags, which is the user-facing fixed capability list.
	Capabilities []string `json:"capabilities,omitempty"`
	Enabled      bool     `json:"enabled"`
	Status       string   `json:"status,omitempty"`
	Priority     int      `json:"priority,omitempty"`
}

type ProviderConfig struct {
	ProviderType       string          `json:"provider_type"`
	Protocol           string          `json:"protocol,omitempty"`
	BaseURL            string          `json:"base_url"`
	TimeoutSeconds     int             `json:"timeout_seconds,omitempty"`
	MaxConcurrency     int             `json:"max_concurrency,omitempty"`
	RateLimitPerMinute int             `json:"rate_limit_per_minute,omitempty"`
	Enabled            bool            `json:"enabled"`
	DefaultModel       string          `json:"default_model,omitempty"`
	Icon               string          `json:"icon,omitempty"`
	Models             []ProviderModel `json:"models"`
}

type Provider struct {
	ID                 string                  `json:"id"`
	ScopeID            string                  `json:"scope_id"`
	Name               string                  `json:"name"`
	Status             string                  `json:"status"`
	Tags               []Purpose               `json:"tags,omitempty"`
	Config             ProviderConfig          `json:"config"`
	LastConnectionTest *ProviderConnectionTest `json:"last_connection_test,omitempty"`
	CreatedBy          string                  `json:"created_by,omitempty"`
	UpdatedBy          string                  `json:"updated_by,omitempty"`
	CreatedAt          time.Time               `json:"created_at"`
	UpdatedAt          time.Time               `json:"updated_at"`
}

type ProviderConnectionTest struct {
	Status    string    `json:"status"`
	Message   string    `json:"message"`
	LatencyMS int64     `json:"latency_ms"`
	CheckedAt time.Time `json:"checked_at"`
}

type ProviderInput struct {
	ScopeID string
	Name    string
	Status  string
	Config  ProviderConfig
	APIKey  *string
}

type ProviderPatch struct {
	ScopeID *string
	Name    *string
	Status  *string
	Config  *ProviderConfig
	APIKey  *string
}

type ScopeProviderBinding struct {
	ScopeID    string    `json:"scope_id"`
	ProviderID string    `json:"provider_id"`
	Tag        Purpose   `json:"tag"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	CreatedBy  string    `json:"created_by,omitempty"`
	UpdatedBy  string    `json:"updated_by,omitempty"`
}

type ResolvedProvider struct {
	ProviderID       string        `json:"provider_id"`
	ProviderName     string        `json:"provider_name"`
	Provider         Provider      `json:"provider"`
	Model            ProviderModel `json:"model"`
	DefinedAtScopeID string        `json:"defined_at_scope_id"`
	SelectionReason  string        `json:"selection_reason,omitempty"`
	APIKey           string        `json:"-"`
}

type ConnectionResult struct {
	ProviderID string `json:"provider_id,omitempty"`
	ModelName  string `json:"model_name"`
	Status     string `json:"status"`
	LatencyMS  int64  `json:"latency_ms"`
	Message    string `json:"message"`
}

type DraftConnection struct {
	ScopeID        string
	ProviderType   string
	Protocol       string
	BaseURL        string
	ModelName      string
	APIKey         string
	TimeoutSeconds int
	ContextWindow  int
	Temperature    float64
	Capabilities   []string
}
