package main

import (
	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net/http/httptest"
	"opsseek/backend/tool/host"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalAgentTools(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "error.log")
	if err := os.WriteFile(path, []byte("old\nrecent\n"), 0600); err != nil {
		t.Fatal(err)
	}
	svc := host.WebServer{Service: "tonghttpserver", Config: filepath.Join(dir, "server.conf"), Access: path, Error: path}
	ts := httptest.NewServer(server(svc, ""))
	defer ts.Close()
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 4 {
		t.Fatalf("discovery %v %v", tools, err)
	}
	for _, tool := range tools.Tools {
		if !strings.HasPrefix(tool.Name, "tonghttpserver_") {
			t.Fatal(tool.Name)
		}
	}
	for op, want := range map[string]string{"logs": "recent", "stub_status": "false"} {
		args := map[string]any{}
		if op == "logs" {
			args["lines"] = 1
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "tonghttpserver_" + op, Arguments: args})
		if err != nil || result.IsError || len(result.Content) == 0 {
			t.Fatalf("call %s: %+v %v", op, result, err)
		}
		body := result.Content[0].(*mcp.TextContent).Text
		if !strings.Contains(body, want) || strings.Contains(body, "old") {
			t.Fatal(body)
		}
	}
}
