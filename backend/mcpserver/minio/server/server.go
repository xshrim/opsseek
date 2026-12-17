package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"

	"opsseek/backend/mcpserver/shared"
	mt "opsseek/backend/tool/minio"
	"opsseek/backend/toolcatalog"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Config struct {
	Address, BearerToken string
	Logger               *log.Logger
}

func ConfigFromEnv() Config {
	a := os.Getenv("MINIO_MCP_HTTP_ADDRESS")
	if strings.TrimSpace(a) == "" {
		a = "0.0.0.0:8820"
	}
	return Config{Address: a, BearerToken: os.Getenv("MINIO_MCP_BEARER_TOKEN")}
}
func New(cfg Config) (http.Handler, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("MinIO MCP HTTP address must not be empty")
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "opsseek-minio-mcp", Title: "OpsSeek MinIO MCP", Description: "Read-only MinIO tools.", Version: "dev"}, nil)
	RegisterTools(s)
	return shared.NewTransport(s, shared.TransportOptions{BearerToken: cfg.BearerToken, TokenUserID: "minio-mcp-static-token"}), nil
}

type input struct{ mt.ConnectionInput }
type bucketInput struct {
	mt.ConnectionInput
	Bucket string `json:"bucket"`
	Prefix string `json:"prefix,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}
type objectInput struct {
	mt.ConnectionInput
	Bucket string `json:"bucket"`
	Object string `json:"object"`
}

func RegisterTools(s *mcp.Server) {

	mcp.AddTool(s, &mcp.Tool{Name: "minio_health", Description: toolcatalog.Description("minio_health"), InputSchema: toolcatalog.MCPInputSchema("minio_health", mt.InputSchema(nil))}, func(c context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, any, error) {
		o, e := mt.Health(c, in.ConnectionInput)
		return nil, o, e
	})
	mcp.AddTool(s, &mcp.Tool{Name: "minio_buckets", Description: toolcatalog.Description("minio_buckets"), InputSchema: toolcatalog.MCPInputSchema("minio_buckets", mt.InputSchema(nil))}, func(c context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, any, error) {
		o, e := mt.Buckets(c, in.ConnectionInput)
		return nil, o, e
	})
	mcp.AddTool(s, &mcp.Tool{Name: "minio_bucket_objects", Description: toolcatalog.Description("minio_bucket_objects"), InputSchema: toolcatalog.MCPInputSchema("minio_bucket_objects", mt.InputSchema(nil))}, func(c context.Context, _ *mcp.CallToolRequest, in bucketInput) (*mcp.CallToolResult, any, error) {
		o, e := mt.BucketObjects(c, in.ConnectionInput, in.Bucket, in.Prefix, in.Limit)
		return nil, o, e
	})
	mcp.AddTool(s, &mcp.Tool{Name: "minio_object_stat", Description: toolcatalog.Description("minio_object_stat"), InputSchema: toolcatalog.MCPInputSchema("minio_object_stat", mt.InputSchema(nil))}, func(c context.Context, _ *mcp.CallToolRequest, in objectInput) (*mcp.CallToolResult, any, error) {
		o, e := mt.ObjectStat(c, in.ConnectionInput, in.Bucket, in.Object)
		return nil, o, e
	})
	mcp.AddTool(s, &mcp.Tool{Name: "minio_bucket_versioning", Description: toolcatalog.Description("minio_bucket_versioning"), InputSchema: toolcatalog.MCPInputSchema("minio_bucket_versioning", mt.InputSchema(nil))}, func(c context.Context, _ *mcp.CallToolRequest, in bucketInput) (*mcp.CallToolResult, any, error) {
		o, e := mt.BucketVersioning(c, in.ConnectionInput, in.Bucket)
		return nil, o, e
	})
	mcp.AddTool(s, &mcp.Tool{Name: "minio_bucket_lifecycle", Description: toolcatalog.Description("minio_bucket_lifecycle"), InputSchema: toolcatalog.MCPInputSchema("minio_bucket_lifecycle", mt.InputSchema(nil))}, func(c context.Context, _ *mcp.CallToolRequest, in bucketInput) (*mcp.CallToolResult, any, error) {
		o, e := mt.BucketLifecycle(c, in.ConnectionInput, in.Bucket)
		return nil, o, e
	})
}
