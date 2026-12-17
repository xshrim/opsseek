package resource

import "time"

const (
	AccessModeDirect = "direct"
	AccessModeAgent  = "agent"
)

type ConnectionCheck struct {
	ID           string    `json:"id"`
	ResourceID   string    `json:"resource_id"`
	Endpoint     string    `json:"endpoint,omitempty"`
	Status       string    `json:"status"`
	Message      string    `json:"message"`
	LatencyMS    int64     `json:"latency_ms"`
	Capabilities []string  `json:"capabilities"`
	CheckedAt    time.Time `json:"checked_at"`
}

type Resource struct {
	ConnectionCheck      *ConnectionCheck  `json:"connection_check,omitempty"`
	ID                   string            `json:"id"`
	ScopeID              string            `json:"scope_id"`
	Kind                 string            `json:"kind"`
	Subtype              string            `json:"subtype,omitempty"`
	AgentRef             *string           `json:"agent_ref,omitempty"`
	SchemaVersion        int               `json:"schema_version"`
	Name                 string            `json:"name"`
	Status               string            `json:"status"`
	ExternalUID          string            `json:"external_uid,omitempty"`
	SourceResourceID     string            `json:"source_resource_id,omitempty"`
	Labels               map[string]string `json:"labels"`
	Config               map[string]any    `json:"config"`
	CredentialConfigured bool              `json:"credential_configured"`
	ApplicationCount     int               `json:"application_count"`
	CreatedAt            time.Time         `json:"created_at"`
	UpdatedAt            time.Time         `json:"updated_at"`
	CreatedBy            *string           `json:"created_by,omitempty"`
	UpdatedBy            *string           `json:"updated_by,omitempty"`
	UpdatedByName        string            `json:"updated_by_name"`
}

type KnowledgeBaseSource struct {
	ID                  string
	ScopeID             string
	Kind                string
	Status              string
	SourceHash          string
	EmbeddingProviderID string
	EmbeddingModel      string
	DocumentCount       int
	Subtype             string
	AgentRef            string
	SourceType          string
	BaseURL             string
	DatasetID           string
	SearchTool          string
	SearchMethod        string
	TopK                int
	ScoreThreshold      float64
	ScoreThresholdOn    bool
}

type ApplicationReference struct {
	ApplicationID   string `json:"application_id"`
	ApplicationName string `json:"application_name"`
	ProjectID       string `json:"project_id"`
	ProjectName     string `json:"project_name"`
	RelationType    string `json:"relation_type"`
}

type Schema struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"`
	Version     int            `json:"version"`
	Schema      map[string]any `json:"schema"`
	Status      string         `json:"status"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Icon        string         `json:"icon"`
	CreatedAt   time.Time      `json:"created_at"`
}

type Relation struct {
	ID               string         `json:"id"`
	SourceResourceID string         `json:"source_resource_id"`
	TargetResourceID string         `json:"target_resource_id"`
	RelationType     string         `json:"relation_type"`
	Attributes       map[string]any `json:"attributes"`
	DiscoverySource  string         `json:"discovery_source"`
	Confidence       float64        `json:"confidence"`
	Confirmed        bool           `json:"confirmed"`
	CreatedBy        *string        `json:"created_by,omitempty"`
	CreatedAt        time.Time      `json:"created_at"`
}

type TopologyNode struct {
	Resource Resource `json:"resource"`
	Depth    int      `json:"depth"`
}

type Page[T any] struct {
	Items    []T   `json:"items"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

type Pagination struct {
	IncludeChecks    bool
	WorkspaceScopeID string
	Page             int
	PageSize         int
	Query            string
	Subtype          string
	ScopeIDs         []string
	Search           map[string]string
}

func (p Pagination) Offset() int { return (p.Page - 1) * p.PageSize }

type CreateInput struct {
	ScopeID          string
	Kind             string
	Subtype          string
	AgentRef         *string
	SchemaVersion    int
	Name             string
	Status           string
	ExternalUID      string
	SourceResourceID string
	Labels           map[string]string
	Config           map[string]any
	Credential       *CredentialInput
}

type ImportedInput = CreateInput

type UpdateInput struct {
	ScopeID          *string
	Subtype          *string
	AgentRef         **string
	Name             *string
	Status           *string
	ExternalUID      *string
	SourceResourceID *string
	Labels           *map[string]string
	Config           *map[string]any
	Credential       *CredentialPatch
	ClearCredential  bool
}

type CredentialInput struct {
	Purpose    string
	Secret     string
	Ciphertext []byte
	KeyVersion string
}

type CredentialPatch struct {
	Purpose    *string
	Secret     *string
	Ciphertext []byte
	KeyVersion string
}

type CreateRelationInput struct {
	SourceResourceID string
	TargetResourceID string
	RelationType     string
	Attributes       map[string]any
	DiscoverySource  string
	Confidence       float64
	Confirmed        bool
}

type Default struct {
	ScopeID    string    `json:"scope_id"`
	DefaultKey string    `json:"default_key"`
	ResourceID string    `json:"resource_id"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
