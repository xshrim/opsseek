package server

import (
	"errors"
	"log"
	"net/http"
	"opsseek/backend/mcpserver/shared"
	rmq "opsseek/backend/tool/rabbitmq"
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
type ToolInfo = rmq.ToolInfo

func AvailableTools() []ToolInfo { return rmq.ListTools() }
func ConfigFromEnv() Config {
	a := os.Getenv("RABBITMQ_MCP_HTTP_ADDRESS")
	if strings.TrimSpace(a) == "" {
		a = "0.0.0.0:8818"
	}
	return Config{Address: a, BearerToken: os.Getenv("RABBITMQ_MCP_BEARER_TOKEN")}
}
func New(cfg Config) (http.Handler, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("RabbitMQ MCP HTTP address must not be empty")
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "opsseek-rabbitmq-mcp", Title: "OpsSeek RabbitMQ MCP", Description: "Read-only RabbitMQ Management API tools.", Version: "dev"}, nil)
	RegisterTools(s)
	return shared.NewTransport(s, shared.TransportOptions{BearerToken: cfg.BearerToken, TokenUserID: "rabbitmq-mcp-static-token", CORSEnabled: cfg.CORSEnabled}), nil
}
