package host

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestWebCollection(t *testing.T) {
	raw := []byte("Active connections: 7 \nserver accepts handled requests\n 10 10 28 \nReading: 1 Writing: 2 Waiting: 4 \n")
	got, err := webOutput("stub_status", WebQuery{}, raw)
	if err != nil || got["requests"] != uint64(28) {
		t.Fatalf("stub_status: %v %v", got, err)
	}
	got, err = webOutput("config", WebQuery{}, []byte("listen 8080;\nproxy_set_header Authorization hidden;\n"))
	if err != nil || strings.Contains(got["content"].(string), "hidden") {
		t.Fatal(got)
	}
	service := WebServer{"nginx", "/etc/nginx/nginx.conf", "/var/log/nginx/access.log", "/var/log/nginx/error.log", "https://example.com/status"}
	if service.Validate() == nil {
		t.Fatal("nonlocal stub accepted")
	}
	if _, err = service.command("logs", WebQuery{Log: "other"}); err == nil {
		t.Fatal("invalid log")
	}
}
func TestReplicaOrderingAndPartialFailure(t *testing.T) {
	read := func(ctx context.Context, node string) (any, error) {
		if node == "b" {
			return nil, errors.New("offline")
		}
		return node, nil
	}
	nodes := []string{"a", "b", "c"}
	got, err := ReadReplicas(context.Background(), nodes, 0, read)
	if err != nil || len(got) != 3 || !got[1].Unavailable || got[2].Output != "c" {
		t.Fatal(got, err)
	}
	got, err = ReadReplicas(context.Background(), nodes, 3, read)
	if err != nil || len(got) != 1 || got[0].Replica != 3 || got[0].Output != "c" {
		t.Fatal(got, err)
	}
	if _, err = ReadReplicas(context.Background(), nodes, 4, read); err == nil {
		t.Fatal("accepted unknown replica")
	}
}
