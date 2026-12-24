package nacos

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestToolsAreFixedAndBounded(t *testing.T) {
	if len(ListTools()) != 7 {
		t.Fatalf("tool count = %d", len(ListTools()))
	}
	if ListTools()[0].Name != "nacos_health" {
		t.Fatalf("first tool = %q, want nacos_health", ListTools()[0].Name)
	}
	if InputSchema(nil)["additionalProperties"] != false {
		t.Fatal("schema permits arbitrary fields")
	}
	if page(0) != 1 || page(2000) != 1000 || pageSize(200) != 100 {
		t.Fatal("pagination bounds are wrong")
	}
}

func TestClientUsesReadOnlyNacosAPIs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"count":0,"doms":[]}`)
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	c, err := New(context.Background(), ConnectionInput{Host: srv.URL, Port: mustPort(host)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Services(context.Background(), ServicesInput{}); err != nil {
		t.Fatal(err)
	}
}

func TestClientBuildsServiceAddressAndTLSConfiguration(t *testing.T) {
	c, err := New(context.Background(), ConnectionInput{Host: "https://nacos.example.test/"})
	if err != nil {
		t.Fatal(err)
	}
	if c.base != "https://nacos.example.test:8848/nacos" {
		t.Fatalf("base = %q", c.base)
	}
	if _, err := New(context.Background(), ConnectionInput{Host: "https://nacos.example.test/nacos", TLSCert: "Y2VydA=="}); err == nil || !strings.Contains(err.Error(), "certificate and key") {
		t.Fatalf("incomplete TLS client certificate error = %v", err)
	}
	c, err = New(context.Background(), ConnectionInput{Host: "nacos.example.test"})
	if err != nil {
		t.Fatalf("address without scheme should default to HTTP: %v", err)
	}
	if c.base != "http://nacos.example.test:8848/nacos" {
		t.Fatalf("default HTTP base = %q", c.base)
	}
}

func mustPort(host string) int {
	var p int
	if _, err := fmt.Sscanf(host[strings.LastIndex(host, ":")+1:], "%d", &p); err != nil {
		panic(err)
	}
	return p
}
