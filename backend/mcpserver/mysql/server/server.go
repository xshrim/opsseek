package server

import (
	"errors"
	"log"
	"net/http"
	"os"
	"strings"

	"opsseek/backend/mcpserver/shared"
	mt "opsseek/backend/tool/mysql"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const StreamableHTTPPath = "/mcp"
const SSEPath = "/sse"

type Config struct {
	Address, BearerToken string
	CORSEnabled          bool
	Logger               *log.Logger
}
type ToolInfo = mt.ToolInfo

func AvailableTools() []ToolInfo { return mt.ListTools() }
func ConfigFromEnv() Config {
	address := strings.TrimSpace(os.Getenv("MYSQL_MCP_HTTP_ADDRESS"))
	if address == "" {
		address = "0.0.0.0:8816"
	}
	return Config{Address: address, BearerToken: os.Getenv("MYSQL_MCP_BEARER_TOKEN")}
}
func New(cfg Config) (http.Handler, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("MySQL MCP HTTP address must not be empty")
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "opsseek-mysql-mcp", Title: "OpsSeek MySQL MCP", Description: "Read-only MySQL inspection tools.", Version: "dev"}, nil)
	RegisterTools(s)
	return shared.NewTransport(s, shared.TransportOptions{BearerToken: cfg.BearerToken, TokenUserID: "mysql-mcp-static-token", CORSEnabled: cfg.CORSEnabled}), nil
}
