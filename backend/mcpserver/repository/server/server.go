package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"opsseek/backend/mcpserver/shared"
	rt "opsseek/backend/tool/repository"
	"opsseek/backend/toolcatalog"
	"os"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const StreamableHTTPPath = "/mcp"
const SSEPath = "/sse"

type Config struct {
	Address, BearerToken string
	Logger               *log.Logger
}

func ConfigFromEnv() Config {
	a := os.Getenv("REPOSITORY_MCP_HTTP_ADDRESS")
	if strings.TrimSpace(a) == "" {
		a = "0.0.0.0:8820"
	}
	return Config{Address: a, BearerToken: os.Getenv("REPOSITORY_MCP_BEARER_TOKEN")}
}

type input struct{ rt.ConnectionInput }
type pathInput struct {
	rt.ConnectionInput
	RepositoryPath string `json:"repository_path,omitempty"`
	FilePath       string `json:"file_path,omitempty"`
	StartOffset    int64  `json:"start_offset,omitempty"`
	ByteOffset     int64  `json:"byte_offset,omitempty"`
	MaxBytes       int64  `json:"max_bytes,omitempty"`
	PageSize       int    `json:"page_size,omitempty"`
	Revision       string `json:"revision,omitempty"`
}
type searchInput struct {
	rt.ConnectionInput
	SearchPattern     string `json:"search_pattern"`
	RepositoryPath    string `json:"repository_path,omitempty"`
	StartOffset       int    `json:"start_offset,omitempty"`
	PageSize          int    `json:"page_size,omitempty"`
	RegularExpression bool   `json:"regular_expression,omitempty"`
	IgnoreCase        bool   `json:"ignore_case,omitempty"`
	Revision          string `json:"revision,omitempty"`
}

func RegisterTools(s *mcp.Server) {
	schema := rt.InputSchema(nil)
	mcp.AddTool(s, &mcp.Tool{Name: "repository_branches", Description: toolcatalog.Description("repository_branches"), InputSchema: toolcatalog.MCPInputSchema("repository_branches", schema)}, func(c context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, []string, error) {
		o, e := rt.Branches(c, in.ConnectionInput)
		return nil, o, e
	})
	mcp.AddTool(s, &mcp.Tool{Name: "repository_status", Description: toolcatalog.Description("repository_status"), InputSchema: toolcatalog.MCPInputSchema("repository_status", schema)}, func(c context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, map[string]any, error) {
		o, e := rt.Status(c, in.ConnectionInput)
		return nil, o, e
	})
	mcp.AddTool(s, &mcp.Tool{Name: "repository_metadata", Description: toolcatalog.Description("repository_metadata"), InputSchema: toolcatalog.MCPInputSchema("repository_metadata", schema)}, func(c context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, map[string]any, error) {
		o, e := rt.Metadata(c, in.ConnectionInput)
		return nil, o, e
	})
	mcp.AddTool(s, &mcp.Tool{Name: "repository_tree", Description: toolcatalog.Description("repository_tree"), InputSchema: toolcatalog.MCPInputSchema("repository_tree", repositoryToolConnectionSchema())}, func(c context.Context, _ *mcp.CallToolRequest, in pathInput) (*mcp.CallToolResult, rt.TreePage, error) {
		o, e := rt.TreePageAt(c, in.ConnectionInput, in.RepositoryPath, int(in.StartOffset), in.PageSize, in.Revision)
		return nil, o, e
	})
	mcp.AddTool(s, &mcp.Tool{Name: "repository_file", Description: toolcatalog.Description("repository_file"), InputSchema: toolcatalog.MCPInputSchema("repository_file", repositoryToolConnectionSchema())}, func(c context.Context, _ *mcp.CallToolRequest, in pathInput) (*mcp.CallToolResult, rt.FileRange, error) {
		o, e := rt.FileRangeAt(c, in.ConnectionInput, in.FilePath, in.ByteOffset, in.MaxBytes, in.Revision)
		return nil, o, e
	})
	mcp.AddTool(s, &mcp.Tool{Name: "repository_search", Description: toolcatalog.Description("repository_search"), InputSchema: toolcatalog.MCPInputSchema("repository_search", repositoryToolConnectionSchema())}, func(c context.Context, _ *mcp.CallToolRequest, in searchInput) (*mcp.CallToolResult, rt.SearchPage, error) {
		o, e := rt.SearchPageWithOptionsAt(c, in.ConnectionInput, rt.SearchOptions{Pattern: in.SearchPattern, Path: in.RepositoryPath, Offset: in.StartOffset, Limit: in.PageSize, Revision: in.Revision, RegularExpression: in.RegularExpression, IgnoreCase: in.IgnoreCase})
		return nil, o, e
	})
}

func repositoryToolConnectionSchema() map[string]any {
	schema := rt.InputSchema(nil)
	properties := schema["properties"].(map[string]any)
	for _, key := range []string{"path", "url", "branch", "username", "password", "timeout_seconds", "storage_backend", "storage_key", "s3_endpoint", "s3_bucket", "s3_prefix"} {
		delete(properties, key)
	}
	return schema
}
func New(cfg Config) (http.Handler, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("Repository MCP HTTP address must not be empty")
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "opsseek-repository-mcp", Title: "OpsSeek Repository MCP", Description: "Read-only repository inspection tools.", Version: "dev"}, nil)
	RegisterTools(s)
	return shared.NewTransport(s, shared.TransportOptions{BearerToken: cfg.BearerToken, TokenUserID: "repository-mcp-static-token"}), nil
}
