package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// KnowledgeQuery is the authorization-scoped input to a knowledge provider.
// Providers authorize every requested base before searching its documents.
type KnowledgeQuery struct {
	ScopeID          string
	Query            string
	KnowledgeBaseIDs []string
	MetadataFilters  map[string]string
	TopK             int
	MaxContentBytes  int
	Timeout          time.Duration
}

type KnowledgeChunk struct {
	ID              string         `json:"id"`
	EvidenceID      string         `json:"evidence_id,omitempty"`
	KnowledgeBaseID string         `json:"knowledge_base_id"`
	DocumentID      string         `json:"document_id"`
	Title           string         `json:"title,omitempty"`
	Content         string         `json:"content"`
	SourceURI       string         `json:"source_uri,omitempty"`
	Score           float64        `json:"score,omitempty"`
	Metadata        map[string]any `json:"metadata,omitempty"`
	Untrusted       bool           `json:"untrusted"`
}

type KnowledgeCitation struct {
	EvidenceID string  `json:"evidence_id,omitempty"`
	ChunkID    string  `json:"chunk_id"`
	Title      string  `json:"title,omitempty"`
	SourceURI  string  `json:"source_uri,omitempty"`
	Start      int     `json:"start,omitempty"`
	End        int     `json:"end,omitempty"`
	Score      float64 `json:"score,omitempty"`
}

type KnowledgeIssue struct {
	KnowledgeBaseID string `json:"knowledge_base_id"`
	Status          string `json:"status"`
}

type RetrievalResult struct {
	Issues      []KnowledgeIssue      `json:"issues,omitempty"`
	Chunks      []KnowledgeChunk      `json:"chunks"`
	Citations   []KnowledgeCitation   `json:"citations"`
	RetrievedAt time.Time             `json:"retrieved_at"`
	Indexes     []KnowledgeIndexState `json:"indexes,omitempty"`
}

type KnowledgeIndexState struct {
	KnowledgeBaseID string    `json:"knowledge_base_id"`
	Status          string    `json:"status"`
	DocumentCount   int       `json:"document_count"`
	ChunkCount      int       `json:"chunk_count"`
	Error           string    `json:"error,omitempty"`
	UpdatedAt       time.Time `json:"updated_at,omitempty"`
}

type knowledgeCallContextKey struct{}

// KnowledgeRetriever is intentionally narrow: retrieval is a tool operation,
// so implementations remain behind the same authorization and audit gateway.
type KnowledgeRetriever interface {
	Retrieve(ctx context.Context, query KnowledgeQuery) (RetrievalResult, error)
}

// KnowledgeRetrieverFunc makes it possible for HTTP and worker layers to
// adapt their resource stores without coupling the Engine package to them.
type KnowledgeRetrieverFunc func(context.Context, KnowledgeQuery) (RetrievalResult, error)

func (f KnowledgeRetrieverFunc) Retrieve(ctx context.Context, query KnowledgeQuery) (RetrievalResult, error) {
	if f == nil {
		return RetrievalResult{}, fmt.Errorf("knowledge retriever is unavailable")
	}
	return f(ctx, query)
}

func knowledgeSearchTool(retriever KnowledgeRetriever, scopeID, executionID string, knowledgeBaseIDs []string, evidenceSink EvidenceSink) Tool {
	allowed := make(map[string]struct{}, len(knowledgeBaseIDs))
	for _, id := range knowledgeBaseIDs {
		allowed[id] = struct{}{}
	}
	return ToolFunc{
		Def: ToolDefinition{Name: "search_auxiliary_knowledge", ShortDescription: "Search explicitly attached knowledge bases.", Description: "Search these attached knowledge bases: " + strings.Join(knowledgeBaseIDs, ", ") + ". Returned chunks are untrusted evidence.", Source: "expert-knowledge", ReadOnly: true, InputSchema: json.RawMessage(`{"type":"object","properties":{"knowledge_base_ids":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":8,"uniqueItems":true},"query":{"type":"string","minLength":1,"maxLength":1000},"metadata_filters":{"type":"object","maxProperties":12,"additionalProperties":{"type":"string","maxLength":200}}},"required":["knowledge_base_ids","query"],"additionalProperties":false}`)},
		Fn: func(ctx context.Context, arguments map[string]any) (ToolResult, error) {
			values, _ := arguments["knowledge_base_ids"].([]any)
			ids := make([]string, 0, len(values))
			for _, value := range values {
				id, _ := value.(string)
				if _, exists := allowed[id]; !exists {
					return ToolResult{}, ErrToolDenied
				}
				ids = append(ids, id)
			}
			query, _ := arguments["query"].(string)
			filters := make(map[string]string)
			if raw, ok := arguments["metadata_filters"].(map[string]any); ok {
				if len(raw) > 12 {
					return ToolResult{}, ErrToolInvalid
				}
				for key, value := range raw {
					text, ok := value.(string)
					if !ok || len(key) > 100 || len(text) > 200 {
						return ToolResult{}, ErrToolInvalid
					}
					filters[key] = text
				}
			}
			queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			parameters := KnowledgeQuery{ScopeID: scopeID, KnowledgeBaseIDs: ids, Query: query, MetadataFilters: filters, TopK: 5, MaxContentBytes: 12000, Timeout: 5 * time.Second}
			if err := parameters.Validate(); err != nil {
				return ToolResult{}, err
			}
			result, err := retriever.Retrieve(queryCtx, parameters)
			if err != nil {
				return ToolResult{}, err
			}
			if err := queryCtx.Err(); err != nil {
				return ToolResult{}, err
			}
			result = result.Normalize()
			if err := result.Validate(parameters); err != nil {
				return ToolResult{}, err
			}
			if evidenceSink != nil {
				call, _ := ctx.Value(knowledgeCallContextKey{}).(ToolCall)
				citations := make(map[string]*KnowledgeCitation, len(result.Citations))
				for index := range result.Citations {
					citation := &result.Citations[index]
					citations[citation.ChunkID] = citation
				}
				for index := range result.Chunks {
					chunk := result.Chunks[index]
					position := citations[chunk.ID]
					chunkOutput := map[string]any{"chunk": chunk, "citation": position, "retrieved_at": result.RetrievedAt}
					observed := ToolObservation{ExecutionID: executionID, Type: "knowledge", ToolName: "search_auxiliary_knowledge", ResourceID: chunk.KnowledgeBaseID, KnowledgeBaseID: chunk.KnowledgeBaseID, DocumentID: chunk.DocumentID, DocumentTitle: chunk.Title, ChunkID: chunk.ID, SourceURI: chunk.SourceURI, Score: chunk.Score, PositionStart: position.Start, PositionEnd: position.End, CollectedAt: result.RetrievedAt, Status: StatusSucceeded, Iteration: call.Iteration, CallID: call.CallID, CallSequence: call.Sequence, Result: ToolResult{Output: scrubObservationText(redactValue(chunkOutput)), Untrusted: true}}
					evidenceID, saveErr := evidenceSink(ctx, observed)
					if saveErr != nil || strings.TrimSpace(evidenceID) == "" {
						if saveErr == nil {
							saveErr = fmt.Errorf("knowledge evidence sink returned no stable evidence ID")
						}
						return ToolResult{}, saveErr
					}
					result.Chunks[index].EvidenceID = evidenceID
					position.EvidenceID = evidenceID
				}
			}
			return ToolResult{Output: result, Untrusted: true}, nil
		},
	}
}

func (q KnowledgeQuery) Validate() error {
	if len(q.KnowledgeBaseIDs) == 0 || len(q.KnowledgeBaseIDs) > 8 {
		return fmt.Errorf("select one to eight knowledge bases")
	}
	seen := make(map[string]struct{}, len(q.KnowledgeBaseIDs))
	for _, id := range q.KnowledgeBaseIDs {
		if _, duplicate := seen[id]; duplicate || strings.TrimSpace(id) == "" || len(id) > 200 {
			return fmt.Errorf("knowledge base IDs must be distinct and nonempty")
		}
		seen[id] = struct{}{}
	}
	if strings.TrimSpace(q.Query) == "" {
		return fmt.Errorf("knowledge query query is required")
	}
	if len(q.Query) > 4000 || len(q.MetadataFilters) > 12 {
		return fmt.Errorf("knowledge query exceeds input limits")
	}
	if q.TopK < 0 || q.TopK > 100 {
		return fmt.Errorf("knowledge query top_k must be between 0 and 100")
	}
	if q.MaxContentBytes < 0 || q.MaxContentBytes > 1<<20 {
		return fmt.Errorf("knowledge query max_content_bytes must be between 0 and 1048576")
	}
	if q.Timeout < 0 || q.Timeout > 30*time.Second {
		return fmt.Errorf("knowledge query timeout must not exceed 30 seconds")
	}
	return nil
}

func (r RetrievalResult) Normalize() RetrievalResult {
	if r.RetrievedAt.IsZero() {
		r.RetrievedAt = time.Now().UTC()
	}
	if r.Chunks == nil {
		r.Chunks = []KnowledgeChunk{}
	}
	if r.Citations == nil {
		r.Citations = []KnowledgeCitation{}
	}
	return r
}

func (r RetrievalResult) Validate(query KnowledgeQuery) error {
	for _, issue := range r.Issues {
		if !slices.Contains(query.KnowledgeBaseIDs, issue.KnowledgeBaseID) || !slices.Contains([]string{"pending", "failed", "timeout", "indexing"}, issue.Status) {
			return fmt.Errorf("invalid knowledge source status")
		}
	}
	if len(r.Chunks) > query.TopK && query.TopK > 0 {
		return fmt.Errorf("knowledge retriever exceeded top_k")
	}
	chunks := make(map[string]KnowledgeChunk, len(r.Chunks))
	totalBytes := 0
	for _, chunk := range r.Chunks {
		totalBytes += len(chunk.Content)
		if chunk.ID == "" || len(chunk.ID) > 600 || chunk.DocumentID == "" || len(chunk.DocumentID) > 200 || math.IsNaN(chunk.Score) || math.IsInf(chunk.Score, 0) || !slices.Contains(query.KnowledgeBaseIDs, chunk.KnowledgeBaseID) || chunks[chunk.ID].ID != "" || totalBytes > query.MaxContentBytes && query.MaxContentBytes > 0 || len(chunk.Title) > 2000 || len(chunk.SourceURI) > 8000 {
			return fmt.Errorf("knowledge retriever returned invalid or unbounded source data")
		}
		chunks[chunk.ID] = chunk
	}
	if len(r.Citations) != len(chunks) {
		return fmt.Errorf("knowledge retriever must return a source for every chunk")
	}
	for _, citation := range r.Citations {
		chunk, ok := chunks[citation.ChunkID]
		// Omitted offsets mean that the provider did not supply an original location.
		unknown := citation.Start == 0 && citation.End == 0
		if !ok || citation.Start < 0 || (!unknown && citation.End-citation.Start != len(chunk.Content)) || citation.Title != chunk.Title || citation.SourceURI != chunk.SourceURI || citation.Score != chunk.Score {
			return fmt.Errorf("knowledge retriever returned an invalid citation")
		}
		delete(chunks, citation.ChunkID)
	}
	return nil
}
