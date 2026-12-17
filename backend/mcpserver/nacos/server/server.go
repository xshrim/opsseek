package server

import (
	"errors"
	"log"
	"net/http"
	"opsseek/backend/mcpserver/shared"
	nt "opsseek/backend/tool/nacos"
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
type ToolInfo = nt.ToolInfo

func AvailableTools() []ToolInfo { return nt.ListTools() }
func ConfigFromEnv() Config {
	a := strings.TrimSpace(os.Getenv("NACOS_MCP_HTTP_ADDRESS"))
	if a == "" {
		a = "0.0.0.0:8816"
	}
	return Config{Address: a, BearerToken: os.Getenv("NACOS_MCP_BEARER_TOKEN")}
}
func New(cfg Config) (http.Handler, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("Nacos MCP HTTP address must not be empty")
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "opsseek-nacos-mcp", Title: "OpsSeek Nacos MCP", Description: "Read-only Nacos API tools.", Version: "dev"}, nil)
	RegisterTools(s)
	return shared.NewTransport(s, shared.TransportOptions{BearerToken: cfg.BearerToken, TokenUserID: "nacos-mcp-static-token", CORSEnabled: cfg.CORSEnabled}), nil
}
