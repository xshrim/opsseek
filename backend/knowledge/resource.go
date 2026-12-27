package knowledge

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/resource"
)

const embeddingDimensions = 1536

type ResourceRetriever struct {
	Resources interface {
		Get(context.Context, string) (resource.Resource, error)
	}
	Sources interface {
		GetKnowledgeBaseSource(context.Context, string) (resource.KnowledgeBaseSource, error)
	}
	Pool           *pgxpool.Pool
	Embedder       Embedder
	HTTPClient     *http.Client
	CheckAgentTool func(context.Context, string, string) error
	AgentCall      func(context.Context, string, string, map[string]any) (json.RawMessage, error)
}

type Embedder interface {
	Embed(context.Context, string, string, string, []string) ([][]float32, error)
}

type indexConfig struct {
	EmbeddingProviderID string     `json:"embedding_provider_id"`
	EmbeddingModel      string     `json:"embedding_model"`
	Documents           []Document `json:"documents"`
}

type IndexState struct {
	engine.KnowledgeIndexState
	ProviderID   string `json:"provider_id"`
	ModelName    string `json:"model_name"`
	SourceHash   string `json:"source_hash"`
	GenerationID string `json:"-"`
	ScopeID      string `json:"-"`
}

func (r ResourceRetriever) Retrieve(ctx context.Context, query engine.KnowledgeQuery) (engine.RetrievalResult, error) {
	filter, ok := authorization.ResourceUseFilterFromContext(ctx)
	if !ok {
		filter, ok = authorization.ResourceFilterFromContext(ctx)
		ok = ok && filter.Permission == authorization.ResourceUse
	}
	if !ok {
		return engine.RetrievalResult{}, authorization.ErrForbidden
	}
	if err := query.Validate(); err != nil {
		return engine.RetrievalResult{}, err
	}
	if query.TopK == 0 {
		query.TopK = 5
	}
	if query.MaxContentBytes == 0 {
		query.MaxContentBytes = 12000
	}
	if r.Resources == nil && r.Sources == nil {
		return engine.RetrievalResult{}, errors.New("knowledge resource reader is unavailable")
	}
	if query.Timeout == 0 {
		query.Timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(authorization.WithResourceFilter(ctx, filter), query.Timeout)
	defer cancel()
	items := make([]resource.KnowledgeBaseSource, 0, len(query.KnowledgeBaseIDs))
	for _, id := range query.KnowledgeBaseIDs {
		item, err := r.readKnowledgeBaseSource(ctx, filter, id)
		if err != nil {
			return engine.RetrievalResult{}, err
		}
		items = append(items, item)
	}
	// Authorize the entire selection before starting any searches. Keep time
	// for merging results even if an individual provider times out.
	searchCtx, stop := context.WithTimeout(ctx, query.Timeout*9/10)
	defer stop()
	results := make([]engine.RetrievalResult, len(items))
	failures := make([]error, len(items))
	var group sync.WaitGroup
	limit := make(chan struct{}, 4)
	var vectors sync.Map
	for i, item := range items {
		group.Go(func() {
			select {
			case limit <- struct{}{}:
				defer func() { <-limit }()
			case <-searchCtx.Done():
				failures[i] = searchCtx.Err()
				return
			}
			switch {
			case strings.EqualFold(item.Form, resource.AccessModeAgent):
				results[i], failures[i] = r.retrieveAgent(searchCtx, query, item)
			case strings.EqualFold(item.SourceType, "dify"):
				results[i], failures[i] = r.retrieveDify(searchCtx, query, item)
			default:
				results[i], failures[i] = r.retrieveLocal(searchCtx, query, item, &vectors)
			}
		})
	}
	group.Wait()
	if err := ctx.Err(); err != nil {
		return engine.RetrievalResult{}, err
	}
	for i, err := range failures {
		if err == nil {
			continue
		}
		if errors.Is(err, authorization.ErrForbidden) || errors.Is(err, engine.ErrToolDenied) {
			return engine.RetrievalResult{}, err
		}
		status := "failed"
		if errors.Is(err, context.DeadlineExceeded) {
			status = "timeout"
		}
		results[i] = engine.RetrievalResult{Issues: []engine.KnowledgeIssue{{KnowledgeBaseID: items[i].ID, Status: status}}}
	}
	result := mergeRetrievalResults(query, results...)
	return result, result.Validate(query)
}

func (r ResourceRetriever) retrieveLocal(ctx context.Context, query engine.KnowledgeQuery, item resource.KnowledgeBaseSource, vectors *sync.Map) (engine.RetrievalResult, error) {
	if r.Pool == nil || r.Embedder == nil {
		return engine.RetrievalResult{}, errors.New("persistent knowledge index is unavailable")
	}
	state, err := r.ensureCurrentIndex(ctx, item)
	if err != nil {
		return engine.RetrievalResult{}, err
	}
	result := engine.RetrievalResult{Indexes: []engine.KnowledgeIndexState{state.KnowledgeIndexState}}
	if state.GenerationID == "" && state.Status == "ready" {
		return result, errors.New("missing knowledge index generation")
	}
	if state.Status != "ready" {
		result.Issues = []engine.KnowledgeIssue{{KnowledgeBaseID: item.ID, Status: state.Status}}
		return result, nil
	}
	terms := knowledgeTerms(query.Query)
	if len(terms) == 0 {
		return result, fmt.Errorf("knowledge query must contain searchable terms")
	}
	key := [3]string{state.ScopeID, state.ProviderID, state.ModelName}
	load, _ := vectors.LoadOrStore(key, sync.OnceValues(func() ([]float32, error) {
		embedded, err := r.Embedder.Embed(ctx, state.ScopeID, state.ProviderID, state.ModelName, []string{query.Query})
		if err != nil {
			return nil, err
		}
		if len(embedded) != 1 || len(embedded[0]) != embeddingDimensions {
			return nil, errors.New("embedding Provider returned an invalid query vector")
		}
		return embedded[0], nil
	}))
	vector, err := load.(func() ([]float32, error))()
	if err != nil {
		return result, err
	}
	ordered, err := r.searchIndex(ctx, state, query, terms, vector, min(100, max(20, query.TopK*10)))
	if err != nil {
		return result, err
	}
	queryText := strings.Join(strings.Fields(strings.ToLower(query.Query)), " ")
	for rank := range ordered {
		item := &ordered[rank]
		item.chunk.Score = rerankKnowledgeScore(queryText, terms, item.chunk.Title, item.chunk.Content, 1/float64(61+rank), item.titleRank)
		item.citation.Score = item.chunk.Score
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].chunk.Score != ordered[j].chunk.Score {
			return ordered[i].chunk.Score > ordered[j].chunk.Score
		}
		if !ordered[i].updatedAt.Equal(ordered[j].updatedAt) {
			return ordered[i].updatedAt.After(ordered[j].updatedAt)
		}
		return ordered[i].chunk.ID < ordered[j].chunk.ID
	})
	totalBytes := 0
	seenContent := make(map[string]struct{}, len(ordered))
	for _, item := range ordered {
		contentKey := strings.Join(strings.Fields(strings.ToLower(item.chunk.Content)), " ")
		if _, exists := seenContent[contentKey]; exists {
			continue
		}
		if query.TopK > 0 && len(result.Chunks) >= query.TopK ||
			query.MaxContentBytes > 0 && totalBytes+len(item.chunk.Content) > query.MaxContentBytes {
			break
		}
		seenContent[contentKey] = struct{}{}
		result.Chunks = append(result.Chunks, item.chunk)
		result.Citations = append(result.Citations, item.citation)
		totalBytes += len(item.chunk.Content)
	}
	return result, nil
}

func mergeRetrievalResults(query engine.KnowledgeQuery, results ...engine.RetrievalResult) engine.RetrievalResult {
	if len(results) == 1 {
		return results[0].Normalize()
	}
	type ranked struct {
		chunk    engine.KnowledgeChunk
		citation engine.KnowledgeCitation
		score    float64
	}
	byID := map[string]*ranked{}
	merged := engine.RetrievalResult{Indexes: []engine.KnowledgeIndexState{}}
	for _, result := range results {
		merged.Issues = append(merged.Issues, result.Issues...)
		merged.Indexes = append(merged.Indexes, result.Indexes...)
		citations := make(map[string]engine.KnowledgeCitation, len(result.Citations))
		for _, citation := range result.Citations {
			citations[citation.ChunkID] = citation
		}
		for rank, chunk := range result.Chunks {
			entry := byID[chunk.ID]
			if entry == nil {
				citation := citations[chunk.ID]
				entry = &ranked{chunk: chunk, citation: citation}
				byID[chunk.ID] = entry
			}
			entry.score += 1 / float64(60+rank+1)
		}
	}
	ordered := make([]*ranked, 0, len(byID))
	for _, entry := range byID {
		entry.chunk.Score = entry.score
		entry.citation.Score = entry.score
		ordered = append(ordered, entry)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].chunk.Score == ordered[j].chunk.Score {
			return ordered[i].chunk.ID < ordered[j].chunk.ID
		}
		return ordered[i].chunk.Score > ordered[j].chunk.Score
	})
	remaining := query.MaxContentBytes
	if remaining <= 0 {
		remaining = 12000
	}
	seen := map[string]bool{}
	for _, entry := range ordered {
		key := strings.Join(strings.Fields(strings.ToLower(entry.chunk.Content)), " ")
		if seen[key] {
			continue
		}
		if len(merged.Chunks) >= query.TopK && query.TopK > 0 || len(entry.chunk.Content) > remaining {
			continue
		}
		seen[key] = true
		remaining -= len(entry.chunk.Content)
		merged.Chunks = append(merged.Chunks, entry.chunk)
		merged.Citations = append(merged.Citations, entry.citation)
	}
	return merged.Normalize()
}

type difyRecord struct {
	ID         string         `json:"id"`
	DocumentID string         `json:"document_id"`
	SourceURI  string         `json:"source_uri"`
	Content    string         `json:"content"`
	Title      string         `json:"title"`
	Score      *float64       `json:"score"`
	Metadata   map[string]any `json:"metadata"`
	Segment    struct {
		ID         string `json:"id"`
		DocumentID string `json:"document_id"`
		Document   struct {
			ID       string         `json:"id"`
			Name     string         `json:"name"`
			Metadata map[string]any `json:"doc_metadata"`
		} `json:"document"`
		Content string `json:"content"`
	} `json:"segment"`
}

func (r ResourceRetriever) retrieveDify(ctx context.Context, query engine.KnowledgeQuery, item resource.KnowledgeBaseSource) (engine.RetrievalResult, error) {
	if item.BaseURL == "" || item.DatasetID == "" {
		return engine.RetrievalResult{}, errors.New("Dify knowledge source configuration is incomplete")
	}
	if r.Resources == nil {
		return engine.RetrievalResult{}, errors.New("knowledge resource reader is unavailable")
	}
	var secretReader interface {
		RevealSecret(context.Context, string) ([]byte, error)
	}
	secretReader, _ = r.Resources.(interface {
		RevealSecret(context.Context, string) ([]byte, error)
	})
	if secretReader == nil {
		return engine.RetrievalResult{}, errors.New("Dify credential reader is unavailable")
	}
	secret, err := secretReader.RevealSecret(ctx, item.ID)
	if err != nil {
		return engine.RetrievalResult{}, err
	}
	var values map[string]any
	if json.Unmarshal(secret, &values) != nil {
		return engine.RetrievalResult{}, errors.New("Dify credential is invalid")
	}
	apiKey, _ := values["api_key"].(string)
	if apiKey == "" {
		apiKey, _ = values["token"].(string)
	}
	return r.queryDify(ctx, query, item, apiKey)
}

func (r ResourceRetriever) queryDify(ctx context.Context, query engine.KnowledgeQuery, item resource.KnowledgeBaseSource, apiKey string) (engine.RetrievalResult, error) {
	if apiKey == "" {
		return engine.RetrievalResult{}, errors.New("Dify API key is not configured")
	}
	parsed, err := url.Parse(item.BaseURL)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return engine.RetrievalResult{}, errors.New("invalid Dify API base URL")
	}
	if !strings.HasSuffix(strings.TrimRight(parsed.Path, "/"), "/v1") {
		parsed.Path = strings.TrimRight(parsed.Path, "/") + "/v1"
	}
	base := strings.TrimRight(parsed.String(), "/") + "/datasets/" + url.PathEscape(item.DatasetID) + "/retrieve"
	topK := query.TopK
	if item.TopK > 0 && item.TopK < topK {
		topK = item.TopK
	}
	if topK <= 0 {
		topK = 5
	}
	if topK > 20 {
		topK = 20
	}
	searchMethod := item.SearchMethod
	if searchMethod == "" {
		searchMethod = "hybrid_search"
	}
	retrievalModel := map[string]any{"search_method": searchMethod, "reranking_enable": false, "top_k": topK, "score_threshold_enabled": item.ScoreThresholdOn, "score_threshold": item.ScoreThreshold}
	if len(query.MetadataFilters) > 0 {
		conditions := make([]map[string]any, 0, len(query.MetadataFilters))
		for key, value := range query.MetadataFilters {
			conditions = append(conditions, map[string]any{"name": key, "comparison_operator": "is", "value": value})
		}
		retrievalModel["metadata_filtering_conditions"] = map[string]any{"logical_operator": "and", "conditions": conditions}
	}
	payload := map[string]any{"query": query.Query, "retrieval_model": retrievalModel}
	body, _ := json.Marshal(payload)
	httpClient := r.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base, strings.NewReader(string(body)))
	if err != nil {
		return engine.RetrievalResult{}, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return engine.RetrievalResult{}, fmt.Errorf("retrieve Dify knowledge: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return engine.RetrievalResult{}, fmt.Errorf("Dify knowledge retrieval returned HTTP %d", resp.StatusCode)
	}
	limited := io.LimitReader(resp.Body, int64(query.MaxContentBytes)*4+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return engine.RetrievalResult{}, err
	}
	var response struct {
		Records []difyRecord `json:"records"`
	}
	if err := json.Unmarshal(raw, &response); err != nil || response.Records == nil {
		return engine.RetrievalResult{}, errors.New("Dify knowledge retrieval returned invalid JSON")
	}
	return recordsResult(item.ID, response.Records, query)
}

func sourceURI(metadata map[string]any) string {
	for _, key := range []string{"source_uri", "url", "path", "source_url"} {
		if value, ok := metadata[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func (r ResourceRetriever) retrieveAgent(ctx context.Context, query engine.KnowledgeQuery, item resource.KnowledgeBaseSource) (engine.RetrievalResult, error) {
	if r.AgentCall == nil || item.AgentRef == "" {
		return engine.RetrievalResult{}, errors.New("Agent knowledge source requires an MCP retrieval service")
	}
	tool := item.SearchTool
	if tool == "" {
		tool = "knowledge_search"
	}
	raw, err := r.AgentCall(ctx, item.AgentRef, tool, map[string]any{"knowledge_base_id": item.ID, "source_type": item.SourceType, "source_id": item.DatasetID, "query": query.Query, "top_k": query.TopK, "metadata_filters": query.MetadataFilters})
	if err != nil {
		return engine.RetrievalResult{}, err
	}
	var response struct {
		Records []difyRecord `json:"records"`
		Chunks  []difyRecord `json:"chunks"`
	}
	if err := json.Unmarshal(raw, &response); err != nil || (response.Records == nil && response.Chunks == nil) {
		return engine.RetrievalResult{}, errors.New("Agent knowledge retrieval returned invalid JSON")
	}
	if len(response.Chunks) > 0 {
		return recordsResult(item.ID, response.Chunks, query)
	}
	return recordsResult(item.ID, response.Records, query)
}

func recordsResult(base string, records []difyRecord, query engine.KnowledgeQuery) (engine.RetrievalResult, error) {
	result := engine.RetrievalResult{}
	seen := map[string]bool{}
	for _, record := range records {
		segment := record.Segment
		content := cmp.Or(record.Content, segment.Content)
		if strings.TrimSpace(content) == "" {
			continue
		}
		metadata := record.Metadata
		if metadata == nil {
			metadata = segment.Document.Metadata
		}
		uri := cmp.Or(record.SourceURI, sourceURI(metadata), sourceURI(segment.Document.Metadata))
		doc := cmp.Or(segment.DocumentID, segment.Document.ID, record.DocumentID, stringValue(metadata["document_id"]))
		title := cmp.Or(record.Title, segment.Document.Name, doc)
		if doc == "" {
			// A title alone cannot identify a document.
			doc = fmt.Sprintf("source:%x", sha256.Sum256([]byte(cmp.Or(uri, content))))
		}
		part := cmp.Or(segment.ID, record.ID)
		if part == "" {
			part = fmt.Sprintf("content:%x", sha256.Sum256([]byte(content)))
		}
		id := url.QueryEscape(base) + ":" + url.QueryEscape(doc) + ":" + url.QueryEscape(part)
		if seen[id] {
			continue
		}
		seen[id] = true
		score := valueScore(record.Score)
		result.Chunks = append(result.Chunks, engine.KnowledgeChunk{ID: id, KnowledgeBaseID: base, DocumentID: doc, Title: title, Content: content, SourceURI: uri, Score: score, Metadata: metadata, Untrusted: true})
		result.Citations = append(result.Citations, engine.KnowledgeCitation{ChunkID: id, Title: title, SourceURI: uri, Score: score})
	}
	return result.Normalize(), result.Validate(query)
}

func stringValue(value any) string { text, _ := value.(string); return strings.TrimSpace(text) }
func valueScore(score *float64) float64 {
	if score == nil {
		return 0
	}
	return *score
}

func (r ResourceRetriever) readKnowledgeBaseSource(ctx context.Context, filter authorization.ResourceFilter, id string) (resource.KnowledgeBaseSource, error) {
	if r.Sources != nil {
		item, err := r.Sources.GetKnowledgeBaseSource(ctx, id)
		if errors.Is(err, resource.ErrNotFound) {
			return resource.KnowledgeBaseSource{}, authorization.ErrForbidden
		}
		if err != nil {
			return resource.KnowledgeBaseSource{}, err
		}
		if !resourceAllowed(filter, item.ScopeID, item.ID) || item.Kind != "KnowledgeBase" || item.Status != "active" {
			return resource.KnowledgeBaseSource{}, authorization.ErrForbidden
		}
		return item, nil
	}
	item, err := r.Resources.Get(ctx, id)
	if errors.Is(err, resource.ErrNotFound) {
		return resource.KnowledgeBaseSource{}, authorization.ErrForbidden
	}
	if err != nil {
		return resource.KnowledgeBaseSource{}, err
	}
	if !resourceAllowed(filter, item.ScopeID, item.ID) || item.Kind != "KnowledgeBase" || item.Status != "active" {
		return resource.KnowledgeBaseSource{}, authorization.ErrForbidden
	}
	config, hash, err := parseIndexConfig(item.Config)
	if err != nil {
		return resource.KnowledgeBaseSource{}, err
	}
	return resource.KnowledgeBaseSource{ID: item.ID, ScopeID: item.ScopeID, Kind: item.Kind, Status: item.Status,
		SourceType: "local", SourceHash: hash, EmbeddingProviderID: config.EmbeddingProviderID, EmbeddingModel: config.EmbeddingModel,
		DocumentCount: len(config.Documents)}, nil
}

func resourceAllowed(filter authorization.ResourceFilter, scopeID, resourceID string) bool {
	if len(filter.ScopeIDs) == 0 && len(filter.ResourceIDs) == 0 {
		return true
	}
	return filter.Allows(scopeID, resourceID)
}

func parseIndexConfig(raw map[string]any) (indexConfig, string, error) {
	config, err := decodeIndexConfig(raw)
	if err != nil {
		return indexConfig{}, "", err
	}
	hashInput, err := json.Marshal(struct {
		Provider string     `json:"provider"`
		Model    string     `json:"model"`
		Docs     []Document `json:"documents"`
	}{config.EmbeddingProviderID, config.EmbeddingModel, config.Documents})
	if err != nil {
		return indexConfig{}, "", err
	}
	digest := sha256.Sum256(hashInput)
	return config, hex.EncodeToString(digest[:]), nil
}

func decodeIndexConfig(raw map[string]any) (indexConfig, error) {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return indexConfig{}, err
	}
	var config indexConfig
	if err := json.Unmarshal(encoded, &config); err != nil {
		return indexConfig{}, fmt.Errorf("decode knowledge base configuration: %w", err)
	}
	if config.EmbeddingProviderID == "" || config.EmbeddingModel == "" {
		return indexConfig{}, fmt.Errorf("knowledge base embedding Provider and model are required")
	}
	return config, nil
}

func (r ResourceRetriever) ensureCurrentIndex(ctx context.Context, item resource.KnowledgeBaseSource) (IndexState, error) {
	if item.SourceType != "local" {
		return IndexState{}, errors.New("external knowledge sources do not use the local index")
	}
	if item.SourceHash == "" || item.EmbeddingProviderID == "" || item.EmbeddingModel == "" {
		return IndexState{}, fmt.Errorf("knowledge base source metadata is incomplete")
	}
	if err := r.validateProviderScope(ctx, item.ScopeID, item.EmbeddingProviderID); err != nil {
		return IndexState{}, err
	}
	var state IndexState
	err := r.Pool.QueryRow(ctx, `SELECT knowledge_base_id,status,document_count,chunk_count,error_message,updated_at,
		COALESCE(generation_id::text,''),source_hash,provider_id,model_name
		FROM knowledge_indexes WHERE knowledge_base_id=$1`, item.ID).Scan(
		&state.KnowledgeBaseID, &state.Status, &state.DocumentCount, &state.ChunkCount,
		&state.Error, &state.UpdatedAt, &state.GenerationID, &state.SourceHash, &state.ProviderID, &state.ModelName)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return IndexState{}, err
	}
	stale := errors.Is(err, pgx.ErrNoRows) || state.SourceHash != item.SourceHash ||
		state.ProviderID != item.EmbeddingProviderID || state.ModelName != item.EmbeddingModel
	if stale {
		if err := r.queueIndex(ctx, item); err != nil {
			return IndexState{}, err
		}
		return IndexState{KnowledgeIndexState: engine.KnowledgeIndexState{
			KnowledgeBaseID: item.ID, Status: "pending", DocumentCount: item.DocumentCount, UpdatedAt: time.Now().UTC(),
		}, ProviderID: item.EmbeddingProviderID, ModelName: item.EmbeddingModel, SourceHash: item.SourceHash, ScopeID: item.ScopeID}, nil
	}
	state.ScopeID = item.ScopeID
	return state, nil
}

func (r ResourceRetriever) validateProviderScope(ctx context.Context, scopeID, providerID string) error {
	var allowed bool
	err := r.Pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM providers WHERE id=$1 AND deleted_at IS NULL AND resource_scope_contains(scope_id,$2)
	)`, providerID, scopeID).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return authorization.ErrForbidden
	}
	return nil
}

func (r ResourceRetriever) queueIndex(ctx context.Context, item resource.KnowledgeBaseSource) error {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `INSERT INTO knowledge_indexes(knowledge_base_id,source_hash,provider_id,model_name,status,document_count)
		VALUES($1,$2,$3,$4,'pending',$5)
		ON CONFLICT(knowledge_base_id) DO UPDATE SET generation_id=CASE WHEN knowledge_indexes.source_hash<>EXCLUDED.source_hash THEN NULL ELSE knowledge_indexes.generation_id END,
		source_hash=EXCLUDED.source_hash,provider_id=EXCLUDED.provider_id,
		model_name=EXCLUDED.model_name,status='pending',document_count=EXCLUDED.document_count,error_message='',updated_at=now()
		WHERE knowledge_indexes.source_hash<>EXCLUDED.source_hash OR knowledge_indexes.provider_id<>EXCLUDED.provider_id OR knowledge_indexes.model_name<>EXCLUDED.model_name OR knowledge_indexes.status='failed'`,
		item.ID, item.SourceHash, item.EmbeddingProviderID, item.EmbeddingModel, item.DocumentCount)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO knowledge_index_jobs(knowledge_base_id,source_hash,status,attempt,lease_owner,lease_expires_at,available_at,error_message,updated_at)
		VALUES($1,$2,'queued',0,'',NULL,now(),'',
		now())
		ON CONFLICT(knowledge_base_id) DO UPDATE SET source_hash=EXCLUDED.source_hash,generation_id=NULL,next_chunk=0,status='queued',attempt=0,
		lease_owner='',lease_expires_at=NULL,available_at=now(),error_message='',updated_at=now()
			WHERE knowledge_index_jobs.source_hash<>EXCLUDED.source_hash OR knowledge_index_jobs.status IN ('failed','succeeded')`, item.ID, item.SourceHash)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r ResourceRetriever) IndexState(ctx context.Context, knowledgeBaseID string) (engine.KnowledgeIndexState, error) {
	filter, ok := authorization.ResourceUseFilterFromContext(ctx)
	if !ok {
		filter, ok = authorization.ResourceFilterFromContext(ctx)
		ok = ok && filter.Permission == authorization.ResourceUse
	}
	if !ok {
		return engine.KnowledgeIndexState{}, authorization.ErrForbidden
	}
	if r.Resources == nil && r.Sources == nil {
		return engine.KnowledgeIndexState{}, errors.New("knowledge resource reader is unavailable")
	}
	item, err := r.readKnowledgeBaseSource(ctx, filter, knowledgeBaseID)
	if err != nil {
		return engine.KnowledgeIndexState{}, err
	}
	if item.SourceType != "local" {
		return engine.KnowledgeIndexState{KnowledgeBaseID: item.ID, Status: "external", DocumentCount: item.DocumentCount}, nil
	}
	if r.Pool == nil {
		return engine.KnowledgeIndexState{}, errors.New("persistent knowledge index is unavailable")
	}
	state, err := r.ensureCurrentIndex(ctx, item)
	return state.KnowledgeIndexState, err
}

func (r ResourceRetriever) RequestIndex(ctx context.Context, knowledgeBaseID string) (engine.KnowledgeIndexState, error) {
	filter, ok := authorization.ResourceFilterFromContext(ctx)
	if !ok || filter.Permission != authorization.ResourceUpdate {
		return engine.KnowledgeIndexState{}, authorization.ErrForbidden
	}
	if r.Resources == nil && r.Sources == nil {
		return engine.KnowledgeIndexState{}, errors.New("knowledge resource reader is unavailable")
	}
	item, err := r.readKnowledgeBaseSource(ctx, filter, knowledgeBaseID)
	if err != nil {
		return engine.KnowledgeIndexState{}, err
	}
	if item.SourceType != "local" {
		return engine.KnowledgeIndexState{}, errors.New("external knowledge sources do not use the local index")
	}
	if r.Pool == nil {
		return engine.KnowledgeIndexState{}, errors.New("persistent knowledge index is unavailable")
	}
	if item.SourceHash == "" {
		return engine.KnowledgeIndexState{}, fmt.Errorf("knowledge base source metadata is incomplete")
	}
	if err := r.queueIndex(ctx, item); err != nil {
		return engine.KnowledgeIndexState{}, err
	}
	return engine.KnowledgeIndexState{KnowledgeBaseID: item.ID, Status: "pending", DocumentCount: item.DocumentCount}, nil
}

type indexedCandidate struct {
	chunk     engine.KnowledgeChunk
	citation  engine.KnowledgeCitation
	titleRank float64
	updatedAt time.Time
}

func (r ResourceRetriever) searchIndex(ctx context.Context, state IndexState, query engine.KnowledgeQuery, terms []string, vector []float32, limit int) ([]indexedCandidate, error) {
	metadataFilters := query.MetadataFilters
	if metadataFilters == nil {
		metadataFilters = map[string]string{}
	}
	filter, err := json.Marshal(metadataFilters)
	if err != nil {
		return nil, err
	}
	rows, err := r.Pool.Query(ctx, `
		WITH lexical AS (
			SELECT chunk_id, row_number() OVER (
				ORDER BY (SELECT count(*) FROM unnest($4::text[]) term WHERE term=ANY(c.terms)) DESC,
					updated_at DESC NULLS LAST, chunk_id
			) AS rank,
			(SELECT count(*) FROM unnest($4::text[]) term WHERE position(term in lower(c.title)) > 0) AS title_rank
			FROM knowledge_chunks c
			WHERE generation_id=$1::uuid AND knowledge_base_id=$2
			  AND c.metadata @> $3::jsonb AND c.terms && $4::text[]
				ORDER BY (SELECT count(*) FROM unnest($4::text[]) term WHERE term=ANY(c.terms)) DESC,
					updated_at DESC NULLS LAST,chunk_id
			LIMIT $6
		), semantic AS (
			SELECT chunk_id, row_number() OVER (ORDER BY embedding OPERATOR(public.<=>) $5::public.vector(1536), chunk_id) AS rank
			FROM knowledge_chunks c
			WHERE generation_id=$1::uuid AND knowledge_base_id=$2 AND c.metadata @> $3::jsonb
			ORDER BY embedding OPERATOR(public.<=>) $5::public.vector(1536)
			LIMIT $6
		), fused AS (
			SELECT chunk_id, sum(score) AS score, max(title_rank) AS title_rank
			FROM (
				SELECT chunk_id, 1.0/(60+rank) AS score, 0::bigint AS title_rank FROM semantic
				UNION ALL
				SELECT lexical.chunk_id, 1.0/(60+lexical.rank), lexical.title_rank FROM lexical
			) ranked
			GROUP BY chunk_id
		)
		SELECT c.chunk_id,c.document_id,c.title,c.content,c.source_uri,c.position_start,c.position_end,
			c.metadata::text,c.updated_at,fused.score,fused.title_rank
		FROM fused JOIN knowledge_chunks c ON c.chunk_id=fused.chunk_id AND c.generation_id=$1::uuid AND c.knowledge_base_id=$2
		ORDER BY fused.score DESC,fused.title_rank DESC,c.updated_at DESC NULLS LAST,c.chunk_id
		LIMIT $6`, state.GenerationID, state.KnowledgeBaseID, filter, terms, vectorLiteral(vector), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := make([]indexedCandidate, 0, limit)
	for rows.Next() {
		var chunk engine.KnowledgeChunk
		var metadata string
		var start, end int
		var score, titleRank float64
		var updatedAt *time.Time
		if err := rows.Scan(&chunk.ID, &chunk.DocumentID, &chunk.Title, &chunk.Content, &chunk.SourceURI, &start, &end,
			&metadata, &updatedAt, &score, &titleRank); err != nil {
			return nil, err
		}
		chunk.KnowledgeBaseID, chunk.Score, chunk.Untrusted = state.KnowledgeBaseID, score, true
		if err := json.Unmarshal([]byte(metadata), &chunk.Metadata); err != nil {
			return nil, err
		}
		results = append(results, indexedCandidate{
			chunk:     chunk,
			citation:  engine.KnowledgeCitation{ChunkID: chunk.ID, Title: chunk.Title, SourceURI: chunk.SourceURI, Start: start, End: end, Score: score},
			titleRank: titleRank, updatedAt: time.Time{},
		})
		if updatedAt != nil {
			results[len(results)-1].updatedAt = *updatedAt
		}
	}
	return results, rows.Err()
}

func vectorLiteral(vector []float32) string {
	var builder strings.Builder
	builder.WriteByte('[')
	for i, value := range vector {
		if i > 0 {
			builder.WriteByte(',')
		}
		fmt.Fprintf(&builder, "%.8f", value)
	}
	builder.WriteByte(']')
	return builder.String()
}
