package server

import (
	"errors"
	"log"
	"net/http"
	"os"
	"strings"

	"opsseek/backend/mcpserver/shared"
	natstool "opsseek/backend/tool/nats"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const StreamableHTTPPath = "/mcp"
const SSEPath = "/sse"

type Config struct {
	Address, BearerToken string
	CORSEnabled          bool
	Logger               *log.Logger
}

type ToolInfo = natstool.ToolInfo

func AvailableTools() []ToolInfo { return natstool.ListTools() }

func ConfigFromEnv() Config {
	address := os.Getenv("NATS_MCP_HTTP_ADDRESS")
	if strings.TrimSpace(address) == "" {
		address = "0.0.0.0:8819"
	}
	return Config{Address: address, BearerToken: os.Getenv("NATS_MCP_BEARER_TOKEN")}
}

func New(cfg Config) (http.Handler, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("NATS MCP HTTP address must not be empty")
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "opsseek-nats-mcp", Title: "OpsSeek NATS MCP", Description: "只读 NATS 与 JetStream 工具。", Version: "dev"}, nil)
	RegisterTools(server)
	return shared.NewTransport(server, shared.TransportOptions{BearerToken: cfg.BearerToken, TokenUserID: "nats-mcp-static-token", CORSEnabled: cfg.CORSEnabled}), nil
}
