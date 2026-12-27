//go:build integration

package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/migrations"
	"opsseek/backend/resource"
)

type integrationEmbedder struct {
	calls    int
	failCall int
	batches  [][]string
}

func (e *integrationEmbedder) Embed(_ context.Context, _, _, _ string, input []string) ([][]float32, error) {
	e.calls++
	e.batches = append(e.batches, append([]string(nil), input...))
	if e.calls == e.failCall {
		return nil, errors.New("temporary embedding failure")
	}
	vectors := make([][]float32, len(input))
	for i, text := range input {
		vectors[i] = make([]float32, embeddingDimensions)
		if strings.Contains(strings.ToLower(text), "timeout") || strings.Contains(strings.ToLower(text), "slow") {
			vectors[i][1] = 1
		} else {
			vectors[i][0] = 1
		}
	}
	return vectors, nil
}

func TestIndexWorkerResumesAndPublishesGeneration(t *testing.T) {
	pool := knowledgeIntegrationPool(t)
	ctx := context.Background()
	documents := []Document{
		{ID: "pool", Title: "Connection pool", Content: "Check the connection pool wait queue.", SourceURI: "runbook://pool", Metadata: map[string]any{"env": "prod"}},
		{ID: "timeout", Title: "Connection timeout", Content: "Check connection timeout and upstream latency.", SourceURI: "runbook://timeout", Metadata: map[string]any{"env": "prod"}},
	}
	config, err := json.Marshal(map[string]any{
		"embedding_provider_id": "provider-1", "embedding_model": "embed-test", "documents": documents,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{query: `INSERT INTO scopes(id,scope_type) VALUES ('platform-1','platform')`},
		{query: `INSERT INTO scopes(id,scope_type,parent_scope_id) VALUES ('team-1','team','platform-1')`},
		{query: `INSERT INTO providers(id,scope_id,name,config) VALUES ('provider-1','platform-1','test','{}'::jsonb)`},
		{query: `INSERT INTO resources(id,scope_id,kind,name,config) VALUES ('knowledge-1','team-1','KnowledgeBase','Runbooks',$1::jsonb)`, args: []any{config}},
	} {
		if _, err := pool.Exec(ctx, statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	probe := &integrationEmbedder{}
	checker := ResourceRetriever{Pool: pool, Embedder: probe}
	draft := resource.Resource{ScopeID: "team-1", Form: "Direct", Config: map[string]any{"source_type": "local", "embedding_provider_id": "provider-1", "embedding_model": "embed-test"}}
	if err := checker.CheckConnection(ctx, draft, nil); err != nil {
		t.Fatal(err)
	}
	draft.Config["embedding_provider_id"] = "unknown"
	if checker.CheckConnection(ctx, draft, nil) == nil || probe.calls != 1 || len(probe.batches[0]) != 1 || probe.batches[0][0] != "connection test" {
		t.Fatalf("unexpected probe batches: %v", probe.batches)
	}
	resourceService := resource.NewService(resource.NewStore(pool), nil)
	sourceBefore, err := resourceService.GetKnowledgeBaseSource(ctx, "knowledge-1")
	if err != nil || sourceBefore.SourceHash == "" || sourceBefore.DocumentCount != len(documents) {
		t.Fatalf("knowledge source metadata = %+v, %v", sourceBefore, err)
	}
	updatedDocuments := append([]Document(nil), documents...)
	updatedDocuments[0].Content += " updated"
	updatedConfig, err := json.Marshal(map[string]any{
		"embedding_provider_id": "provider-1", "embedding_model": "embed-test", "documents": updatedDocuments,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE resources SET config=$1::jsonb WHERE id='knowledge-1'`, updatedConfig); err != nil {
		t.Fatal(err)
	}
	sourceAfter, err := resourceService.GetKnowledgeBaseSource(ctx, "knowledge-1")
	if err != nil || sourceAfter.SourceHash == sourceBefore.SourceHash {
		t.Fatalf("knowledge source hash did not change: before=%+v after=%+v err=%v", sourceBefore, sourceAfter, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE resources SET config=$1::jsonb WHERE id='knowledge-1'`, config); err != nil {
		t.Fatal(err)
	}
	embedder := &integrationEmbedder{failCall: 2}
	retriever := ResourceRetriever{Resources: resourceService, Sources: resourceService, Pool: pool, Embedder: embedder}
	worker := IndexWorker{Retriever: retriever, Owner: "index-test", LeaseDuration: time.Minute, BatchSize: 1}
	allowed := authorization.WithResourceUseFilter(ctx, authorization.ResourceFilter{ScopeIDs: []string{"team-1"}})
	query := engine.KnowledgeQuery{ScopeID: "team-1", KnowledgeBaseIDs: []string{"knowledge-1"}, Query: "connection timeout", MetadataFilters: map[string]string{"env": "prod"}, TopK: 3}
	result, err := retriever.Retrieve(allowed, query)
	if err != nil || len(result.Chunks) != 0 || len(result.Indexes) != 1 || result.Indexes[0].Status != "pending" {
		t.Fatalf("unbuilt index result = %+v, %v", result, err)
	}
	if claimed, err := worker.Process(ctx, "knowledge-1"); !claimed || err == nil {
		t.Fatalf("first index attempt = claimed %v, err %v; want a persisted partial attempt", claimed, err)
	}
	var nextChunk int
	if err := pool.QueryRow(ctx, `SELECT next_chunk FROM knowledge_index_jobs WHERE knowledge_base_id='knowledge-1'`).Scan(&nextChunk); err != nil || nextChunk != 1 {
		t.Fatalf("persisted next chunk = %d, %v; want 1", nextChunk, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE knowledge_index_jobs SET available_at=now() WHERE knowledge_base_id='knowledge-1'`); err != nil {
		t.Fatal(err)
	}
	if claimed, err := worker.Process(ctx, "knowledge-1"); !claimed || err != nil {
		t.Fatalf("resumed index attempt = claimed %v, err %v", claimed, err)
	}
	if len(embedder.batches) != 3 || embedder.batches[2][0] != "Connection timeout\nCheck connection timeout and upstream latency." {
		t.Fatalf("embedding batches after retry = %#v; retry should resume at second chunk", embedder.batches)
	}
	state, err := retriever.IndexState(allowed, "knowledge-1")
	if err != nil || state.Status != "ready" || state.DocumentCount != 2 || state.ChunkCount != 2 {
		t.Fatalf("index state = %+v, %v", state, err)
	}
	result, err = retriever.Retrieve(allowed, query)
	if err != nil || len(result.Chunks) == 0 || result.Chunks[0].DocumentID != "timeout" {
		t.Fatalf("hybrid retrieval result = %+v, %v", result, err)
	}
	if result.Citations[0].SourceURI != "runbook://timeout" || result.Citations[0].Start != 0 || result.Citations[0].End != len(documents[1].Content) {
		t.Fatalf("citation did not preserve source offsets: %+v", result.Citations[0])
	}
	semanticQuery := query
	semanticQuery.Query = "slow service"
	result, err = retriever.Retrieve(allowed, semanticQuery)
	if err != nil || len(result.Chunks) == 0 || result.Chunks[0].DocumentID != "timeout" {
		t.Fatalf("vector-only semantic match = %+v, %v", result, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO resources(id,scope_id,kind,name,config) VALUES ('knowledge-2','team-1','KnowledgeBase','Pending',$1::jsonb)`, config); err != nil {
		t.Fatal(err)
	}
	query.KnowledgeBaseIDs = append(query.KnowledgeBaseIDs, "knowledge-2")
	mixed, err := retriever.Retrieve(allowed, query)
	if err != nil || len(mixed.Chunks) == 0 || mixed.Chunks[0].KnowledgeBaseID != "knowledge-1" || len(mixed.Issues) != 1 || mixed.Issues[0].Status != "pending" {
		t.Fatalf("mixed: %+v %v", mixed, err)
	}
	var generationCount int
	if err := pool.QueryRow(ctx, `SELECT count(DISTINCT generation_id) FROM knowledge_chunks WHERE knowledge_base_id='knowledge-1'`).Scan(&generationCount); err != nil || generationCount != 1 {
		t.Fatalf("published generations = %d, %v; partial generation leaked", generationCount, err)
	}
}

func knowledgeIntegrationPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("OPSK_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("OPSK_TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("knowledge_test_%d", time.Now().UnixNano())
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, pool); err != nil {
		pool.Close()
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("apply migrations: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = adminPool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
	})
	return pool
}
