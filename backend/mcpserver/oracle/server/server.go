package server

import (
	"errors"
	"log"
	"net/http"
	"opsseek/backend/mcpserver/shared"
	ot "opsseek/backend/tool/oracle"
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
type ToolInfo = ot.ToolInfo

func AvailableTools() []ToolInfo { return ot.ListTools() }
func ConfigFromEnv() Config {
	a := strings.TrimSpace(os.Getenv("ORACLE_MCP_HTTP_ADDRESS"))
	if a == "" {
		a = "0.0.0.0:8819"
	}
	return Config{Address: a, BearerToken: os.Getenv("ORACLE_MCP_BEARER_TOKEN")}
}
func New(cfg Config) (http.Handler, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("Oracle MCP HTTP address must not be empty")
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "opsseek-oracle-mcp", Title: "OpsSeek Oracle MCP", Description: "Read-only Oracle inspection tools.", Version: "dev"}, nil)
	RegisterTools(s)
	return shared.NewTransport(s, shared.TransportOptions{BearerToken: cfg.BearerToken, TokenUserID: "oracle-mcp-static-token", CORSEnabled: cfg.CORSEnabled}), nil
}
