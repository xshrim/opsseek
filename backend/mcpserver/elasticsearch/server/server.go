package server

import (
	"errors"
	"log"
	"net/http"
	"opsseek/backend/mcpserver/shared"
	es "opsseek/backend/tool/elasticsearch"
	"os"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const StreamableHTTPPath = "/mcp"
const SSEPath = "/sse"

type Config struct {
	Address, BearerToken string
	CORSEnabled          bool
	Logger               *log.Logger
}
type ToolInfo = es.ToolInfo

func AvailableTools() []ToolInfo { return es.ListTools() }
func ConfigFromEnv() Config {
	a := os.Getenv("ELASTICSEARCH_MCP_HTTP_ADDRESS")
	if strings.TrimSpace(a) == "" {
		a = "0.0.0.0:8818"
	}
	return Config{Address: a, BearerToken: os.Getenv("ELASTICSEARCH_MCP_BEARER_TOKEN")}
}
func New(c Config) (http.Handler, error) {
	if strings.TrimSpace(c.Address) == "" {
		return nil, errors.New("Elasticsearch MCP HTTP address must not be empty")
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "opsseek-elasticsearch-mcp", Title: "OpsSeek Elasticsearch MCP", Description: "Read-only Elasticsearch tools.", Version: "dev"}, nil)
	RegisterTools(s)
	return shared.NewTransport(s, shared.TransportOptions{BearerToken: c.BearerToken, TokenUserID: "elasticsearch-mcp-static-token", CORSEnabled: c.CORSEnabled}), nil
}
