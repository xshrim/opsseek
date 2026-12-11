package application

import "time"

type Application struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	// ProjectScopeID is used internally by authorization and diagnosis. It is
	// deliberately omitted from the public representation because applications
	// are always addressed through their project.
	ProjectScopeID string `json:"-"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	Icon           string `json:"icon"`
	// RuntimeKind is the application's declared runtime family. Each instance
	// repeats the same value so its binding can be validated and diagnosed in
	// isolation.
	RuntimeKind        string            `json:"runtime_kind"`
	Status             string            `json:"status"`
	ExternalUID        string            `json:"external_uid,omitempty"`
	Labels             map[string]string `json:"labels"`
	Critical           bool              `json:"critical"`
	TechnicalOwnerIDs  []string          `json:"technical_owner_ids"`
	OperationsOwnerIDs []string          `json:"operations_owner_ids"`
	Instances          []Instance        `json:"instances"`
	Dependencies       []Dependency      `json:"dependencies"`
	Relations          []Relation        `json:"relations"`
	CreatedAt          time.Time         `json:"created_at"`
	UpdatedAt          time.Time         `json:"updated_at"`
	CreatedBy          string            `json:"created_by,omitempty"`
	UpdatedBy          string            `json:"updated_by,omitempty"`
}

type Instance struct {
	ID            string `json:"id"`
	ApplicationID string `json:"application_id"`
	Name          string `json:"name"`
	RuntimeKind   string `json:"runtime_kind"`
	// TargetResourceID identifies the runtime resource hosting this instance;
	// it is not the external container, process, or workload locator.
	TargetResourceID   string         `json:"target_resource_id"`
	TargetResourceName string         `json:"target_resource_name,omitempty"`
	TargetResourceKind string         `json:"target_resource_kind,omitempty"`
	Endpoints          []string       `json:"endpoints"`
	EndpointsPending   bool           `json:"endpoints_pending"`
	Selector           map[string]any `json:"selector"`
	LogBinding         map[string]any `json:"log_binding"`
	Status             string         `json:"status"`
}

type Dependency struct {
	ID            string `json:"id"`
	ApplicationID string `json:"application_id"`
	// TargetResourceID identifies the associated business resource. The actual
	// object inside that resource belongs in Binding.
	TargetResourceID   string         `json:"target_resource_id"`
	TargetResourceName string         `json:"target_resource_name,omitempty"`
	TargetResourceKind string         `json:"target_resource_kind,omitempty"`
	DependencyKind     string         `json:"dependency_kind"`
	Binding            map[string]any `json:"binding"`
	Required           bool           `json:"required"`
	Status             string         `json:"status"`
}

type ProjectSummary struct {
	ProjectID    string `json:"project_id"`
	Applications int    `json:"applications"`
	Instances    int    `json:"instances"`
	Resources    int    `json:"resources"`
	Dependencies int    `json:"dependencies"`
	Alerts       int    `json:"alerts"`
}

type Workspace struct {
	Summary      ProjectSummary    `json:"summary"`
	Resources    []RelatedResource `json:"resources"`
	Alerts       []Alert           `json:"alerts"`
	Applications []Application     `json:"applications"`
}

type Topology struct {
	Nodes []TopologyNode `json:"nodes"`
	Edges []TopologyEdge `json:"edges"`
}

type TopologyAnnotationInput struct {
	ProjectName         string `json:"project_name"`
	ApplicationName     string `json:"application_name"`
	Endpoint            string `json:"endpoint"`
	Description         string `json:"description"`
	SourceApplicationID string `json:"dependency_source_application_id,omitempty"`
}

type TopologyResourceInput struct {
	ResourceID string `json:"resource_id"`
}

type TopologyPositionInput struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type TopologyEdgeInput struct {
	SourceID string         `json:"source_id"`
	TargetID string         `json:"target_id"`
	Relation string         `json:"relation"`
	Metadata map[string]any `json:"metadata"`
}

type TopologyNode struct {
	Instances    []InstanceEndpoints `json:"instances,omitempty"`
	ID           string              `json:"id"`
	Kind         string              `json:"kind"`
	Name         string              `json:"name"`
	ScopeID      string              `json:"scope_id,omitempty"`
	ProjectID    string              `json:"project_id,omitempty"`
	ProjectName  string              `json:"project_name,omitempty"`
	ResourceKind string              `json:"resource_kind,omitempty"`
	Metadata     map[string]any      `json:"metadata,omitempty"`
	Position     *TopologyPosition   `json:"position,omitempty"`
}

type InstanceEndpoints struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Endpoints        []string `json:"endpoints"`
	EndpointsPending bool     `json:"endpoints_pending"`
}

type TopologyPosition struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type TopologyEdge struct {
	ID       string         `json:"id"`
	SourceID string         `json:"source_id"`
	TargetID string         `json:"target_id"`
	Relation string         `json:"relation"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// DiagnosticContext is the immutable application metadata snapshot supplied
// to a diagnosis run. It contains configuration facts only; live state still
// comes from resource tools and observations.
type DiagnosticContext struct {
	// Resources is the session-facing index used to expose selectable runtime
	// and dependency resources. The nested application fields retain the
	// application topology and concrete bindings for model reasoning.
	Application  DiagnosticApplication            `json:"application"`
	Project      DiagnosticProject                `json:"project"`
	Resources    []DiagnosticResource             `json:"resources"`
	Dependencies []DiagnosticApplicationReference `json:"dependencies"`
	Dependents   []DiagnosticApplicationReference `json:"dependents"`
}

// DiagnosticScopeApplicationPage is the bounded result returned by the
// on-demand scope application query. It intentionally has no database IDs;
// the server resolves the human-facing team/project selectors before querying.
type DiagnosticScopeApplicationPage struct {
	Items  []DiagnosticScopeApplication `json:"items"`
	Total  int                          `json:"total"`
	Offset int                          `json:"offset"`
	Limit  int                          `json:"limit"`
}
type DiagnosticScopeTeam struct {
	Name         string                   `json:"name"`
	Status       string                   `json:"status"`
	ProjectCount int                      `json:"project_count"`
	Projects     []DiagnosticScopeProject `json:"projects,omitempty"`
}

type DiagnosticScopeProject struct {
	TeamName         string                       `json:"team_name,omitempty"`
	ID               string                       `json:"id"`
	Name             string                       `json:"name"`
	Status           string                       `json:"status"`
	ApplicationCount int                          `json:"application_count"`
	Applications     []DiagnosticScopeApplication `json:"applications,omitempty"`
}

type DiagnosticScopeContext struct {
	ScopeType   string `json:"scope_type"`
	TeamName    string `json:"team_name,omitempty"`
	ProjectID   string `json:"project_id,omitempty"`
	ProjectName string `json:"project_name,omitempty"`
}

type DiagnosticScopeApplication struct {
	TeamName      string `json:"team_name,omitempty"`
	ProjectID     string `json:"project_id,omitempty"`
	ProjectName   string `json:"project_name,omitempty"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	RuntimeKind   string `json:"runtime_kind"`
	Status        string `json:"status"`
	Critical      bool   `json:"critical"`
	InstanceCount int    `json:"instance_count"`
}

type DiagnosticApplication struct {
	ID                   string                 `json:"id"`
	ProjectID            string                 `json:"project_id"`
	Name                 string                 `json:"name"`
	Icon                 string                 `json:"icon,omitempty"`
	Description          string                 `json:"description,omitempty"`
	RuntimeKind          string                 `json:"runtime_kind"`
	Status               string                 `json:"status"`
	Critical             bool                   `json:"critical"`
	Labels               map[string]string      `json:"labels,omitempty"`
	Instances            []DiagnosticInstance   `json:"instances,omitempty"`
	ResourceDependencies []DiagnosticDependency `json:"resource_dependencies,omitempty"`
}

// DiagnosticInstance and DiagnosticDependency are configuration facts for the
// selected application. IDs are retained for server-side correlation and are
// stripped before the snapshot is sent to a model.
type DiagnosticInstance struct {
	Endpoints            []string       `json:"endpoints"`
	EndpointsPending     bool           `json:"endpoints_pending"`
	ID                   string         `json:"id"`
	Type                 string         `json:"type"`
	Name                 string         `json:"name"`
	RuntimeKind          string         `json:"runtime_kind"`
	TargetResourceID     string         `json:"target_resource_id"`
	TargetResourceName   string         `json:"target_resource_name,omitempty"`
	TargetResourceKind   string         `json:"target_resource_kind,omitempty"`
	TargetResourceDomain string         `json:"target_resource_domain,omitempty"`
	TargetResourceTags   []string       `json:"target_resource_tags,omitempty"`
	Selector             map[string]any `json:"selector,omitempty"`
	LogBinding           map[string]any `json:"log_binding,omitempty"`
	Status               string         `json:"status"`
}

type DiagnosticDependency struct {
	ID                   string         `json:"id"`
	Type                 string         `json:"type"`
	TargetResourceID     string         `json:"target_resource_id"`
	TargetResourceName   string         `json:"target_resource_name,omitempty"`
	TargetResourceKind   string         `json:"target_resource_kind,omitempty"`
	TargetResourceDomain string         `json:"target_resource_domain,omitempty"`
	TargetResourceTags   []string       `json:"target_resource_tags,omitempty"`
	DependencyKind       string         `json:"dependency_kind"`
	Binding              map[string]any `json:"binding,omitempty"`
	Required             bool           `json:"required"`
	Status               string         `json:"status"`
}

type DiagnosticProject struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
}

type DiagnosticResource struct {
	ID          string         `json:"id"`
	Type        string         `json:"type"`
	Name        string         `json:"name"`
	Kind        string         `json:"kind"`
	Domain      string         `json:"domain,omitempty"`
	Tags        []string       `json:"tags,omitempty"`
	Relation    string         `json:"relation"`
	RuntimeKind string         `json:"runtime_kind,omitempty"`
	Status      string         `json:"status"`
	Binding     map[string]any `json:"binding,omitempty"`
	LogBinding  map[string]any `json:"log_binding,omitempty"`
}

func diagnosticResourceType(kind, displayName string) string {
	switch kind {
	case "Artifact":
		return "制品库"
	case "Repository":
		return "代码库"
	case "KnowledgeBase":
		return "知识库"
	case "Nacos":
		return "注册配置"
	case "Nginx", "TongHttpServer":
		return "前端代理"
	case "PostgreSQL", "Oracle", "MySQL", "OceanBase":
		return "关系库"
	case "MongoDB":
		return "文档库"
	case "TongRDS", "Redis":
		return "键值库"
	case "Kafka", "RabbitMQ":
		return "消息队列"
	case "ElasticSearch", "Elasticsearch":
		return "检索库"
	case "MinIO":
		return "对象存储"
	case "MCP":
		return "模型工具"
	case "Prometheus":
		return "指标度量"
	case "Loki":
		return "日志检索"
	case "Tempo", "Jaeger", "Skywalking":
		return "链路追踪"
	case "Alertmanager":
		return "事件告警"
	case "Host", "Docker", "Kubernetes":
		return "运行时"
	default:
		if displayName != "" {
			return displayName
		}
		return kind
	}
}

func diagnosticResourceDomain(kind string) string {
	switch kind {
	case "Host", "Docker", "Kubernetes":
		return "运行时"
	case "MCP":
		return "大模型"
	case "Artifact", "Repository", "KnowledgeBase":
		return "物料仓"
	case "PostgreSQL", "Oracle", "MySQL", "OceanBase", "Redis", "TongRDS", "MongoDB", "ElasticSearch", "Elasticsearch":
		return "数据库"
	case "MinIO":
		return "存储池"
	case "Nacos", "Nginx", "TongHttpServer", "Kafka", "RabbitMQ":
		return "微服务"
	case "Prometheus", "Loki", "Tempo", "Jaeger", "Skywalking", "Alertmanager":
		return "可观测"
	default:
		return ""
	}
}

func diagnosticResourceTags(kind, displayName string) []string {
	return []string{diagnosticResourceType(kind, displayName)}
}

type DiagnosticApplicationReference struct {
	ID           string `json:"id"`
	Type         string `json:"type"`
	ProjectID    string `json:"project_id"`
	ProjectName  string `json:"project_name"`
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	RuntimeKind  string `json:"runtime_kind"`
	Status       string `json:"status"`
	LinkStatus   string `json:"link_status"`
	RelationKind string `json:"relation_kind"`
}

type RelatedResource struct {
	ID                        string `json:"id"`
	Name                      string `json:"name"`
	Kind                      string `json:"kind"`
	ScopeType                 string `json:"scope_type"`
	ApplicationReferenceCount int    `json:"application_reference_count"`
}
type Alert struct {
	ID               string `json:"id"`
	TargetResourceID string `json:"target_resource_id"`
	Severity         string `json:"severity"`
	Title            string `json:"title"`
	Status           string `json:"status"`
}

type CreateInput struct {
	ProjectID          string                  `json:"project_id,omitempty"`
	ID                 string                  `json:"id"`
	Name               string                  `json:"name"`
	Description        string                  `json:"description"`
	Icon               string                  `json:"icon"`
	RuntimeKind        string                  `json:"runtime_kind"`
	ExternalUID        string                  `json:"external_uid,omitempty"`
	Labels             map[string]string       `json:"labels"`
	Critical           bool                    `json:"critical"`
	TechnicalOwnerIDs  []string                `json:"technical_owner_ids"`
	OperationsOwnerIDs []string                `json:"operations_owner_ids"`
	Instances          []CreateInstanceInput   `json:"instances"`
	Dependencies       []CreateDependencyInput `json:"dependencies,omitempty"`
	Relations          []CreateRelationInput   `json:"relations,omitempty"`
}
type UpdateInput struct {
	Name, Description, Icon, Status *string
	RuntimeKind                     *string
	ExternalUID                     *string
	Labels                          *map[string]string
	Critical                        *bool
	TechnicalOwnerIDs               *[]string
	OperationsOwnerIDs              *[]string
	Instances                       *[]CreateInstanceInput
	Dependencies                    *[]CreateDependencyInput
	Relations                       *[]CreateRelationInput
}
type CreateInstanceInput struct {
	ApplicationID    string         `json:"application_id,omitempty"`
	Name             string         `json:"name"`
	RuntimeKind      string         `json:"runtime_kind"`
	TargetResourceID string         `json:"target_resource_id"`
	Selector         map[string]any `json:"selector"`
	LogBinding       map[string]any `json:"log_binding"`
	Status           string         `json:"status"`
}

type CreateDependencyInput struct {
	TargetResourceID string         `json:"target_resource_id"`
	DependencyKind   string         `json:"dependency_kind"`
	Binding          map[string]any `json:"binding"`
	Required         *bool          `json:"required"`
	Status           string         `json:"status"`
}

type Relation struct {
	ID                    string `json:"id"`
	ApplicationID         string `json:"application_id"`
	TargetApplicationID   string `json:"target_application_id"`
	TargetApplicationName string `json:"target_application_name,omitempty"`
	RelationKind          string `json:"relation_kind"`
	Status                string `json:"status"`
}

type CreateRelationInput struct {
	TargetApplicationID string `json:"target_application_id"`
	RelationKind        string `json:"relation_kind"`
	Status              string `json:"status"`
}
