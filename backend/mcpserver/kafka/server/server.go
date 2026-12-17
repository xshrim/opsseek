package server

import (
	"errors"
	"log"
	"net/http"
	"opsseek/backend/mcpserver/shared"
	kt "opsseek/backend/tool/kafka"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const StreamableHTTPPath = "/mcp"
const SSEPath = "/sse"

type Config struct {
	Address, BearerToken string
	CORSEnabled          bool
	Logger               *log.Logger
}
type ToolInfo = kt.ToolInfo

func AvailableTools() []ToolInfo { return kt.ListTools() }
func ConfigFromEnv() Config {
	a := strings.TrimSpace(os.Getenv("KAFKA_MCP_HTTP_ADDRESS"))
	if a == "" {
		a = "0.0.0.0:8817"
	}
	return Config{Address: a, BearerToken: os.Getenv("KAFKA_MCP_BEARER_TOKEN"), CORSEnabled: envBool("KAFKA_MCP_CORS_ENABLED", false)}
}
func New(cfg Config) (http.Handler, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("Kafka MCP HTTP address must not be empty")
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "opsseek-kafka-mcp", Title: "OpsSeek Kafka MCP", Description: "Read-only Kafka inspection tools.", Version: "dev"}, nil)
	RegisterTools(s)
	h := shared.NewTransport(s, shared.TransportOptions{BearerToken: cfg.BearerToken, TokenUserID: "kafka-mcp-static-token", CORSEnabled: cfg.CORSEnabled})
	if cfg.Logger != nil {
		h = requestLogger(h, cfg.Logger)
	}
	return h, nil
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
