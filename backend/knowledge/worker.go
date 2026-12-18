package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"opsseek/backend/authorization"
)

type IndexWorker struct {
	Retriever     ResourceRetriever
	Owner         string
	LeaseDuration time.Duration
	BatchSize     int
}

type indexJob struct {
	KnowledgeBaseID string
	SourceHash      string
	GenerationID    string
	NextChunk       int
	Attempt         int
	MaxAttempts     int
}

func (w IndexWorker) Process(ctx context.Context, id string) (bool, error) {
	if w.Retriever.Pool == nil || w.Retriever.Resources == nil || w.Retriever.Embedder == nil || w.Owner == "" {
		return false, errors.New("knowledge index worker is not configured")
	}
	job, claimed, err := w.claim(ctx, id)
	if err != nil {
		if claimed {
			return true, errors.Join(err, w.fail(ctx, job, err))
		}
		return false, err
	}
	if !claimed {
		return claimed, err
	}
	if err := w.index(ctx, job); err != nil {
		markErr := w.fail(ctx, job, err)
		return true, errors.Join(err, markErr)
	}
	return true, nil
}

func (w IndexWorker) claim(ctx context.Context, id string) (indexJob, bool, error) {
	lease := w.leaseDuration()
	if _, err := w.Retriever.Pool.Exec(ctx, `UPDATE knowledge_index_jobs SET status='failed',lease_owner='',lease_expires_at=NULL,
		error_message='worker lease expired after retry limit',updated_at=now()
		WHERE status='leased' AND lease_expires_at<now() AND attempt>=max_attempts`); err != nil {
		return indexJob{}, false, err
	}
	if _, err := w.Retriever.Pool.Exec(ctx, `UPDATE knowledge_indexes i SET status='failed',error_message=j.error_message,updated_at=now()
		FROM knowledge_index_jobs j WHERE j.knowledge_base_id=i.knowledge_base_id AND j.source_hash=i.source_hash
		AND j.status='failed' AND i.status='indexing'`); err != nil {
		return indexJob{}, false, err
	}
	var job indexJob
	err := w.Retriever.Pool.QueryRow(ctx, `WITH candidate AS (
		SELECT knowledge_base_id FROM knowledge_index_jobs
		WHERE knowledge_base_id=$3 AND ((status='queued' AND available_at<=now()) OR (status='leased' AND lease_expires_at<now()))
		  AND attempt<max_attempts
		ORDER BY available_at,updated_at FOR UPDATE SKIP LOCKED LIMIT 1
	)
	UPDATE knowledge_index_jobs j SET status='leased',attempt=j.attempt+1,lease_owner=$1,
		generation_id=COALESCE(j.generation_id,gen_random_uuid()),lease_expires_at=now()+make_interval(secs=>$2::double precision/1000),updated_at=now()
	FROM candidate WHERE j.knowledge_base_id=candidate.knowledge_base_id
		RETURNING j.knowledge_base_id,j.source_hash,j.generation_id::text,j.next_chunk,j.attempt,j.max_attempts`, w.Owner, lease.Milliseconds(), id).Scan(
		&job.KnowledgeBaseID, &job.SourceHash, &job.GenerationID, &job.NextChunk, &job.Attempt, &job.MaxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return indexJob{}, false, nil
	}
	if err != nil {
		return indexJob{}, false, err
	}
	_, err = w.Retriever.Pool.Exec(ctx, `UPDATE knowledge_indexes SET status='indexing',error_message='',updated_at=now()
		WHERE knowledge_base_id=$1 AND source_hash=$2`, job.KnowledgeBaseID, job.SourceHash)
	if err == nil {
		_, err = w.Retriever.Pool.Exec(ctx, `DELETE FROM knowledge_chunks c WHERE c.created_at<now()-interval '1 day'
			AND NOT EXISTS (SELECT 1 FROM knowledge_indexes i WHERE i.generation_id=c.generation_id)
			AND NOT EXISTS (SELECT 1 FROM knowledge_index_jobs j WHERE j.generation_id=c.generation_id AND j.status IN ('queued','leased'))`)
	}
	return job, true, err
}

func (w IndexWorker) index(ctx context.Context, job indexJob) error {
	item, err := w.Retriever.Resources.Get(ctx, job.KnowledgeBaseID)
	if err != nil {
		return fmt.Errorf("read knowledge base: %w", err)
	}
	if item.Kind != "KnowledgeBase" || item.Status != "active" {
		return errors.New("knowledge base is not active")
	}
	config, err := decodeIndexConfig(item.Config)
	if err != nil {
		return err
	}
	source, err := w.Retriever.readKnowledgeBaseSource(ctx, authorization.ResourceFilter{}, job.KnowledgeBaseID)
	if err != nil {
		return fmt.Errorf("read knowledge base index metadata: %w", err)
	}
	if source.SourceHash != job.SourceHash {
		return errors.New("knowledge base changed while index job was queued")
	}
	if source.SourceType != "local" {
		return errors.New("external knowledge sources cannot be indexed locally")
	}
	if err := w.Retriever.validateProviderScope(ctx, item.ScopeID, config.EmbeddingProviderID); err != nil {
		return fmt.Errorf("embedding Provider is outside the knowledge base scope: %w", err)
	}
	generation := job.GenerationID
	if generation == "" {
		return errors.New("knowledge index job has no generation")
	}
	batchSize := w.BatchSize
	if batchSize <= 0 || batchSize > 64 {
		batchSize = 32
	}
	skipChunks := job.NextChunk
	batch := make([]sourceDocument, 0, batchSize)
	writeBatch := func(batch []sourceDocument) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := w.renew(ctx, job); err != nil {
			return err
		}
		input := make([]string, len(batch))
		for i := range batch {
			input[i] = batch[i].Title + "\n" + batch[i].Content
		}
		vectors, err := w.Retriever.Embedder.Embed(ctx, item.ScopeID, config.EmbeddingProviderID, config.EmbeddingModel, input)
		if err != nil {
			return fmt.Errorf("embed knowledge chunks: %w", err)
		}
		if len(vectors) != len(batch) {
			return errors.New("embedding Provider returned an incomplete batch")
		}
		if err := w.renew(ctx, job); err != nil {
			return err
		}
		tx, err := w.Retriever.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		for i, chunk := range batch {
			if len(vectors[i]) != embeddingDimensions {
				_ = tx.Rollback(ctx)
				return errors.New("embedding Provider returned an invalid vector")
			}
			metadata, err := json.Marshal(chunk.Metadata)
			if err != nil {
				_ = tx.Rollback(ctx)
				return err
			}
			chunkID := fmt.Sprintf("%s:%s:%d", item.ID, chunk.ID, chunk.PositionStart)
			updatedAt := ""
			if !chunk.UpdatedAt.IsZero() {
				updatedAt = chunk.UpdatedAt.Format(time.RFC3339Nano)
			}
			_, err = tx.Exec(ctx, `INSERT INTO knowledge_chunks(generation_id,knowledge_base_id,chunk_id,document_id,ordinal,title,content,source_uri,position_start,position_end,metadata,terms,embedding,updated_at)
				VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12,$13::public.vector(1536),NULLIF($14,'')::timestamptz)`, generation, item.ID, chunkID,
				chunk.ID, chunk.Ordinal, chunk.Title, chunk.Content, chunk.SourceURI, chunk.PositionStart, chunk.PositionEnd, metadata,
				knowledgeTerms(chunk.Title+" "+chunk.Content), vectorLiteral(vectors[i]), updatedAt)
			if err != nil {
				_ = tx.Rollback(ctx)
				return fmt.Errorf("write knowledge chunk: %w", err)
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE knowledge_index_jobs SET next_chunk=next_chunk+$4,updated_at=now()
			WHERE knowledge_base_id=$1 AND source_hash=$2 AND status='leased' AND lease_owner=$3`, job.KnowledgeBaseID, job.SourceHash, w.Owner, len(batch))
		if err != nil || tag.RowsAffected() != 1 {
			_ = tx.Rollback(ctx)
			return errors.Join(err, errors.New("knowledge index lease was lost"))
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		job.NextChunk += len(batch)
		return nil
	}
	for _, document := range config.Documents {
		for _, chunk := range chunkDocuments(item.ID, []Document{document}) {
			if skipChunks > 0 {
				skipChunks--
				continue
			}
			batch = append(batch, chunk)
			if len(batch) == batchSize {
				if err := writeBatch(batch); err != nil {
					return err
				}
				batch = batch[:0]
			}
		}
	}
	if len(batch) > 0 {
		if err := writeBatch(batch); err != nil {
			return err
		}
	}
	if err := w.activate(ctx, job, generation, len(config.Documents), job.NextChunk); err != nil {
		_, _ = w.Retriever.Pool.Exec(ctx, `DELETE FROM knowledge_chunks WHERE generation_id=$1::uuid AND knowledge_base_id=$2`, generation, item.ID)
		return err
	}
	return nil
}

func (w IndexWorker) renew(ctx context.Context, job indexJob) error {
	lease := w.leaseDuration()
	tag, err := w.Retriever.Pool.Exec(ctx, `UPDATE knowledge_index_jobs SET lease_expires_at=now()+make_interval(secs=>$4::double precision/1000),updated_at=now()
		WHERE knowledge_base_id=$1 AND source_hash=$2 AND status='leased' AND lease_owner=$3`, job.KnowledgeBaseID, job.SourceHash, w.Owner, lease.Milliseconds())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("knowledge index lease was lost")
	}
	return nil
}

func (w IndexWorker) leaseDuration() time.Duration {
	return max(w.LeaseDuration, 5*time.Minute)
}

func (w IndexWorker) activate(ctx context.Context, job indexJob, generation string, documents, chunks int) error {
	tx, err := w.Retriever.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var previous *string
	err = tx.QueryRow(ctx, `SELECT generation_id::text FROM knowledge_indexes WHERE knowledge_base_id=$1 AND source_hash=$2 FOR UPDATE`, job.KnowledgeBaseID, job.SourceHash).Scan(&previous)
	if err != nil {
		return fmt.Errorf("lock knowledge index: %w", err)
	}
	tag, err := tx.Exec(ctx, `UPDATE knowledge_index_jobs SET status='succeeded',lease_owner='',lease_expires_at=NULL,error_message='',updated_at=now()
		WHERE knowledge_base_id=$1 AND source_hash=$2 AND status='leased' AND lease_owner=$3`, job.KnowledgeBaseID, job.SourceHash, w.Owner)
	if err != nil || tag.RowsAffected() != 1 {
		return errors.Join(err, errors.New("knowledge index lease was lost"))
	}
	tag, err = tx.Exec(ctx, `UPDATE knowledge_indexes SET generation_id=$3::uuid,status='ready',document_count=$4,chunk_count=$5,error_message='',updated_at=now()
		WHERE knowledge_base_id=$1 AND source_hash=$2`, job.KnowledgeBaseID, job.SourceHash, generation, documents, chunks)
	if err != nil || tag.RowsAffected() != 1 {
		return errors.Join(err, errors.New("knowledge base changed before index activation"))
	}
	if previous != nil && *previous != generation {
		if _, err := tx.Exec(ctx, `DELETE FROM knowledge_chunks WHERE generation_id=$1::uuid AND knowledge_base_id=$2`, *previous, job.KnowledgeBaseID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (w IndexWorker) fail(ctx context.Context, job indexJob, cause error) error {
	message := cause.Error()
	if len(message) > 1000 {
		message = message[:1000]
	}
	delay := min(300, 1<<min(job.Attempt, 8))
	status := "queued"
	if job.Attempt >= job.MaxAttempts {
		status = "failed"
	}
	tx, err := w.Retriever.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `UPDATE knowledge_index_jobs SET status=$4,lease_owner='',lease_expires_at=NULL,
		available_at=now()+make_interval(secs=>$5),error_message=$6,updated_at=now()
		WHERE knowledge_base_id=$1 AND source_hash=$2 AND status='leased' AND lease_owner=$3`, job.KnowledgeBaseID, job.SourceHash, w.Owner, status, delay, message)
	if err != nil {
		return err
	}
	if status == "failed" {
		_, err = tx.Exec(ctx, `UPDATE knowledge_indexes SET status='failed',error_message=$3,updated_at=now()
			WHERE knowledge_base_id=$1 AND source_hash=$2`, job.KnowledgeBaseID, job.SourceHash, message)
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
