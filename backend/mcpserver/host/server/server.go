package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"opsseek/backend/mcpserver/shared"
	"opsseek/backend/toolcatalog"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	StreamableHTTPPath = "/mcp"
	SSEPath            = "/sse"
	LogTimeLayout      = "2006-01-02T15:04:05.000"
)

type Config struct {
	Address, BearerToken string
	CORSEnabled          bool
	Logger               *log.Logger
}

func ConfigFromEnv() Config {
	return Config{Address: envOrDefault("HOST_MCP_HTTP_ADDRESS", "0.0.0.0:8813"), BearerToken: os.Getenv("HOST_MCP_BEARER_TOKEN"), CORSEnabled: envBool("HOST_MCP_CORS_ENABLED", false)}
}

func New(cfg Config) (http.Handler, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("Host MCP HTTP address must not be empty")
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "opsseek-host-mcp", Title: "OpsSeek Host MCP", Description: "Read-only Linux host inspection tools.", Version: "dev"}, nil)
	RegisterTools(s)
	h := shared.NewTransport(s, shared.TransportOptions{BearerToken: cfg.BearerToken, TokenUserID: "host-mcp-static-token", CORSEnabled: cfg.CORSEnabled})
	if cfg.Logger != nil {
		h = requestLogger(h, cfg.Logger)
	}
	return h, nil
}
func LogStartup(logger *log.Logger, cfg Config) {
	if logger == nil {
		return
	}
	logLine(logger, "MCP server listening on %s", cfg.Address)
	logLine(logger, "Endpoint: streamable_http=%s | sse=%s", StreamableHTTPPath, SSEPath)
	logLine(logger, "Bearer auth: %t | CORS: %t", strings.TrimSpace(cfg.BearerToken) != "", cfg.CORSEnabled)
	for _, tool := range toolcatalog.ListObject("Host") {
		logLine(logger, "Available tool: %s (%s)", tool.Name, tool.Description)
	}
}
func logLine(logger *log.Logger, format string, args ...any) {
	logger.Printf("%s %s", time.Now().Format(LogTimeLayout), fmt.Sprintf(format, args...))
}
func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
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
		session := r.Header.Get("Mcp-Session-Id")
		if session == "" {
			session = "-"
		}
		method := requestMethod(r)
		logLine(logger, "[REQUEST] Session: %s | Method: %s", session, method)
		response := &loggingResponseWriter{ResponseWriter: w}
		next.ServeHTTP(response, r)
		if value := w.Header().Get("Mcp-Session-Id"); value != "" {
			session = value
		}
		status := response.status
		if status == 0 {
			status = http.StatusOK
		}
		logLine(logger, "[RESPONSE] Session: %s | Method: %s | Status: %s | Duration: %s", session, method, http.StatusText(status), time.Since(started))
	})
}
func requestMethod(r *http.Request) string {
	if r.Body == nil {
		return r.Method
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return r.Method
	}
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(body))
	var message struct {
		Method string `json:"method"`
	}
	if json.Unmarshal(body, &message) == nil && message.Method != "" {
		return message.Method
	}
	return r.Method
}

type loggingResponseWriter struct {
	http.ResponseWriter
	status int
}

func (w *loggingResponseWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *loggingResponseWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}
func (w *loggingResponseWriter) Flush() {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}
