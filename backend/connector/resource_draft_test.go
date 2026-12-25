package connector

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"opsseek/backend/resource"
	"strings"
	"testing"
)

func TestObservabilityQueries(t *testing.T) {
	for kind, want := range map[string]string{"Skywalking": "/graphql", "Tempo": "/api/traces/abc", "Jaeger": "/api/traces/abc", "Alertmanager": "/api/v2/alerts"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != want {
				t.Errorf("unexpected path %s", r.URL.Path)
			}
			if kind == "Skywalking" {
				body, _ := io.ReadAll(r.Body)
				if r.Method != "POST" || !strings.Contains(string(body), "queryTrace") {
					t.Errorf("query %s", body)
				}
			}
			io.WriteString(w, `{"data":[]}`)
		}))
		a, err := newObservabilityHealthAdapter(kind, "", Target{Resource: resource.Resource{Config: map[string]any{"url": server.URL}}}, nil, DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		if _, err = a.(*observabilityHealthAdapter).query(context.Background(), "abc"); err != nil {
			t.Fatal(err)
		}
		server.Close()
	}
}
func TestDraftSendsCurrentLokiTenant(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Scope-OrgID") != "new" {
			t.Error("missing current tenant")
		}
		io.WriteString(w, "{}")
	}))
	defer server.Close()
	if err := TestLokiDraft(context.Background(), ObservabilityDraftInput{URL: server.URL, TenantID: "new"}); err != nil {
		t.Fatal(err)
	}
}
