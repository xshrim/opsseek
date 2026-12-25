package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"opsseek/backend/diagnosis"
	"opsseek/backend/engine"
)

func TestDiagnosisStreamsToolStartBeforeResult(t *testing.T) {
	release := make(chan struct{})
	registry := engine.NewToolRegistry()
	err := registry.Register("db", engine.ToolFunc{
		Def: engine.ToolDefinition{Name: "read", Source: "test", ReadOnly: true, ShortDescription: "查询活跃连接。其他说明"},
		Fn: func(ctx context.Context, _ map[string]any) (engine.ToolResult, error) {
			select {
			case <-release:
				return engine.ToolResult{Output: map[string]any{"count": 2}}, nil
			case <-ctx.Done():
				return engine.ToolResult{}, ctx.Err()
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	gateway := engine.NewPolicyGateway(registry, nil, 5*time.Second, 1024, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		controller := http.NewResponseController(w)
		var id int64
		_, err := gateway.Invoke(r.Context(), engine.ToolCall{ResourceID: "db", Name: "read", EventSink: func(event engine.Event) error {
			payload, err := json.Marshal(event.Payload)
			if err != nil {
				return err
			}
			id++
			return writeSSEEvent(w, controller, diagnosis.Event{ID: id, Type: event.Type, Payload: payload})
		}})
		if err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	client := server.Client()
	client.Timeout = 3 * time.Second
	response, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	for _, phase := range []string{"tool.requested", "tool.started", "tool.completed"} {
		var frame strings.Builder
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if line == "\n" {
				break
			}
			frame.WriteString(line)
		}
		if !strings.Contains(frame.String(), "event: "+phase) {
			t.Fatal(frame.String())
		}
		if phase == "tool.started" {
			if !strings.Contains(frame.String(), `"purpose":"查询活跃连接"`) {
				t.Fatal(frame.String())
			}
			close(release)
		}
	}
}
