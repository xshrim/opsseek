package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/mcp"
	"opsseek/backend/pagination"
	"opsseek/backend/resource"
)

type mcpService interface {
	Discover(context.Context, string) (mcp.Snapshot, error)
	ListSnapshots(context.Context, string, int, *pagination.Position) ([]mcp.Snapshot, error)
	Call(context.Context, string, string, map[string]any) (json.RawMessage, error)
}
type mcpDraftService interface {
	TestDraft(context.Context, mcp.DraftConfig) (mcp.Snapshot, error)
}
type mcpAgentHealthService interface {
	TestDraftAgentHealth(context.Context, mcp.DraftAgentHealthInput) (int64, error)
}
type mcpHandler struct {
	service mcpService
	auditor audit.Logger
}
type callMCPToolBody struct {
	Arguments map[string]any `json:"arguments"`
}
type testMCPDraftBody struct {
	Transport        string            `json:"transport"`
	URL              string            `json:"url"`
	Token            string            `json:"token"`
	RequestHeaders   map[string]string `json:"request_headers"`
	ToolAllowlist    []string          `json:"tool_allowlist"`
	TimeoutSeconds   int               `json:"timeout_seconds"`
	MaxResponseBytes int64             `json:"max_response_bytes"`
	TLSCA            string            `json:"tls_ca"`
	TLSCert          string            `json:"tls_cert"`
	TLSKey           string            `json:"tls_key"`
	TLSSkipVerify    bool              `json:"tls_skip_verify"`
}
type testAgentHealthBody struct {
	Kind          string         `json:"kind"`
	MCPResourceID string         `json:"mcp_resource_id"`
	ResourceID    string         `json:"resource_id"`
	Config        map[string]any `json:"config"`
	Credential    map[string]any `json:"credential"`
}

func registerMCPRoutes(router chi.Router, service mcpService, auditor audit.Logger, requirePermission func(authorization.Permission) func(http.Handler) http.Handler) {
	if service == nil {
		return
	}
	guard := func(p authorization.Permission) func(http.Handler) http.Handler {
		if requirePermission == nil {
			return func(n http.Handler) http.Handler { return n }
		}
		return requirePermission(p)
	}
	h := mcpHandler{service, auditor}
	if draft, ok := service.(mcpDraftService); ok {
		router.With(guard(authorization.ResourceUpdate)).Post("/mcp-servers/test-draft", func(w http.ResponseWriter, r *http.Request) {
			var body testMCPDraftBody
			if !decodeRequest(w, r, &body) {
				return
			}
			item, err := draft.TestDraft(r.Context(), mcp.DraftConfig{Transport: body.Transport, URL: body.URL, Token: body.Token, RequestHeaders: body.RequestHeaders, ToolAllowlist: body.ToolAllowlist, TimeoutSeconds: body.TimeoutSeconds, MaxResponseBytes: body.MaxResponseBytes, TLSCA: body.TLSCA, TLSCert: body.TLSCert, TLSKey: body.TLSKey, TLSSkipVerify: body.TLSSkipVerify})
			if err != nil {
				writeMCPError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, item)
		})
	}
	if health, ok := service.(mcpAgentHealthService); ok {
		router.With(guard(authorization.ResourceUpdate)).Post("/mcp-servers/agent-health-tests", func(w http.ResponseWriter, r *http.Request) {
			var body testAgentHealthBody
			if !decodeRequest(w, r, &body) {
				return
			}
			latency, err := health.TestDraftAgentHealth(r.Context(), mcp.DraftAgentHealthInput{
				Kind:          body.Kind,
				MCPResourceID: body.MCPResourceID,
				ResourceID:    body.ResourceID,
				Config:        body.Config,
				Secret:        body.Credential,
			})
			if err != nil {
				writeJSON(w, http.StatusOK, map[string]any{"status": "failed", "message": publicErrorMessage(err.Error()), "latency_ms": latency})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"status": "succeeded", "message": "连接测试通过", "latency_ms": latency})
		})
	}
	router.With(guard(authorization.ResourceUse)).Post("/mcp-servers/{resourceID}/discover", h.discover)
	router.With(guard(authorization.ResourceRead)).Get("/mcp-servers/{resourceID}/snapshots", h.snapshots)
	router.With(guard(authorization.ResourceUse)).Post("/mcp-servers/{resourceID}/tools/{toolName}", h.call)
}
func (h mcpHandler) discover(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.Discover(r.Context(), chi.URLParam(r, "resourceID"))
	if err != nil {
		writeMCPError(w, r, err)
		return
	}
	h.record(r, "mcp.discover", item.ServerResourceID, item.ScopeID, map[string]any{"status": item.Status, "content_hash": item.Hash})
	writeJSON(w, http.StatusOK, item)
}
func (h mcpHandler) snapshots(w http.ResponseWriter, r *http.Request) {
	limit, before, ok := historyRequest(w, r)
	if !ok {
		return
	}
	items, err := h.service.ListSnapshots(r.Context(), chi.URLParam(r, "resourceID"), limit+1, before)
	if err != nil {
		writeMCPError(w, r, err)
		return
	}
	writeHistory(w, r, items, limit, func(item mcp.Snapshot) pagination.Position {
		return pagination.Position{CreatedAt: item.CreatedAt, ID: item.ID}
	})
}
func (h mcpHandler) call(w http.ResponseWriter, r *http.Request) {
	var body callMCPToolBody
	if !decodeRequest(w, r, &body) {
		return
	}
	raw, err := h.service.Call(r.Context(), chi.URLParam(r, "resourceID"), chi.URLParam(r, "toolName"), body.Arguments)
	if err != nil {
		writeMCPError(w, r, err)
		return
	}
	h.record(r, "mcp.tool.call", chi.URLParam(r, "resourceID"), "", map[string]any{"tool": chi.URLParam(r, "toolName"), "untrusted": true})
	writeJSON(w, http.StatusOK, map[string]any{"untrusted": true, "content": json.RawMessage(raw)})
}
func (h mcpHandler) record(r *http.Request, action, targetID, scopeID string, details map[string]any) {
	if h.auditor != nil {
		_ = h.auditor.Record(r.Context(), audit.Event{ActorUserID: currentUser(r).ID, Action: action, TargetType: "mcp_server", TargetID: targetID, ScopeID: scopeID, RequestID: middleware.GetReqID(r.Context()), ClientIP: requestClientIP(r), Details: details})
	}
}
func writeMCPError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, authorization.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for this MCP server")
	case errors.Is(err, resource.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", "MCP server resource not found")
	case errors.Is(err, mcp.ErrInvalid):
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid MCP server configuration")
	default:
		message := publicErrorMessage(err.Error())
		if message == "" {
			message = "MCP server is unavailable"
		} else {
			message = "MCP server request failed: " + message
		}
		writeError(w, r, http.StatusBadGateway, "mcp_unavailable", message)
	}
}
