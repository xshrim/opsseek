package resource

import (
	"context"
	"testing"
)

type testConnectionReader struct{}

func (testConnectionReader) RevealSecret(context.Context, string) ([]byte, error) {
	return []byte(`{"username":"user","password":"saved","tls_ca":"old"}`), nil
}
func TestConnectionCredentialPatch(t *testing.T) {
	item := Resource{Kind: "Elasticsearch", CredentialConfigured: true, Config: map[string]any{"url": "https://one"}}
	draft := map[string]any{"tls_ca": "new", "username": "", "password": ""}
	result, err := ConnectionSecret(context.Background(), testConnectionReader{}, item, item.Config, nil, draft)
	if err != nil || result["password"] != "saved" || result["tls_ca"] != "new" {
		t.Fatal(result, err)
	}
	result, err = ConnectionSecret(context.Background(), testConnectionReader{}, item, map[string]any{"url": "https://two"}, nil, draft)
	if err != nil || result["password"] != nil {
		t.Fatal("old secret crossed target")
	}
	if _, err = ConnectionSecret(context.Background(), testConnectionReader{}, item, item.Config, nil, map[string]any{"tls_key": "only"}); err == nil {
		t.Fatal("accepted incomplete key pair")
	}
	databaseItem := Resource{Kind: "PostgreSQL", CredentialConfigured: true, Config: map[string]any{"host": "db", "database": "orders"}}
	result, err = ConnectionSecret(context.Background(), testConnectionReader{}, databaseItem, map[string]any{"host": "db", "database": "analytics"}, nil, map[string]any{})
	if err != nil || result["password"] != nil {
		t.Fatal("old secret crossed database target")
	}
	artifactItem := Resource{Kind: "Artifact", CredentialConfigured: true, Config: map[string]any{"url": "https://registry.example", "provider": "docker", "namespace": "team"}}
	result, err = ConnectionSecret(context.Background(), testConnectionReader{}, artifactItem, map[string]any{"url": "https://registry.example", "provider": "npm", "namespace": "team"}, nil, map[string]any{})
	if err != nil || result["password"] != nil {
		t.Fatal("old Artifact secret crossed provider change")
	}
}
func TestProxyNodeSelection(t *testing.T) {
	id := "one"
	if _, err := ProxyNodes(map[string]any{"replica_refs": []any{"one"}}, &id); err == nil {
		t.Fatal("duplicate MCP")
	}
	if nodes, err := ProxyNodes(map[string]any{"hosts": []any{"a", "b"}}, nil); err != nil || len(nodes) != 2 {
		t.Fatal(nodes, err)
	}
}
