package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/pagination"
	"opsseek/backend/resource"
	"opsseek/backend/toolcatalog"
)

type resourceService interface {
	Create(context.Context, resource.CreateInput) (resource.Resource, error)
	List(context.Context, resource.Pagination, string, map[string]string) (resource.Page[resource.Resource], error)
	Get(context.Context, string) (resource.Resource, error)
	ListApplicationReferences(context.Context, string) ([]resource.ApplicationReference, error)
	Update(context.Context, string, resource.UpdateInput) (resource.Resource, error)
	Delete(context.Context, string) error
	DeleteMany(context.Context, []string) error
	ListSchemas(context.Context) ([]resource.Schema, error)
	CreateRelation(context.Context, string, resource.CreateRelationInput) (resource.Relation, error)
	ListRelations(context.Context, string) ([]resource.Relation, error)
	DeleteRelation(context.Context, string, string) error
	UpdateRelation(context.Context, string, string, string, string) error
	Topology(context.Context, string, int, int) ([]resource.TopologyNode, error)
	SetDefault(context.Context, string, string, string) (resource.Default, error)
	ResolveDefault(context.Context, string, string) (resource.Resource, error)
}

type resourceHandler struct {
	resources resourceService
	auditor   audit.Logger
	auth      authorizationService
}

type resourceResponse struct {
	ConnectionTest bool `json:"connection_test"`
	resource.Resource
}
type resourceListItem struct {
	resourceResponse
	Permissions []authorization.Permission `json:"permissions"`
}

type createResourceRequest struct {
	ScopeID          string                     `json:"scope_id"`
	Kind             string                     `json:"kind"`
	Form             string                     `json:"form,omitempty"`
	AgentRef         *string                    `json:"agent_ref,omitempty"`
	SchemaVersion    int                        `json:"schema_version,omitempty"`
	Name             string                     `json:"name"`
	Status           string                     `json:"status"`
	ExternalUID      string                     `json:"external_uid,omitempty"`
	SourceResourceID string                     `json:"source_resource_id,omitempty"`
	Labels           map[string]string          `json:"labels"`
	Config           map[string]any             `json:"config"`
	Credential       *resourceCredentialRequest `json:"credential,omitempty"`
}

type updateResourceRequest struct {
	ScopeID          *string                                  `json:"scope_id"`
	Form             *string                                  `json:"form"`
	AgentRef         nullablePatch[string]                    `json:"agent_ref"`
	Name             *string                                  `json:"name"`
	Status           *string                                  `json:"status"`
	ExternalUID      *string                                  `json:"external_uid"`
	SourceResourceID *string                                  `json:"source_resource_id"`
	Labels           *map[string]string                       `json:"labels"`
	Config           *map[string]any                          `json:"config"`
	Credential       nullablePatch[resourceCredentialRequest] `json:"credential"`
}

type deleteResourcesRequest struct {
	IDs []string `json:"ids"`
}

type resourceCredentialRequest struct {
	Purpose *string `json:"purpose,omitempty"`
	Secret  string  `json:"secret"`
}

type nullablePatch[T any] struct {
	Set   bool
	Value *T
}

func (patch *nullablePatch[T]) UnmarshalJSON(data []byte) error {
	patch.Set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	patch.Value = &value
	return nil
}

type createRelationRequest struct {
	TargetResourceID string         `json:"target_resource_id"`
	RelationType     string         `json:"relation_type"`
	Attributes       map[string]any `json:"attributes"`
	DiscoverySource  string         `json:"discovery_source,omitempty"`
	Confidence       float64        `json:"confidence,omitempty"`
	Confirmed        *bool          `json:"confirmed"`
}

type setDefaultRequest struct {
	ScopeID    string `json:"scope_id"`
	DefaultKey string `json:"default_key"`
	ResourceID string `json:"resource_id"`
}

func registerResourceRoutes(router chi.Router, services resourceService, auditor audit.Logger, auth authorizationService) {
	handler := resourceHandler{resources: services, auditor: auditor, auth: auth}
	guard := (authorizationHandler{service: auth}).requirePermission
	if services != nil {
		// Context selection must only expose resources the caller can use.
		router.With(guard(authorization.ResourceUse)).Get("/resources/context", handler.listContextResources)
		router.With(guard(authorization.ResourceRead)).Get("/resources", handler.listResources)
		router.With(guard(authorization.ResourceCreate)).Post("/resources", handler.createResource)
		router.With(guard(authorization.ResourceDelete)).Delete("/resources", handler.deleteResources)
		router.With(guard(authorization.ResourceRead)).Get("/resources/schemas", handler.listSchemas)
		router.With(guard(authorization.ResourceUpdate)).Put("/resource-defaults", handler.setDefault)
		router.With(guard(authorization.ResourceRead)).Get("/resource-defaults", handler.resolveDefault)
		router.Route("/resources/{resourceID}", func(router chi.Router) {
			router.With(guard(authorization.ResourceRead)).Get("/", handler.getResource)
			router.With(guard(authorization.ResourceRead)).Get("/applications", handler.listApplicationReferences)
			router.With(guard(authorization.ResourceUpdate)).Patch("/", handler.updateResource)
			router.With(guard(authorization.ResourceDelete)).Delete("/", handler.deleteResource)
			router.With(guard(authorization.RelationManage)).Get("/relations", handler.listRelations)
			router.With(guard(authorization.RelationManage)).Post("/relations", handler.createRelation)
			router.With(guard(authorization.RelationManage)).Patch("/relations/{relationID}", handler.updateRelation)
			router.With(guard(authorization.RelationManage)).Delete("/relations/{relationID}", handler.deleteRelation)
			router.With(guard(authorization.ResourceRead)).Get("/topology", handler.topology)
		})
	}
}

func (h resourceHandler) listContextResources(writer http.ResponseWriter, request *http.Request) {
	h.list(writer, request, false, true)
}

func (h resourceHandler) listResources(writer http.ResponseWriter, request *http.Request) {
	h.list(writer, request, request.URL.Query().Get("include_checks") == "true", false)
}

func (h resourceHandler) list(writer http.ResponseWriter, request *http.Request, includeChecks, contextList bool) {
	parse := parsePageRequest
	if contextList {
		parse = parseListRequest
	}
	listRequest, ok := parse(writer, request)
	if !ok {
		return
	}
	if contextList && listRequest.Mode != pagination.All {
		writeError(writer, request, http.StatusBadRequest, "invalid_request", "context resources are returned in full")
		return
	}
	pagination := resource.Pagination{Page: listRequest.Page, PageSize: listRequest.PageSize}
	labels := make(map[string]string)
	for key, values := range request.URL.Query() {
		if len(key) > len("label_") && len(values) > 0 && len(key) > 6 && key[:6] == "label_" {
			labels[key[6:]] = values[0]
		}
	}
	pagination.IncludeChecks = includeChecks
	pagination.WorkspaceScopeID = request.URL.Query().Get("workspace_scope_id")
	pagination.Query = request.URL.Query().Get("q")
	pagination.Form = request.URL.Query().Get("form")
	pagination.ScopeIDs = request.URL.Query()["scope_id"]
	pagination.Search = make(map[string]string)
	for key, values := range request.URL.Query() {
		if len(values) > 0 && strings.HasPrefix(key, "search_") {
			pagination.Search[strings.TrimPrefix(key, "search_")] = values[0]
		}
	}
	items, err := h.resources.List(request.Context(), pagination, request.URL.Query().Get("kind"), labels)
	if err != nil {
		writeResourceError(writer, request, err)
		return
	}
	if contextList || len(items.Items) == 0 {
		result := make([]resourceResponse, len(items.Items))
		for i, item := range items.Items {
			result[i] = describeResource(item)
		}
		writeJSON(writer, http.StatusOK, pageResponse(result, items.Total, listRequest))
		return
	}
	rows, err := h.resourceListPermissions(request.Context(), authorization.Subject{UserID: currentUser(request).ID}, items.Items)
	if err != nil {
		writeInternalError(writer, request, "resource permissions lookup", err)
		return
	}
	writeJSON(writer, http.StatusOK, pageResponse(rows, items.Total, listRequest))
}

func describeResource(item resource.Resource) resourceResponse {
	_, probe := toolcatalog.HealthToolName(item.Kind)
	supported := probe || item.Kind == "KnowledgeBase" || item.Kind == "MCP" || item.Kind == "Repository" && (item.Form == "Git" || item.Form == "Bundle") || item.Kind == "Artifact"
	if strings.EqualFold(item.Form, "Agent") {
		supported = (probe || item.Kind == "KnowledgeBase") && item.AgentRef != nil
	}
	return resourceResponse{Resource: item, ConnectionTest: supported}
}
func (h resourceHandler) resourceListPermissions(ctx context.Context, subject authorization.Subject, items []resource.Resource) ([]resourceListItem, error) {
	rows := make([]resourceListItem, len(items))
	for i, item := range items {
		rows[i] = resourceListItem{resourceResponse: describeResource(item), Permissions: []authorization.Permission{authorization.ResourceRead}}
	}
	for _, permission := range []authorization.Permission{authorization.ResourceUse, authorization.ResourceUpdate, authorization.ResourceDelete} {
		filter, err := h.auth.ResourceFilter(ctx, subject, permission)
		if err != nil {
			return nil, err
		}
		for i, item := range items {
			if filter.Allows(item.ScopeID, item.ID) {
				rows[i].Permissions = append(rows[i].Permissions, permission)
			}
		}
	}
	return rows, nil
}

func (h resourceHandler) createResource(writer http.ResponseWriter, request *http.Request) {
	var body createResourceRequest
	if !decodeRequest(writer, request, &body) {
		return
	}
	item, err := h.resources.Create(request.Context(), resourceCreateInput(body))
	if err != nil {
		writeResourceError(writer, request, err)
		return
	}
	h.record(request, "resource.create", "resource", item.ID, item.ScopeID)
	writer.Header().Set("Location", request.URL.Path+"/"+item.ID)
	writeJSON(writer, http.StatusCreated, describeResource(item))
}

func resourceCreateInput(body createResourceRequest) resource.CreateInput {
	input := resource.CreateInput{ScopeID: body.ScopeID, Kind: body.Kind, Form: body.Form, AgentRef: body.AgentRef, SchemaVersion: body.SchemaVersion, Name: body.Name, Status: body.Status, ExternalUID: body.ExternalUID, SourceResourceID: body.SourceResourceID, Labels: body.Labels, Config: body.Config}
	if body.Credential != nil {
		input.Credential = &resource.CredentialInput{Purpose: valueOrEmpty(body.Credential.Purpose), Secret: body.Credential.Secret}
	}
	return input
}

func (h resourceHandler) getResource(writer http.ResponseWriter, request *http.Request) {
	item, err := h.resources.Get(request.Context(), chi.URLParam(request, "resourceID"))
	if err != nil {
		writeResourceError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, describeResource(item))
}

func (h resourceHandler) listApplicationReferences(writer http.ResponseWriter, request *http.Request) {
	items, err := h.resources.ListApplicationReferences(request.Context(), chi.URLParam(request, "resourceID"))
	if err != nil {
		writeResourceError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, collection(items))
}

func (h resourceHandler) updateResource(writer http.ResponseWriter, request *http.Request) {
	var body updateResourceRequest
	if !decodeRequest(writer, request, &body) {
		return
	}
	input := resource.UpdateInput{ScopeID: body.ScopeID, Form: body.Form, Name: body.Name, Status: body.Status, ExternalUID: body.ExternalUID, SourceResourceID: body.SourceResourceID, Labels: body.Labels, Config: body.Config}
	if body.AgentRef.Set {
		input.AgentRef = &body.AgentRef.Value
	}
	if body.Credential.Set {
		if body.Credential.Value == nil {
			input.ClearCredential = true
		} else {
			input.Credential = &resource.CredentialPatch{Purpose: body.Credential.Value.Purpose}
			if body.Credential.Value.Secret != "" {
				secret := body.Credential.Value.Secret
				input.Credential.Secret = &secret
			}
		}
	}
	item, err := h.resources.Update(request.Context(), chi.URLParam(request, "resourceID"), input)
	if err != nil {
		writeResourceError(writer, request, err)
		return
	}
	h.record(request, "resource.update", "resource", item.ID, item.ScopeID)
	writeJSON(writer, http.StatusOK, describeResource(item))
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (h resourceHandler) deleteResource(writer http.ResponseWriter, request *http.Request) {
	id := chi.URLParam(request, "resourceID")
	if err := h.resources.Delete(request.Context(), id); err != nil {
		writeResourceError(writer, request, err)
		return
	}
	h.record(request, "resource.delete", "resource", id, "")
	writer.WriteHeader(http.StatusNoContent)
}

func (h resourceHandler) deleteResources(writer http.ResponseWriter, request *http.Request) {
	var body deleteResourcesRequest
	if !decodeRequest(writer, request, &body) {
		return
	}
	if err := h.resources.DeleteMany(request.Context(), body.IDs); err != nil {
		writeResourceError(writer, request, err)
		return
	}
	for _, id := range body.IDs {
		h.record(request, "resource.delete", "resource", id, "")
	}
	writer.WriteHeader(http.StatusNoContent)
}

func (h resourceHandler) listSchemas(writer http.ResponseWriter, request *http.Request) {
	items, err := h.resources.ListSchemas(request.Context())
	if err != nil {
		writeResourceError(writer, request, err)
		return
	}
	type summary struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	type entry struct {
		resource.Schema
		Tools []summary `json:"tools"`
	}
	rows := make([]entry, len(items))
	for i, item := range items {
		rows[i] = entry{item, []summary{}}
		for _, tool := range toolcatalog.ListObject(item.Kind) {
			rows[i].Tools = append(rows[i].Tools, summary{tool.Name, tool.ShortDescription})
		}
	}
	writeJSON(writer, http.StatusOK, collection(rows))
}

func (h resourceHandler) setDefault(writer http.ResponseWriter, request *http.Request) {
	var body setDefaultRequest
	if !decodeRequest(writer, request, &body) {
		return
	}
	item, err := h.resources.SetDefault(request.Context(), body.ScopeID, body.DefaultKey, body.ResourceID)
	if err != nil {
		writeResourceError(writer, request, err)
		return
	}
	h.record(request, "resource.default.set", "scope_default", body.DefaultKey, body.ScopeID)
	writeJSON(writer, http.StatusOK, item)
}

func (h resourceHandler) resolveDefault(writer http.ResponseWriter, request *http.Request) {
	item, err := h.resources.ResolveDefault(request.Context(), request.URL.Query().Get("scope_id"), request.URL.Query().Get("default_key"))
	if err != nil {
		writeResourceError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, item)
}

func (h resourceHandler) listRelations(writer http.ResponseWriter, request *http.Request) {
	items, err := h.resources.ListRelations(request.Context(), chi.URLParam(request, "resourceID"))
	if err != nil {
		writeResourceError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, collection(items))
}

func (h resourceHandler) createRelation(writer http.ResponseWriter, request *http.Request) {
	var body createRelationRequest
	if !decodeRequest(writer, request, &body) {
		return
	}
	confirmed := true
	if body.Confirmed != nil {
		confirmed = *body.Confirmed
	}
	item, err := h.resources.CreateRelation(request.Context(), currentUser(request).ID, resource.CreateRelationInput{SourceResourceID: chi.URLParam(request, "resourceID"), TargetResourceID: body.TargetResourceID, RelationType: body.RelationType, Attributes: body.Attributes, DiscoverySource: body.DiscoverySource, Confidence: body.Confidence, Confirmed: confirmed})
	if err != nil {
		writeResourceError(writer, request, err)
		return
	}
	h.record(request, "resource.relation.create", "resource_relation", item.ID, "")
	writeJSON(writer, http.StatusCreated, item)
}

func (h resourceHandler) updateRelation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RelationType string `json:"relation_type"`
		Direction    string `json:"direction"`
	}
	if !decodeRequest(w, r, &body) {
		return
	}
	id := chi.URLParam(r, "relationID")
	if err := h.resources.UpdateRelation(r.Context(), chi.URLParam(r, "resourceID"), id, body.RelationType, body.Direction); err != nil {
		writeResourceError(w, r, err)
		return
	}
	h.record(r, "resource.relation.update", "resource_relation", id, "")
	w.WriteHeader(http.StatusNoContent)
}

func (h resourceHandler) deleteRelation(writer http.ResponseWriter, request *http.Request) {
	if err := h.resources.DeleteRelation(request.Context(), chi.URLParam(request, "resourceID"), chi.URLParam(request, "relationID")); err != nil {
		writeResourceError(writer, request, err)
		return
	}
	h.record(request, "resource.relation.delete", "resource_relation", chi.URLParam(request, "relationID"), "")
	writer.WriteHeader(http.StatusNoContent)
}

func (h resourceHandler) topology(writer http.ResponseWriter, request *http.Request) {
	depth, err := parseQueryInt(request, "depth")
	if err != nil {
		writeError(writer, request, http.StatusBadRequest, "invalid_request", "depth must be an integer")
		return
	}
	maxNodes, err := parseQueryInt(request, "max_nodes")
	if err != nil {
		writeError(writer, request, http.StatusBadRequest, "invalid_request", "max_nodes must be an integer")
		return
	}
	items, err := h.resources.Topology(request.Context(), chi.URLParam(request, "resourceID"), depth, maxNodes)
	if err != nil {
		writeResourceError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, struct {
		pagination.Result[resource.TopologyNode]
		Depth    int `json:"depth"`
		MaxNodes int `json:"max_nodes"`
	}{collection(items), depth, maxNodes})
}

func (h resourceHandler) record(request *http.Request, action, targetType, targetID, scopeID string) {
	if h.auditor == nil {
		return
	}
	user := currentUser(request)
	_ = h.auditor.Record(request.Context(), audit.Event{ActorUserID: user.ID, Action: action, TargetType: targetType, TargetID: targetID, ScopeID: scopeID, Result: "success", RequestID: middleware.GetReqID(request.Context()), ClientIP: requestClientIP(request)})
}

func parseQueryInt(request *http.Request, key string) (int, error) {
	value := request.URL.Query().Get(key)
	if value == "" {
		return 0, nil
	}
	return strconv.Atoi(value)
}

func writeResourceError(writer http.ResponseWriter, request *http.Request, err error) {
	var validationError *resource.ValidationError
	switch {
	case errors.As(err, &validationError):
		writeError(writer, request, http.StatusBadRequest, "invalid_request", validationError.Message)
	case errors.Is(err, authorization.ErrForbidden):
		writeError(writer, request, http.StatusForbidden, "forbidden", "You do not have permission for this operation")
	case errors.Is(err, resource.ErrNotFound):
		writeError(writer, request, http.StatusNotFound, "not_found", "Resource not found")
	case errors.Is(err, resource.ErrConflict):
		writeError(writer, request, http.StatusConflict, "conflict", "Resource conflicts with existing data")
	case errors.Is(err, resource.ErrInUse):
		writeError(writer, request, http.StatusConflict, "resource_in_use", "Resource is associated with an application and cannot be deleted")
	case errors.Is(err, resource.ErrSchemaNotFound):
		writeError(writer, request, http.StatusBadRequest, "invalid_request", "Resource kind or schema is not registered")
	case errors.Is(err, resource.ErrRelationCycle):
		writeError(writer, request, http.StatusConflict, "relation_cycle", "Resource relation would create a cycle")
	default:
		writeInternalError(writer, request, "resource operation", err)
	}
}
