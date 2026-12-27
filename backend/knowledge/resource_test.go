package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/resource"
)

type resourceLookup map[string]resource.Resource

type sourceLookup map[string]resource.KnowledgeBaseSource

func (r sourceLookup) GetKnowledgeBaseSource(_ context.Context, id string) (resource.KnowledgeBaseSource, error) {
	item, ok := r[id]
	if !ok {
		return resource.KnowledgeBaseSource{}, resource.ErrNotFound
	}
	return item, nil
}

func (r resourceLookup) Get(_ context.Context, id string) (resource.Resource, error) {
	item, ok := r[id]
	if !ok {
		return resource.Resource{}, resource.ErrNotFound
	}
	return item, nil
}

func TestResourceRetrieverAuthorizesAllKnowledgeBasesBeforeSearch(t *testing.T) {
	resources := resourceLookup{}
	for _, id := range []string{"a", "b"} {
		resources[id] = resource.Resource{ID: id, ScopeID: "team", Kind: "KnowledgeBase", Status: "active", Config: map[string]any{
			"embedding_provider_id": "provider", "embedding_model": "model",
			"documents": []Document{{ID: "runbook", Title: "Incident", Content: "Verify database latency " + id}},
		}}
	}
	query := engine.KnowledgeQuery{ScopeID: "team", KnowledgeBaseIDs: []string{"a", "b"}, Query: "database latency"}
	retriever := ResourceRetriever{Resources: resources}
	limited := authorization.WithResourceUseFilter(t.Context(), authorization.ResourceFilter{ResourceIDs: []string{"a"}})
	if result, err := retriever.Retrieve(limited, query); !errors.Is(err, authorization.ErrForbidden) || len(result.Chunks) != 0 {
		t.Fatalf("partly unauthorized search = %+v, %v", result, err)
	}
	allowed := authorization.WithResourceUseFilter(t.Context(), authorization.ResourceFilter{ScopeIDs: []string{"team"}})
	result, err := retriever.Retrieve(allowed, query)
	if err != nil || len(result.Issues) != 2 || result.Issues[0].Status != "failed" || len(result.Chunks) != 0 {
		t.Fatalf("search without persistent index service = %+v, %v", result, err)
	}
}

func TestSearchPreservesOtherSourcesAndStableIDs(t *testing.T) {
	sources := sourceLookup{}
	for _, id := range []string{"a", "b", "c"} {
		sources[id] = resource.KnowledgeBaseSource{ID: id, ScopeID: "team", Kind: "KnowledgeBase", Status: "active", Form: "Agent", AgentRef: id}
	}
	r := ResourceRetriever{Sources: sources, AgentCall: func(_ context.Context, id, _ string, _ map[string]any) (json.RawMessage, error) {
		if id == "b" {
			return nil, errors.New("unavailable")
		}
		return json.RawMessage(`{"chunks":[{"id":"1","document_id":"same","title":"same","content":"` + id + `"}]}`), nil
	}}
	q := engine.KnowledgeQuery{KnowledgeBaseIDs: []string{"a", "b", "c"}, Query: "search"}
	ctx := authorization.WithResourceUseFilter(t.Context(), authorization.ResourceFilter{ScopeIDs: []string{"team"}})
	got, err := r.Retrieve(ctx, q)
	if err != nil || len(got.Chunks) != 2 || len(got.Issues) != 1 || got.Issues[0].KnowledgeBaseID != "b" || got.Chunks[0].ID == got.Chunks[1].ID {
		t.Fatalf("%+v %v", got, err)
	}
	var records []difyRecord
	if err := json.Unmarshal([]byte(`[{"segment":{"id":"s1","document_id":"doc","content":"one"}},{"title":"same","content":"two"}]`), &records); err != nil {
		t.Fatal(err)
	}
	first, err := recordsResult("a", records, q)
	if err != nil {
		t.Fatal(err)
	}
	records[0], records[1] = records[1], records[0]
	second, err := recordsResult("a", records, q)
	if err != nil || first.Chunks[0].ID != "a:doc:s1" || first.Chunks[0].ID != second.Chunks[1].ID || first.Chunks[1].ID != second.Chunks[0].ID || first.Citations[0].End != 0 {
		t.Fatalf("%+v %v", second, err)
	}
}

func TestResourceRetrieverReadsPersistedSourceMetadataWithoutLoadingDocuments(t *testing.T) {
	retriever := ResourceRetriever{
		Sources: sourceLookup{"kb": {ID: "kb", ScopeID: "team", Kind: "KnowledgeBase", Status: "active", SourceHash: "hash", EmbeddingProviderID: "provider", EmbeddingModel: "model", DocumentCount: 42}},
	}
	filter := authorization.ResourceFilter{ScopeIDs: []string{"team"}}
	item, err := retriever.readKnowledgeBaseSource(t.Context(), filter, "kb")
	if err != nil {
		t.Fatal(err)
	}
	if item.SourceHash != "hash" || item.DocumentCount != 42 || item.EmbeddingProviderID != "provider" {
		t.Fatalf("source metadata = %+v", item)
	}
}
