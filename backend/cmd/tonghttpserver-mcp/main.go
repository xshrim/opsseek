package main

import (
	"context"
	"encoding/json"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"log"
	"net/http"
	"opsseek/backend/mcpserver/shared"
	"opsseek/backend/tool/host"
	"opsseek/backend/tool/tonghttpserver"
	"opsseek/backend/toolcatalog"
	"os"
	"strings"
	"time"
)

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv("TONGHTTPSERVER_MCP_" + key)); value != "" {
		return value
	}
	return fallback
}

func server(service host.WebServer, token string) http.Handler {
	m := mcp.NewServer(&mcp.Implementation{Name: "opsseek-tonghttpserver-mcp", Version: "1"}, nil)
	for _, tool := range toolcatalog.ListObject("TongHttpServer") {
		var schema map[string]any
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			panic(err)
		}
		delete(schema["properties"].(map[string]any), "replica")
		mcp.AddTool(m, &mcp.Tool{Name: tool.Name, Description: tool.Description, InputSchema: schema}, func(ctx context.Context, _ *mcp.CallToolRequest, q host.WebQuery) (*mcp.CallToolResult, any, error) {
			out, err := tonghttpserver.Execute(ctx, service, nil, tool.Name, q)
			return nil, out, err
		})
	}
	return shared.NewTransport(m, shared.TransportOptions{BearerToken: token, TokenUserID: "tonghttpserver-mcp"})
}
func main() {
	token := env("BEARER_TOKEN", "")
	if token == "" {
		log.Fatal("TONGHTTPSERVER_MCP_BEARER_TOKEN is required")
	}
	service := host.WebServer{Service: env("SERVICE_NAME", "tonghttpserver"), Config: env("CONFIG_PATH", "/etc/tonghttpserver/nginx.conf"), Access: env("ACCESS_LOG", "/var/log/tonghttpserver/access.log"), Error: env("ERROR_LOG", "/var/log/tonghttpserver/error.log"), Stub: env("STUB_URL", "")}
	if err := service.Validate(); err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: env("HTTP_ADDRESS", "127.0.0.1:8822"), Handler: server(service, token), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute}
	log.Fatal(srv.ListenAndServe())
}
