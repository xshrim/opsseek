package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"opsseek/backend/engine"
	"opsseek/backend/resource"
)

type difyResources struct{ resourceLookup }

func (d difyResources) RevealSecret(_ context.Context, id string) ([]byte, error) {
	return json.Marshal(map[string]string{"api_key": "dify-test-key"})
}

func TestDifyRetrieverUsesDatasetAPIAndPreservesDocumentCitation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/datasets/dataset-1/retrieve" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer dify-test-key" {
			t.Fatalf("authorization = %q", r.Header.Get("Authorization"))
		}
		var request struct {
			Query          string `json:"query"`
			RetrievalModel struct {
				TopK     int            `json:"top_k"`
				Metadata map[string]any `json:"metadata_filtering_conditions"`
			} `json:"retrieval_model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.Query != "connection timeout" || request.RetrievalModel.TopK != 3 || request.RetrievalModel.Metadata == nil {
			t.Fatalf("request payload = %#v", request)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"records":[{"score":0.91,"segment":{"id":"segment-1","document_id":"doc-1","content":"Restart the database connection pool.","document":{"id":"doc-1","name":"Database runbook","doc_metadata":{"source_url":"https://docs.example/runbooks/db"}}}}]}`))
	}))
	defer server.Close()
	resources := difyResources{resourceLookup{"kb-dify": {ID: "kb-dify", ScopeID: "team", Kind: "KnowledgeBase", Status: "active"}}}
	retriever := ResourceRetriever{Resources: resources, HTTPClient: server.Client()}
	query := engine.KnowledgeQuery{ScopeID: "team", KnowledgeBaseIDs: []string{"kb-dify"}, Query: "connection timeout", MetadataFilters: map[string]string{"env": "prod"}, TopK: 3, MaxContentBytes: 12000}
	result, err := retriever.retrieveDify(t.Context(), query, resource.KnowledgeBaseSource{
		ID: "kb-dify", SourceType: "dify", BaseURL: server.URL + "/v1", DatasetID: "dataset-1", TopK: 3, SearchMethod: "hybrid_search",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Chunks) != 1 || result.Chunks[0].Title != "Database runbook" || result.Chunks[0].SourceURI != "https://docs.example/runbooks/db" || result.Chunks[0].Score != 0.91 || result.Citations[0].ChunkID != result.Chunks[0].ID {
		t.Fatalf("Dify result = %#v", result)
	}
}

func TestConnectionDify(t *testing.T) {
	for _, test := range []struct {
		response string
		success  bool
	}{
		{`{"records":[]}`, true},
		{`{"records":[{"title":"guide","content":"test"}]}`, true},
		{`{"message":"error"}`, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				Model struct {
					TopK int `json:"top_k"`
				} `json:"retrieval_model"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Model.TopK != 1 || r.Header.Get("Authorization") != "Bearer key" || r.URL.Path != "/v1/datasets/guide/retrieve" {
				t.Errorf("invalid probe %v: %+v", err, payload)
			}
			_, _ = w.Write([]byte(test.response))
		}))
		retriever := ResourceRetriever{HTTPClient: server.Client()}
		draft := resource.Resource{Form: "Direct", Config: map[string]any{"source_type": "dify", "base_url": server.URL, "dataset_id": "guide"}}
		err := retriever.CheckConnection(t.Context(), draft, map[string]any{"api_key": "key"})
		server.Close()
		if (err == nil) != test.success {
			t.Fatalf("response %s: %v", test.response, err)
		}
	}
}

func TestConnectionKnowledgeAgent(t *testing.T) {
	id := "mcp"
	draft := resource.Resource{Form: "Agent", AgentRef: &id, Config: map[string]any{"source_type": "local", "search_tool": "other"}}
	var discoveries, calls int
	retriever := ResourceRetriever{
		Resources: resourceLookup{id: {ID: id, Kind: "MCP", Status: "active"}},
		CheckAgentTool: func(_ context.Context, server, tool string) error {
			if server != id || tool != "knowledge_search" {
				t.Fatalf("discovery %s %s", server, tool)
			}
			discoveries++
			return nil
		},
		AgentCall: func(_ context.Context, server, tool string, args map[string]any) (json.RawMessage, error) {
			if server != id || tool != "knowledge_search" || args["top_k"] != 1 || args["knowledge_base_id"] != draft.ID {
				t.Fatalf("call %s %s %v", server, tool, args)
			}
			calls++
			return json.RawMessage(`{"chunks":[{"title":"guide","content":"test"}]}`), nil
		},
	}
	if err := retriever.CheckConnection(t.Context(), draft, nil); err != nil || discoveries != 1 || calls != 0 {
		t.Fatalf("local draft: %v", err)
	}
	draft.ID = "kb"
	if err := retriever.CheckConnection(t.Context(), draft, nil); err != nil || calls != 1 {
		t.Fatalf("saved: %v", err)
	}
	draft.ID = ""
	draft.Config["source_type"] = "dify"
	draft.Config["dataset_id"] = "guide"
	if err := retriever.CheckConnection(t.Context(), draft, nil); err != nil || calls != 2 {
		t.Fatalf("Dify draft: %v", err)
	}
}

func TestAgentRetrieverUsesFixedKnowledgeSearchContract(t *testing.T) {
	var gotResource, gotTool string
	var gotArguments map[string]any
	retriever := ResourceRetriever{AgentCall: func(_ context.Context, resourceID, tool string, arguments map[string]any) (json.RawMessage, error) {
		gotResource, gotTool, gotArguments = resourceID, tool, arguments
		return json.RawMessage(`{"chunks":[{"id":"chunk-1","document_id":"doc-1","title":"Incident guide","content":"Check the timeout setting.","source_uri":"https://docs.example/incident","score":0.8}]}`), nil
	}}
	query := engine.KnowledgeQuery{ScopeID: "team", KnowledgeBaseIDs: []string{"kb-agent"}, Query: "timeout", MetadataFilters: map[string]string{"service": "api"}, TopK: 2, MaxContentBytes: 12000}
	result, err := retriever.retrieveAgent(t.Context(), query, resource.KnowledgeBaseSource{ID: "kb-agent", AgentRef: "mcp-1", SourceType: "dify", DatasetID: "dataset-1"})
	if err != nil {
		t.Fatal(err)
	}
	if gotResource != "mcp-1" || gotTool != "knowledge_search" || gotArguments["knowledge_base_id"] != "kb-agent" || gotArguments["source_id"] != "dataset-1" {
		t.Fatalf("Agent call = %q %q %#v", gotResource, gotTool, gotArguments)
	}
	if len(result.Chunks) != 1 || result.Chunks[0].Title != "Incident guide" || result.Chunks[0].SourceURI != "https://docs.example/incident" {
		t.Fatalf("Agent result = %#v", result)
	}
}
