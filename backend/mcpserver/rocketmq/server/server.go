package server

import (
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"opsseek/backend/mcpserver/shared"
	rmq "opsseek/backend/tool/rocketmq"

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
	address := strings.TrimSpace(os.Getenv("ROCKETMQ_MCP_HTTP_ADDRESS"))
	if address == "" {
		address = "0.0.0.0:8819"
	}
	return Config{Address: address, BearerToken: os.Getenv("ROCKETMQ_MCP_BEARER_TOKEN"), CORSEnabled: envBool("ROCKETMQ_MCP_CORS_ENABLED", false)}
}

func New(cfg Config) (http.Handler, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("RocketMQ MCP HTTP address must not be empty")
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "opsseek-rocketmq-mcp", Title: "OpsSeek RocketMQ MCP", Description: "Read-only RocketMQ inspection tools.", Version: "dev"}, nil)
	RegisterTools(server)
	handler := shared.NewTransport(server, shared.TransportOptions{BearerToken: cfg.BearerToken, TokenUserID: "rocketmq-mcp-static-token", CORSEnabled: cfg.CORSEnabled})
	if cfg.Logger != nil {
		handler = requestLogger(handler, cfg.Logger)
	}
	return handler, nil
}

func envBool(name string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func requestLogger(next http.Handler, logger *log.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		next.ServeHTTP(w, r)
		logger.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(started))
	})
}
