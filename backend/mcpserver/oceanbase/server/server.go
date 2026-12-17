package server

import (
	"errors"
	"log"
	"net/http"
	"os"
	"strings"

	"opsseek/backend/mcpserver/shared"
	ot "opsseek/backend/tool/oceanbase"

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
	a := strings.TrimSpace(os.Getenv("OCEANBASE_MCP_HTTP_ADDRESS"))
	if a == "" {
		a = "0.0.0.0:8822"
	}
	return Config{Address: a, BearerToken: os.Getenv("OCEANBASE_MCP_BEARER_TOKEN")}
}
func New(cfg Config) (http.Handler, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("OceanBase MCP HTTP address must not be empty")
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "opsseek-oceanbase-mcp", Title: "OpsSeek OceanBase MCP", Description: "Read-only OceanBase inspection tools.", Version: "dev"}, nil)
	RegisterTools(s)
	return shared.NewTransport(s, shared.TransportOptions{BearerToken: cfg.BearerToken, TokenUserID: "oceanbase-mcp-static-token", CORSEnabled: cfg.CORSEnabled}), nil
}
