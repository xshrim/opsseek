package elasticsearch

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientUsesReadOnlyElasticsearchAPIs(t *testing.T) {
	requests := make([]string, 0, 7)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s, want GET", r.Method)
		}
		requests = append(requests, r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	c, err := New(ConnectionInput{URL: server.URL})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	ctx := context.Background()
	for _, call := range []func(context.Context) (any, error){c.Health, c.ClusterInfo, c.Nodes, c.Indices, c.Shards, c.Settings} {
		if _, err := call(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.IndexMapping(ctx, "orders 2026"); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 7 || requests[6] != "/orders%202026/_mapping" {
		t.Fatalf("unexpected requests: %#v", requests)
	}
}

func TestConnectionRequiresHTTPEndpoint(t *testing.T) {
	if _, err := New(ConnectionInput{URL: "tcp://search:9200"}); err == nil {
		t.Fatal("New() accepted non-HTTP URL")
	}
}

func TestTLSConfigurationAcceptsBase64CA(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"green"}`))
	}))
	defer server.Close()

	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	caBase64 := base64.StdEncoding.EncodeToString(caPEM)
	c, err := New(ConnectionInput{URL: server.URL, TLSCA: caBase64})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if _, err := c.Health(context.Background()); err != nil {
		t.Fatalf("Health() error = %v", err)
	}

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("test CA PEM was not accepted")
	}
}

func TestTLSConfigurationRequiresClientCertificateAndKeyTogether(t *testing.T) {
	if _, err := New(ConnectionInput{URL: "https://search.example.test", TLSCert: "Y2VydA=="}); err == nil {
		t.Fatal("New() accepted a client certificate without a key")
	}
	if _, err := New(ConnectionInput{URL: "https://search.example.test", TLSKey: "a2V5"}); err == nil {
		t.Fatal("New() accepted a client key without a certificate")
	}
}

func TestQueryUsesBoundedReadOnlySearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.RequestURI() != "/orders/_search" {
			t.Fatalf("request = %s %s", r.Method, r.URL.RequestURI())
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["size"] != float64(2) || body["track_total_hits"] != false {
			t.Fatalf("unexpected request body: %#v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"took":3,"hits":{"total":{"value":2,"relation":"eq"},"hits":[{"_id":"1","_source":{"state":"new"}},{"_id":"2","_source":{"state":"paid"}}]}}`))
	}))
	defer server.Close()
	c, err := New(ConnectionInput{URL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.Query(context.Background(), QueryInput{Index: "orders", Query: map[string]any{"term": map[string]any{"state": "new"}}, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Documents) != 1 || !out.Truncated || out.TookMS != 3 {
		t.Fatalf("query output = %#v", out)
	}
}

func TestQueryRejectsUnsafeOrBroadInput(t *testing.T) {
	c, err := New(ConnectionInput{URL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []QueryInput{
		{Index: "orders-*", Query: map[string]any{"match_all": map[string]any{}}},
		{Index: "orders", Query: map[string]any{"script": map[string]any{"script": "true"}}},
	} {
		if _, err := c.Query(context.Background(), input); err == nil {
			t.Fatalf("unsafe input accepted: %#v", input)
		}
	}
}
