package server

import (
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"opsseek/backend/mcpserver/shared"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const StreamableHTTPPath = "/mcp"
const SSEPath = "/sse"

type Config struct {
	Address, BearerToken string
	CORSEnabled          bool
	Logger               *log.Logger
}

func ConfigFromEnv() Config {
	address := strings.TrimSpace(os.Getenv("TONGRDS_MCP_HTTP_ADDRESS"))
	if address == "" {
		address = "0.0.0.0:8816"
	}
	return Config{Address: address, BearerToken: os.Getenv("TONGRDS_MCP_BEARER_TOKEN"), CORSEnabled: envBool("TONGRDS_MCP_CORS_ENABLED", false)}
}

func New(cfg Config) (http.Handler, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("TongRDS MCP HTTP address must not be empty")
	}
	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "opsseek-tongrds-mcp", Title: "OpsSeek TongRDS MCP", Description: "Read-only TongRDS inspection tools.", Version: "dev"}, nil)
	RegisterTools(mcpServer)
	handler := shared.NewTransport(mcpServer, shared.TransportOptions{BearerToken: cfg.BearerToken, TokenUserID: "tongrds-mcp-static-token", CORSEnabled: cfg.CORSEnabled})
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
	}
	return fallback
}

func requestLogger(next http.Handler, logger *log.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		next.ServeHTTP(w, r)
		logger.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(started))
	})
}
