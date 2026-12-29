package resource

import (
	"context"
	"fmt"
	"net/url"
	"opsseek/backend/internal/patch"
	"strings"

	"opsseek/backend/authorization"
	"opsseek/backend/secret"
	"opsseek/backend/workflowcontract"
)

type Store interface {
	Create(context.Context, CreateInput) (Resource, error)
	UpsertImported(context.Context, ImportedInput) (Resource, error)
	List(context.Context, Pagination, string, map[string]string) (Page[Resource], error)
	Get(context.Context, string) (Resource, error)
	GetMetadataMany(context.Context, []string) ([]Resource, error)
	IsReferenced(context.Context, string) (bool, error)
	ListApplicationReferences(context.Context, string) ([]ApplicationReference, error)
	Secret(context.Context, string) ([]byte, string, error)
	Update(context.Context, string, UpdateInput) (Resource, error)
	Delete(context.Context, string) error
	DeleteMany(context.Context, []string) error
	GetSchema(context.Context, string, int) (Schema, error)
	ListSchemas(context.Context) ([]Schema, error)
	CreateRelation(context.Context, CreateRelationInput, string) (Relation, error)
	ListRelations(context.Context, string) ([]Relation, error)
	DeleteRelation(context.Context, string, string) error
	UpdateRelation(context.Context, string, string, string, string) error
	Topology(context.Context, string, int, int) ([]TopologyNode, error)
	SetDefault(context.Context, string, string, string) (Default, error)
	ResolveDefault(context.Context, string, string) (Resource, error)
}

type Service struct {
	store     Store
	encryptor secret.Encryptor
}

func NewService(store Store, encryptor secret.Encryptor) *Service {
	return &Service{store: store, encryptor: encryptor}
}

func (s *Service) Create(ctx context.Context, input CreateInput) (Resource, error) {
	if input.Status == "" {
		input.Status = "active"
	}
	if input.Status != "active" && input.Status != "disabled" {
		return Resource{}, invalid("resource status must be active or disabled")
	}
	input, err := s.prepareCreateInput(ctx, input, false)
	if err != nil {
		return Resource{}, err
	}
	if requiresDifyCredential(input.Kind, input.Form, input.Config) && (input.Credential == nil || strings.TrimSpace(input.Credential.Secret) == "") {
		return Resource{}, invalid("Direct Dify KnowledgeBase requires a Dataset API key")
	}
	if input.Kind == "Workflow" {
		if err := validateWorkflowConfig(input.Config); err != nil {
			return Resource{}, err
		}
	}
	if err := s.prepareCredential(input.Credential); err != nil {
		return Resource{}, err
	}
	return s.store.Create(ctx, input)
}

// Import persists a resource discovered from an external system. The source
// identity is part of the input so repeated discovery runs update one record.
func (s *Service) Import(ctx context.Context, input ImportedInput) (Resource, error) {
	input, err := s.prepareCreateInput(ctx, input, true)
	if err != nil {
		return Resource{}, err
	}
	return s.store.UpsertImported(ctx, input)
}

func (s *Service) prepareCreateInput(ctx context.Context, input CreateInput, requireImportedIdentity bool) (CreateInput, error) {
	input.ScopeID = strings.TrimSpace(input.ScopeID)
	input.Kind = strings.TrimSpace(input.Kind)
	input.Name = strings.TrimSpace(input.Name)
	input.ExternalUID = strings.TrimSpace(input.ExternalUID)
	input.SourceResourceID = strings.TrimSpace(input.SourceResourceID)
	if err := validateResourceInput(input.ScopeID, input.Kind, input.Name); err != nil {
		return CreateInput{}, err
	}
	rawForm := strings.TrimSpace(input.Form)
	accessMode, agentRef, err := s.normalizeAccess(ctx, "", input.Kind, rawForm, input.AgentRef)
	if err != nil {
		return CreateInput{}, err
	}
	input.AgentRef = agentRef
	if accessMode != "" {
		input.Form = strings.ToUpper(accessMode[:1]) + accessMode[1:]
	} else {
		input.Form = normalizeResourceForm(input.Kind, rawForm)
	}
	if err := validateResourceForm(input.Kind, input.Form); err != nil {
		return CreateInput{}, err
	}
	if requireImportedIdentity && (input.ExternalUID == "" || input.SourceResourceID == "") {
		return CreateInput{}, invalid("imported resources require external_uid and source_resource_id")
	}
	if !allowsExactScope(ctx, input.ScopeID) {
		return CreateInput{}, authorization.ErrForbidden
	}
	if err := validateLabels(input.Labels); err != nil {
		return CreateInput{}, err
	}
	if input.Labels == nil {
		input.Labels = map[string]string{}
	}
	if input.Config == nil {
		input.Config = map[string]any{}
	}
	schema, err := s.store.GetSchema(ctx, input.Kind, input.SchemaVersion)
	if err != nil {
		return CreateInput{}, err
	}
	if err := validateConfig(input.Config, schema); err != nil {
		return CreateInput{}, err
	}
	if err := validateAccessConfig(input.Kind, accessMode, input.Config); err != nil {
		return CreateInput{}, err
	}
	if err := s.validateProxy(ctx, input.Kind, input.Config, agentRef); err != nil {
		return CreateInput{}, err
	}
	input.SchemaVersion = schema.Version
	return input, nil
}

func (s *Service) List(ctx context.Context, pagination Pagination, kind string, labels map[string]string) (Page[Resource], error) {
	if pagination.Page != 0 || pagination.PageSize != 0 {
		var err error
		pagination, err = normalizePagination(pagination)
		if err != nil {
			return Page[Resource]{}, err
		}
	}
	return s.store.List(ctx, pagination, strings.TrimSpace(kind), labels)
}

func (s *Service) Get(ctx context.Context, id string) (Resource, error) {
	if strings.TrimSpace(id) == "" {
		return Resource{}, invalid("resource_id is required")
	}
	return s.store.Get(ctx, id)
}

func (s *Service) GetMetadataMany(ctx context.Context, ids []string) ([]Resource, error) {
	return s.store.GetMetadataMany(ctx, ids)
}

func (s *Service) GetKnowledgeBaseSource(ctx context.Context, id string) (KnowledgeBaseSource, error) {
	if strings.TrimSpace(id) == "" {
		return KnowledgeBaseSource{}, invalid("resource_id is required")
	}
	reader, ok := s.store.(interface {
		GetKnowledgeBaseSource(context.Context, string) (KnowledgeBaseSource, error)
	})
	if !ok {
		return KnowledgeBaseSource{}, fmt.Errorf("knowledge base source metadata reader is unavailable")
	}
	return reader.GetKnowledgeBaseSource(ctx, id)
}

func (s *Service) ListApplicationReferences(ctx context.Context, id string) ([]ApplicationReference, error) {
	if strings.TrimSpace(id) == "" {
		return nil, invalid("resource_id is required")
	}
	return s.store.ListApplicationReferences(ctx, id)
}

func (s *Service) Update(ctx context.Context, id string, input UpdateInput) (Resource, error) {
	_, input, err := s.prepareUpdate(ctx, id, input)
	if err != nil {
		return Resource{}, err
	}
	if err := s.prepareCredentialPatch(input.Credential); err != nil {
		return Resource{}, err
	}
	return s.store.Update(ctx, id, input)
}

func (s *Service) RevealSecret(ctx context.Context, id string) ([]byte, error) {
	ciphertext, keyVersion, err := s.store.Secret(ctx, id)
	if err != nil {
		return nil, err
	}
	decryptor, ok := s.encryptor.(secret.Decryptor)
	if !ok {
		return nil, fmt.Errorf("resource secret decryptor is unavailable")
	}
	return decryptor.Decrypt(ciphertext, keyVersion)
}

func (s *Service) prepareCredential(value *CredentialInput) error {
	if value == nil {
		return nil
	}
	value.Purpose = strings.TrimSpace(value.Purpose)
	if strings.TrimSpace(value.Secret) == "" {
		return invalid("credential secret must not be empty")
	}
	if len([]rune(value.Purpose)) > 500 {
		return invalid("credential purpose must be at most 500 characters")
	}
	if s.encryptor == nil {
		return fmt.Errorf("resource secret encryptor is unavailable")
	}
	ciphertext, keyVersion, err := s.encryptor.Encrypt([]byte(value.Secret))
	if err != nil {
		return err
	}
	value.Ciphertext, value.KeyVersion = ciphertext, keyVersion
	return nil
}

func (s *Service) prepareCredentialPatch(value *CredentialPatch) error {
	if value == nil {
		return nil
	}
	if value.Purpose != nil {
		purpose := strings.TrimSpace(*value.Purpose)
		if len([]rune(purpose)) > 500 {
			return invalid("credential purpose must be at most 500 characters")
		}
		value.Purpose = &purpose
	}
	if value.Secret == nil {
		return nil
	}
	if strings.TrimSpace(*value.Secret) == "" {
		return invalid("credential secret must not be empty")
	}
	if s.encryptor == nil {
		return fmt.Errorf("resource secret encryptor is unavailable")
	}
	ciphertext, keyVersion, err := s.encryptor.Encrypt([]byte(*value.Secret))
	if err != nil {
		return err
	}
	value.Ciphertext, value.KeyVersion = ciphertext, keyVersion
	return nil
}

func (s *Service) prepareUpdate(ctx context.Context, id string, input UpdateInput) (Resource, UpdateInput, error) {
	if strings.TrimSpace(id) == "" {
		return Resource{}, UpdateInput{}, invalid("resource_id is required")
	}
	current, err := s.store.Get(ctx, id)
	if err != nil {
		return Resource{}, UpdateInput{}, err
	}
	if input.Status != nil {
		value := strings.TrimSpace(*input.Status)
		if value != "active" && value != "disabled" {
			return Resource{}, UpdateInput{}, invalid("resource status must be active or disabled")
		}
		if value == "disabled" && current.Status != "disabled" {
			referenced, refErr := s.store.IsReferenced(ctx, id)
			if refErr != nil {
				return Resource{}, UpdateInput{}, refErr
			}
			if referenced {
				return Resource{}, UpdateInput{}, invalid("resource is referenced and cannot be disabled")
			}
		}
		input.Status = &value
	}
	if input.ScopeID != nil {
		value := strings.TrimSpace(*input.ScopeID)
		switch {
		case value == current.ScopeID:
			input.ScopeID = nil
		case value == "" || !allowsExactScope(ctx, value):
			return Resource{}, UpdateInput{}, authorization.ErrForbidden
		default:
			input.ScopeID = &value
		}
	}
	if input.Name != nil {
		value := strings.TrimSpace(*input.Name)
		if value == "" || len([]rune(value)) > 200 {
			return Resource{}, UpdateInput{}, invalid("name must contain 1 to 200 characters")
		}
		input.Name = &value
	}

	if input.Form != nil {
		value := strings.TrimSpace(*input.Form)
		if err := validateResourceForm(current.Kind, value); err != nil {
			return Resource{}, UpdateInput{}, err
		}
		input.Form = &value
	}
	if input.Labels != nil {
		if err := validateLabels(*input.Labels); err != nil {
			return Resource{}, UpdateInput{}, err
		}
		if *input.Labels == nil {
			value := map[string]string{}
			input.Labels = &value
		}
	}
	if input.Config != nil {
		merged := patch.Config(current.Config, *input.Config)
		input.Config = &merged
		schema, err := s.store.GetSchema(ctx, current.Kind, current.SchemaVersion)
		if err != nil {
			return Resource{}, UpdateInput{}, err
		}
		if err := validateConfig(*input.Config, schema); err != nil {
			return Resource{}, UpdateInput{}, err
		}
		if current.Kind == "Workflow" {
			if err := validateWorkflowConfig(*input.Config); err != nil {
				return Resource{}, UpdateInput{}, err
			}
		}
	}
	formInput := current.Form
	if input.Form != nil {
		formInput = *input.Form
	}
	agentRef := current.AgentRef
	if input.AgentRef != nil {
		agentRef = *input.AgentRef
	} else if input.Form != nil && strings.EqualFold(strings.TrimSpace(*input.Form), "Direct") {
		agentRef = nil
	}
	accessMode, normalizedAgentRef, err := s.normalizeAccess(ctx, current.ID, current.Kind, formInput, agentRef)
	if err != nil {
		return Resource{}, UpdateInput{}, err
	}
	effectiveConfig := current.Config
	if input.Config != nil {
		effectiveConfig = *input.Config
	}
	if IsProxy(current.Kind) && (input.Config != nil || input.Form != nil || input.AgentRef != nil) {
		effectiveConfig = proxyConfigForMode(effectiveConfig, accessMode)
		input.Config = &effectiveConfig
		if accessMode == AccessModeAgent && !strings.EqualFold(strings.TrimSpace(current.Form), AccessModeAgent) {
			// SSH credentials belong to Direct proxy access and must not survive
			// a switch to an MCP-backed Agent resource.
			input.ClearCredential = true
		}
	}
	if input.Config != nil || input.Form != nil || input.AgentRef != nil {
		if err := validateAccessConfig(current.Kind, accessMode, effectiveConfig); err != nil {
			return Resource{}, UpdateInput{}, err
		}
	}
	if err := s.validateProxy(ctx, current.Kind, effectiveConfig, normalizedAgentRef); err != nil {
		return Resource{}, UpdateInput{}, err
	}
	credentialAvailable := current.CredentialConfigured && !input.ClearCredential
	if input.Credential != nil && input.Credential.Secret != nil && strings.TrimSpace(*input.Credential.Secret) != "" {
		credentialAvailable = true
	}
	if requiresDifyCredential(current.Kind, accessMode, effectiveConfig) && !credentialAvailable {
		return Resource{}, UpdateInput{}, invalid("Direct Dify KnowledgeBase requires a Dataset API key")
	}
	if current.Kind == "KnowledgeBase" && !requiresDifyCredential(current.Kind, accessMode, effectiveConfig) && current.CredentialConfigured {
		input.ClearCredential = true
	}
	if input.ClearCredential {
		input.Credential = nil
	}
	if err := s.mergeConnectionPatch(ctx, current, effectiveConfig, normalizedAgentRef, &input); err != nil {
		return Resource{}, UpdateInput{}, err
	}
	if input.Form != nil || input.AgentRef != nil {
		if accessMode != "" {
			value := strings.ToUpper(accessMode[:1]) + accessMode[1:]
			input.Form = &value
		}
		input.AgentRef = &normalizedAgentRef
	}
	if input == (UpdateInput{}) {
		return Resource{}, UpdateInput{}, invalid("at least one field must be provided")
	}
	return current, input, nil
}

func validateAccessConfig(kind, accessMode string, config map[string]any) error {
	if kind == "KnowledgeBase" {
		sourceType, _ := config["source_type"].(string)
		switch strings.ToLower(strings.TrimSpace(sourceType)) {
		case "local":
			provider, _ := config["embedding_provider_id"].(string)
			model, _ := config["embedding_model"].(string)
			documents, ok := config["documents"].([]any)
			if strings.TrimSpace(provider) == "" || strings.TrimSpace(model) == "" || !ok || len(documents) == 0 {
				return invalid("local KnowledgeBase requires an embedding Provider, model, and at least one document")
			}
		case "dify":
			baseURL, _ := config["base_url"].(string)
			datasetID, _ := config["dataset_id"].(string)
			parsed, err := url.Parse(strings.TrimSpace(baseURL))
			if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil {
				return invalid("Dify KnowledgeBase base_url must be an absolute HTTP(S) URL without user information")
			}
			if strings.TrimSpace(datasetID) == "" {
				return invalid("Dify KnowledgeBase dataset_id is required")
			}
		default:
			return invalid("KnowledgeBase source_type must be local or dify")
		}
	}
	if accessMode != AccessModeDirect && kind != "Artifact" {
		return nil
	}
	// Direct resources must carry the connection target in their own config.
	// Agent resources intentionally skip these checks because the associated
	// MCP server owns the target and credentials.
	requireString := func(key, label string) error {
		value, _ := config[key].(string)
		if strings.TrimSpace(value) == "" {
			return invalid(fmt.Sprintf("%s Direct resources require config.%s", kind, label))
		}
		return nil
	}
	requireHTTPURL := func(key string) error {
		value, _ := config[key].(string)
		value = strings.TrimSpace(value)
		if value == "" {
			return invalid(fmt.Sprintf("%s Direct resources require config.%s", kind, key))
		}
		if !strings.Contains(value, "://") {
			value = "http://" + value
		}
		parsed, err := url.Parse(value)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
			return invalid(fmt.Sprintf("%s config.%s must be an HTTP(S) address without embedded credentials", kind, key))
		}
		return nil
	}
	requireNATSURL := func(key string) error {
		value, _ := config[key].(string)
		parsed, err := url.Parse(strings.TrimSpace(value))
		if err != nil || parsed.Host == "" || (parsed.Scheme != "nats" && parsed.Scheme != "tls") || parsed.User != nil {
			return invalid(fmt.Sprintf("%s config.%s must be an absolute nats:// or tls:// address without embedded credentials", kind, key))
		}
		return nil
	}
	requireMinIOEndpoint := func() error {
		if err := requireHTTPURL("endpoint"); err != nil {
			return err
		}
		value, _ := config["endpoint"].(string)
		if !strings.Contains(value, "://") {
			value = "http://" + strings.TrimSpace(value)
		}
		parsed, _ := url.Parse(value)
		if parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" {
			return invalid(fmt.Sprintf("%s config.endpoint must not include a path or query", kind))
		}
		return nil
	}
	requireArray := func(key string) error {
		var values []string
		switch raw := config[key].(type) {
		case []any:
			values = make([]string, len(raw))
			for index, item := range raw {
				text, ok := item.(string)
				if !ok {
					return invalid(fmt.Sprintf("%s config.%s must contain non-empty addresses", kind, key))
				}
				values[index] = text
			}
		case []string:
			values = raw
		default:
			return invalid(fmt.Sprintf("%s Direct resources require at least one config.%s", kind, key))
		}
		if len(values) == 0 {
			return invalid(fmt.Sprintf("%s Direct resources require at least one config.%s", kind, key))
		}
		for _, text := range values {
			if strings.TrimSpace(text) == "" {
				return invalid(fmt.Sprintf("%s config.%s must contain non-empty addresses", kind, key))
			}
		}
		return nil
	}

	switch kind {
	case "Artifact":
		if err := requireHTTPURL("url"); err != nil {
			return err
		}
		if err := requireString("provider", "provider"); err != nil {
			return err
		}
		return requireString("namespace", "namespace")
	case "Prometheus", "Loki", "Tempo", "Jaeger", "Skywalking", "Alertmanager", "Elasticsearch", "RabbitMQ":
		return requireHTTPURL("url")
	case "Nacos":
		return requireHTTPURL("host")
	case "MinIO":
		return requireMinIOEndpoint()
	case "NATS":
		if err := requireNATSURL("url"); err != nil {
			return err
		}
		if value, ok := config["monitoring_url"].(string); ok && strings.TrimSpace(value) != "" {
			return requireHTTPURL("monitoring_url")
		}
	case "Kafka":
		return requireArray("brokers")
	case "RocketMQ":
		return requireArray("namesrv_addrs")
	case "Redis", "TongRDS", "PostgreSQL", "MySQL", "MongoDB", "Oracle", "OceanBase":
		if err := requireString("host", "host"); err != nil {
			return err
		}
		switch kind {
		case "PostgreSQL", "MySQL":
			return requireString("database", "database")
		case "Oracle":
			serviceName, _ := config["service_name"].(string)
			sid, _ := config["sid"].(string)
			if (strings.TrimSpace(serviceName) == "") == (strings.TrimSpace(sid) == "") {
				return invalid("Oracle Direct resources require exactly one of config.service_name or config.sid")
			}
		case "OceanBase":
			mode, _ := config["mode"].(string)
			if strings.EqualFold(strings.TrimSpace(mode), "oracle") {
				return requireString("service_name", "service_name")
			}
			return requireString("database", "database")
		}
	}
	return nil
}

func requiresDifyCredential(kind, accessMode string, config map[string]any) bool {
	sourceType, _ := config["source_type"].(string)
	return kind == "KnowledgeBase" && strings.EqualFold(accessMode, AccessModeDirect) && strings.EqualFold(sourceType, "dify")
}

func (s *Service) normalizeAccess(ctx context.Context, resourceID, kind, form string, agentRef *string) (string, *string, error) {
	mode, err := normalizeAccessMode(kind, form)
	if err != nil {
		return "", nil, err
	}
	if !supportsAccessMode(kind) {
		return "", nil, nil
	}
	if mode == AccessModeDirect {
		if agentRef != nil && strings.TrimSpace(*agentRef) != "" {
			return "", nil, invalid("direct resources must not reference an MCP")
		}
		return mode, nil, nil
	}
	if agentRef == nil || strings.TrimSpace(*agentRef) == "" {
		return "", nil, invalid("agent resources require agent_ref")
	}
	linkedID := strings.TrimSpace(*agentRef)
	if linkedID == resourceID {
		return "", nil, invalid("resource cannot reference itself as an MCP")
	}
	linked, err := s.store.Get(ctx, linkedID)
	if err != nil {
		return "", nil, err
	}
	if linked.Kind != "MCP" {
		return "", nil, invalid("agent_ref must reference an MCP resource")
	}
	if !allowsResource(ctx, linked.ScopeID, linked.ID) {
		return "", nil, authorization.ErrForbidden
	}
	return mode, &linkedID, nil
}

// validateWorkflowConfig keeps resource writes independent from the Engine
// package while sharing its workflow contract and DAG validation.
func validateWorkflowConfig(config map[string]any) error {
	definition, err := workflowcontract.Parse(config)
	if err != nil {
		return invalid("Workflow config is invalid: " + err.Error())
	}
	if _, err := definition.Validate(); err != nil {
		return invalid("Workflow config is invalid: " + err.Error())
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return invalid("resource_id is required")
	}
	return s.store.Delete(ctx, id)
}

func (s *Service) DeleteMany(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return invalid("resource_ids is required")
	}
	seen := make(map[string]struct{}, len(ids))
	for index, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return invalid("resource_ids must not contain empty values")
		}
		if _, exists := seen[id]; exists {
			return invalid("resource_ids must not contain duplicates")
		}
		seen[id] = struct{}{}
		ids[index] = id
	}
	return s.store.DeleteMany(ctx, ids)
}

func (s *Service) ListSchemas(ctx context.Context) ([]Schema, error) { return s.store.ListSchemas(ctx) }

func (s *Service) CreateRelation(ctx context.Context, actorID string, input CreateRelationInput) (Relation, error) {
	input.SourceResourceID = strings.TrimSpace(input.SourceResourceID)
	input.TargetResourceID = strings.TrimSpace(input.TargetResourceID)
	input.RelationType = strings.TrimSpace(input.RelationType)
	if input.SourceResourceID == "" || input.TargetResourceID == "" || input.RelationType == "" {
		return Relation{}, invalid("source_resource_id, target_resource_id and relation_type are required")
	}
	if input.DiscoverySource == "" {
		input.DiscoverySource = "manual"
	}
	if input.Confidence == 0 {
		input.Confidence = 1
	}
	if input.Attributes == nil {
		input.Attributes = map[string]any{}
	}
	if input.Confidence < 0 || input.Confidence > 1 {
		return Relation{}, invalid("confidence must be between 0 and 1")
	}
	source, err := s.store.Get(ctx, input.SourceResourceID)
	if err != nil {
		return Relation{}, err
	}
	if !allowsResource(ctx, source.ScopeID, source.ID) {
		return Relation{}, authorization.ErrForbidden
	}
	return s.store.CreateRelation(ctx, input, actorID)
}

func (s *Service) ListRelations(ctx context.Context, resourceID string) ([]Relation, error) {
	if strings.TrimSpace(resourceID) == "" {
		return nil, invalid("resource_id is required")
	}
	return s.store.ListRelations(ctx, resourceID)
}

func (s *Service) authorizeRelationChange(ctx context.Context, resourceID, relationID string) error {
	if strings.TrimSpace(resourceID) == "" || strings.TrimSpace(relationID) == "" {
		return invalid("resource_id and relation_id are required")
	}
	source, err := s.store.Get(ctx, resourceID)
	if err != nil {
		return err
	}
	if !allowsResource(ctx, source.ScopeID, source.ID) {
		return authorization.ErrForbidden
	}
	return nil
}

func (s *Service) UpdateRelation(ctx context.Context, resourceID, relationID, kind, direction string) error {
	if strings.TrimSpace(kind) == "" || (direction != "forward" && direction != "reverse" && direction != "both") {
		return invalid("invalid relation type or direction")
	}
	if err := s.authorizeRelationChange(ctx, resourceID, relationID); err != nil {
		return err
	}
	return s.store.UpdateRelation(ctx, resourceID, relationID, kind, direction)
}

func (s *Service) DeleteRelation(ctx context.Context, resourceID, relationID string) error {
	if err := s.authorizeRelationChange(ctx, resourceID, relationID); err != nil {
		return err
	}
	return s.store.DeleteRelation(ctx, resourceID, relationID)
}

func (s *Service) Topology(ctx context.Context, resourceID string, depth, maxNodes int) ([]TopologyNode, error) {
	if strings.TrimSpace(resourceID) == "" {
		return nil, invalid("resource_id is required")
	}
	if depth == 0 {
		depth = 5
	}
	if maxNodes == 0 {
		maxNodes = 100
	}
	if depth < 1 || depth > 8 || maxNodes < 1 || maxNodes > 200 {
		return nil, invalid("depth must be 1-8 and max_nodes must be 1-200")
	}
	return s.store.Topology(ctx, resourceID, depth, maxNodes)
}

func (s *Service) SetDefault(ctx context.Context, scopeID, key, resourceID string) (Default, error) {
	if strings.TrimSpace(scopeID) == "" || strings.TrimSpace(key) == "" || strings.TrimSpace(resourceID) == "" {
		return Default{}, invalid("scope_id, default_key and resource_id are required")
	}
	if !allowsExactScope(ctx, scopeID) {
		return Default{}, authorization.ErrForbidden
	}
	return s.store.SetDefault(ctx, strings.TrimSpace(scopeID), strings.TrimSpace(key), strings.TrimSpace(resourceID))
}

func (s *Service) ResolveDefault(ctx context.Context, scopeID, key string) (Resource, error) {
	if strings.TrimSpace(scopeID) == "" || strings.TrimSpace(key) == "" {
		return Resource{}, invalid("scope_id and default_key are required")
	}
	if !allowsExactScope(ctx, scopeID) {
		return Resource{}, authorization.ErrForbidden
	}
	return s.store.ResolveDefault(ctx, strings.TrimSpace(scopeID), strings.TrimSpace(key))
}

func validateResourceInput(scopeID, kind, name string) error {
	if scopeID == "" {
		return invalid("scope_id is required")
	}
	if kind == "" || len([]rune(kind)) > 120 {
		return invalid("kind must contain 1 to 120 characters")
	}
	if name == "" || len([]rune(name)) > 200 {
		return invalid("name must contain 1 to 200 characters")
	}
	return nil
}

var directAgentKinds = map[string]struct{}{
	"Nginx": {}, "TongHttpServer": {}, "Host": {}, "Docker": {}, "Kubernetes": {}, "Nacos": {}, "Redis": {}, "MongoDB": {}, "TongRDS": {},
	"Kafka": {}, "RocketMQ": {}, "RabbitMQ": {}, "NATS": {}, "Elasticsearch": {}, "OceanBase": {},
	"Oracle": {}, "MySQL": {}, "PostgreSQL": {}, "Prometheus": {}, "Loki": {},
	"Tempo": {}, "Jaeger": {}, "Skywalking": {}, "Alertmanager": {},
	"MinIO":         {},
	"KnowledgeBase": {},
}

func supportsAccessMode(kind string) bool {
	_, ok := directAgentKinds[kind]
	return ok
}

func normalizeAccessMode(kind, form string) (string, error) {
	form = strings.ToLower(strings.TrimSpace(form))
	if !supportsAccessMode(kind) {
		return "", nil
	}
	accessMode := form
	if accessMode == "" {
		accessMode = AccessModeDirect
	}
	if accessMode != AccessModeDirect && accessMode != AccessModeAgent {
		return "", invalid(fmt.Sprintf("%s form must be Direct or Agent", kind))
	}
	return accessMode, nil
}

func normalizeResourceForm(kind, form string) string {
	form = strings.TrimSpace(form)
	if _, ok := directAgentKinds[kind]; !ok {
		return form
	}
	if form == "" {
		return "Direct"
	}
	return form
}

func validateResourceForm(kind, form string) error {
	if _, ok := directAgentKinds[kind]; !ok {
		return nil
	}
	if form != "Direct" && form != "Agent" {
		return invalid(fmt.Sprintf("%s form must be Direct or Agent", kind))
	}
	return nil
}

func validateLabels(labels map[string]string) error {
	if len(labels) > 50 {
		return invalid("labels must contain at most 50 entries")
	}
	for key, value := range labels {
		if strings.TrimSpace(key) == "" || len([]rune(key)) > 100 || len([]rune(value)) > 500 {
			return invalid("labels contain an invalid key or value")
		}
	}
	return nil
}

func normalizePagination(pagination Pagination) (Pagination, error) {
	if pagination.Page == 0 {
		pagination.Page = 1
	}
	if pagination.PageSize == 0 {
		pagination.PageSize = 50
	}
	if pagination.Page < 1 || pagination.PageSize < 1 || pagination.PageSize > 200 {
		return Pagination{}, invalid("page must be positive and page_size must be between 1 and 200")
	}
	return pagination, nil
}

func allowsExactScope(ctx context.Context, scopeID string) bool {
	filter, restricted := authorization.ScopeFilterFromContext(ctx)
	return !restricted || filter.Allows(scopeID)
}

func allowsResource(ctx context.Context, scopeID, resourceID string) bool {
	if filter, restricted := authorization.ResourceFilterFromContext(ctx); restricted {
		return filter.Allows(scopeID, resourceID)
	}
	return allowsExactScope(ctx, scopeID)
}
