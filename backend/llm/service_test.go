package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"opsseek/backend/authorization"
)

func TestProviderModelRequiresCanonicalStatusAndTags(t *testing.T) {
	config := ProviderConfig{ProviderType: "openai_compatible", BaseURL: "https://example.test/v1", Models: []ProviderModel{{Name: "model", ContextWindowTokens: 1000, Status: "active", Tags: []string{"text"}}}}
	if err := validateProviderConfig(config); err != nil {
		t.Fatal(err)
	}
	config.Models[0].Status = ""
	if err := validateProviderConfig(config); err == nil {
		t.Fatal("missing status accepted")
	}
	config.Models[0].Status = "active"
	config.Models[0].Tags = nil
	if err := validateProviderConfig(config); err == nil {
		t.Fatal("missing tags accepted")
	}
	config.Models[0].Tags = []string{"image"}
	if err := validateProviderConfig(config); err == nil {
		t.Fatal("obsolete capability accepted")
	}
	raw, err := json.Marshal(config.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, obsolete := range []string{"enabled", "capabilities"} {
		if _, ok := fields[obsolete]; ok {
			t.Fatalf("obsolete field %s is still serialized", obsolete)
		}
	}
}

type embeddingProviderStub struct{ provider Provider }

func (s embeddingProviderStub) GetProvider(context.Context, string) (Provider, error) {
	return s.provider, nil
}
func (s embeddingProviderStub) ListProviders(context.Context, string) ([]Provider, error) {
	return []Provider{s.provider}, nil
}
func (embeddingProviderStub) RevealProviderSecret(context.Context, string) ([]byte, error) {
	return []byte(`{"token":"embedding-secret"}`), nil
}

type embeddingStoreStub struct{}

func (embeddingStoreStub) SetBinding(context.Context, ScopeProviderBinding, string) (ScopeProviderBinding, error) {
	return ScopeProviderBinding{}, nil
}
func (embeddingStoreStub) RemoveBinding(context.Context, string, Purpose) error { return nil }
func (embeddingStoreStub) ListBindings(context.Context, string) ([]ScopeProviderBinding, error) {
	return nil, nil
}
func (embeddingStoreStub) ResolveBinding(context.Context, string, Purpose) (ScopeProviderBinding, error) {
	return ScopeProviderBinding{}, nil
}

func TestEmbedUsesAuthorizedModelAndRestoresResponseOrder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" || r.Header.Get("Authorization") != "Bearer embedding-secret" {
			t.Errorf("embedding request path/header = %s/%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		var body struct {
			Model      string   `json:"model"`
			Input      []string `json:"input"`
			Dimensions int      `json:"dimensions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode embedding request: %v", err)
		}
		if body.Model != "embed-test" || body.Dimensions != embeddingDimensions || len(body.Input) != 2 {
			t.Errorf("embedding request body = %+v", body)
		}
		vector := make([]float32, embeddingDimensions)
		vector[0] = 1
		other := make([]float32, embeddingDimensions)
		other[1] = 1
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{
			map[string]any{"index": 1, "embedding": other},
			map[string]any{"index": 0, "embedding": vector},
		}})
	}))
	defer server.Close()
	provider := Provider{
		ID: "provider-1", ScopeID: "team-1", Name: "Embedding", Status: "active",
		Config: ProviderConfig{
			ProviderType: "openai_compatible", BaseURL: server.URL, DefaultModel: "embed-test",
			Models: []ProviderModel{{Name: "embed-test", ContextWindowTokens: 2048, Tags: []string{"embedding"}, Status: "active"}},
		},
	}
	service := NewService(embeddingStoreStub{}, embeddingProviderStub{provider: provider})
	result, err := service.Embed(context.Background(), "team-1", "provider-1", "embed-test", []string{"first", "second"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 || result[0][0] != 1 || result[1][1] != 1 {
		t.Fatalf("embedding response order = (%v,%v), want indices 0 then 1", result[0][0], result[1][1])
	}
	provider.Config.Models[0].Tags = []string{"text"}
	service = NewService(embeddingStoreStub{}, embeddingProviderStub{provider: provider})
	if _, err := service.Embed(context.Background(), "team-1", "provider-1", "embed-test", []string{"first"}); err == nil {
		t.Fatal("model without embedding capability was accepted")
	}
}

func TestInspectionModelDoesNotRequireNativeStructuredOutput(t *testing.T) {
	p := Provider{ID: "provider", ScopeID: "scope", Status: "active", Config: ProviderConfig{
		ProviderType: "openai_compatible", BaseURL: "https://example.test/v1", DefaultModel: "tools",
		Models: []ProviderModel{
			{Name: "tools", Status: "active", ContextWindowTokens: 8192, Tags: []string{"text", "tool_calling"}},
			{Name: "text", Status: "active", ContextWindowTokens: 8192, Tags: []string{"text"}},
		},
	}}
	svc := NewService(embeddingStoreStub{}, embeddingProviderStub{provider: p})
	if _, err := svc.SetBinding(t.Context(), "actor", p.ScopeID, PurposeInspection, p.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.ValidateInspectionModel(t.Context(), p.ScopeID, p.ID, "tools"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Resolve(t.Context(), p.ScopeID, p.ID, "", PurposeInspection); err != nil {
		t.Fatal(err)
	}
	if err := svc.ValidateInspectionModel(t.Context(), p.ScopeID, p.ID, "text"); err == nil {
		t.Fatal("accepted model without tool calling")
	}
	if _, err := svc.Resolve(t.Context(), p.ScopeID, p.ID, "tools", PurposeWorkflow); err == nil {
		t.Fatal("workflow lost structured output requirement")
	}
}

func TestValidateDiagnosisModel(t *testing.T) {
	p := Provider{ID: "provider", ScopeID: "allowed", Status: "active", Config: ProviderConfig{Models: []ProviderModel{
		{Name: "active", Status: "active", Tags: requiredCapabilities(PurposeDiagnosis)},
		{Name: "disabled", Status: "disabled", Tags: requiredCapabilities(PurposeDiagnosis)},
		{Name: "text", Status: "active", Tags: []string{"text"}},
	}}}
	svc := NewService(embeddingStoreStub{}, embeddingProviderStub{provider: p})
	for _, tc := range []struct {
		scope, model string
		valid        bool
	}{{"allowed", "active", true}, {"forbidden", "active", false}, {"allowed", "disabled", false}, {"allowed", "text", false}, {"allowed", "missing", false}} {
		ctx := authorization.WithScopeFilter(t.Context(), authorization.ScopeFilter{ScopeIDs: []string{tc.scope}})
		if err := svc.ValidateDiagnosisModel(ctx, tc.scope, p.ID, tc.model); (err == nil) != tc.valid {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}

func TestTestDraftConnectionUsesDraftConfigAndStoredCredential(t *testing.T) {
	var gotModel string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/chat/completions" {
			t.Errorf("request path = %q, want draft base URL", request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer embedding-secret" {
			t.Errorf("authorization header = %q, want stored credential", request.Header.Get("Authorization"))
		}
		var body struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		gotModel = body.Model
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"model":"draft-model","choices":[{"finish_reason":"stop","message":{"content":"OK"}}]}`))
	}))
	defer server.Close()

	provider := Provider{
		ID: "provider-1", ScopeID: "team-1", Name: "Draft provider", Status: "active",
		Config: ProviderConfig{
			ProviderType: "openai_compatible", BaseURL: server.URL + "/persisted", DefaultModel: "stored-model",
			Models: []ProviderModel{{Name: "stored-model", ContextWindowTokens: 2048, Tags: []string{"text"}, Status: "active"}},
		},
	}
	service := NewService(embeddingStoreStub{}, embeddingProviderStub{provider: provider})
	ctx := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{ScopeIDs: []string{"team-1"}})
	result, err := service.TestDraftConnection(ctx, DraftConnection{
		ProviderID:     provider.ID,
		ScopeID:        provider.ScopeID,
		ProviderType:   "openai_compatible",
		Protocol:       "chat_completions",
		BaseURL:        server.URL,
		ModelName:      "draft-model",
		TimeoutSeconds: 10,
		ContextWindow:  4096,
		Temperature:    0.2,
		Capabilities:   []string{"text"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "succeeded" || gotModel != "draft-model" {
		t.Fatalf("draft result = %#v, model = %q", result, gotModel)
	}
}
