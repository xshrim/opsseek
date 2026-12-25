package diagnosis

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/pagination"
)

type Store interface {
	SetModel(context.Context, string, string, string) (Session, error)
	Snapshot(context.Context, string, int) (Snapshot, error)
	Start(context.Context, StartInput) (Session, error)
	Get(context.Context, string) (Session, error)
	List(context.Context, string, string, int, *pagination.Position) ([]Session, error)
	SetScopeShared(context.Context, string, bool) (Session, error)
	SetCollaboration(context.Context, string, int) (Session, error)
	Delete(context.Context, string) error
	Targets(context.Context, string) ([]Target, error)
	AddTarget(context.Context, string, string) (Target, error)
	RemoveTarget(context.Context, string, string) error
	ReplaceTargets(context.Context, string, []string, []string, json.RawMessage) ([]Target, error)
	Messages(context.Context, string, int) ([]Message, error)
	AppendMessage(context.Context, string, AppendMessageInput) (Message, error)
	PinMessageExecutionVersions(context.Context, string, string, ExecutionVersions) (Message, error)
	AppendEvent(context.Context, string, CreateEventInput) (Event, error)
	EventsAfter(context.Context, string, int64, int) ([]Event, error)
	EventsAfterRun(context.Context, string, string, int, int64, int) ([]Event, error)
	SaveEvidence(context.Context, string, CreateEvidenceInput) (Evidence, error)
	Evidence(context.Context, string, string) ([]Evidence, error)
	EvidencePage(context.Context, string, int, *pagination.Position) ([]Evidence, bool, *pagination.Position, error)
	RecentEvidence(context.Context, string, []string, string) ([]Evidence, error)
	EvidenceForRun(context.Context, string, string) ([]Evidence, error)
	Runs(context.Context, string) ([]Run, error)
	CausalChains(context.Context, string) ([]CausalChain, error)
	Report(context.Context, string) (Report, error)
	RunLeaseStore
	RecentEvents(context.Context, string, string, int) ([]Event, error)
	SetStatus(context.Context, string, Status) error
	Finish(context.Context, string, Completion) error
}

type CausalChainStore interface {
	HeartbeatCausalChain(context.Context, string, string, time.Duration) (bool, error)
	ClaimCausalChain(context.Context, string, string, time.Duration) (CausalChainWork, bool, error)
	FinishCausalChain(context.Context, string, string, *CausalChain) error
}

type CausalChainWork struct {
	Session  Session
	Run      Run
	Report   Report
	Evidence []Evidence
	Attempt  int
}

type store struct {
	// Set only on the transaction-local snapshot reader.
	window []string
	pool   interface {
		Begin(context.Context) (pgx.Tx, error)
		Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
		Query(context.Context, string, ...any) (pgx.Rows, error)
		QueryRow(context.Context, string, ...any) pgx.Row
	}
}

// All rows, including the SSE cursor, must describe one committed instant.
// Release the database connection before looking up resource metadata.
func (s *store) Snapshot(ctx context.Context, id string, before int) (Snapshot, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY"); err != nil {
		return Snapshot{}, err
	}
	reader := &store{pool: tx}
	session, err := reader.Get(ctx, id)
	if err != nil {
		return Snapshot{}, err
	}
	if err = ensureSessionAccess(ctx, session); err != nil {
		return Snapshot{}, err
	}
	// The queue head can fall outside the latest page. Pin it separately
	// without changing the cursor into the contiguous history.
	rows, err := tx.Query(ctx, `WITH head AS (
 SELECT id,sequence FROM diagnosis_runs WHERE session_id=$1 AND $2::int=0 AND status IN ('queued','running') ORDER BY sequence LIMIT 1
 ), turns AS (
 (SELECT id,sequence FROM diagnosis_runs WHERE session_id=$1 AND NOT superseded AND ($2=0 OR sequence<$2) ORDER BY sequence DESC LIMIT 51)
 UNION SELECT * FROM head
 ) SELECT id,sequence,EXISTS(SELECT 1 FROM head WHERE head.id=turns.id) FROM turns ORDER BY sequence DESC`, id, before)
	if err != nil {
		return Snapshot{}, err
	}
	defer rows.Close()
	reader.window = []string{}
	var oldest, next int
	for rows.Next() {
		var id string
		var active bool
		var sequence int
		if err = rows.Scan(&id, &sequence, &active); err != nil {
			return Snapshot{}, err
		}
		if len(reader.window) >= 50 {
			next = oldest
			if !active {
				continue
			}
		} else {
			oldest = sequence
		}
		reader.window = append(reader.window, id)
	}
	if err = rows.Err(); err != nil {
		return Snapshot{}, err
	}
	rows.Close()
	snapshot, err := readSnapshot(ctx, reader, session)
	snapshot.BeforeSequence = next
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT count(*) FROM diagnosis_runs WHERE session_id=$1 AND superseded`, id).Scan(&snapshot.HistoryRevision)
	}
	return snapshot, err
}

type runLeaseContextKey struct{}

type RunLeaseStore interface {
	ClaimRunLease(context.Context, string, string, time.Duration) (Session, bool, error)
	HeartbeatRun(context.Context, string, string, time.Duration) (bool, error)
	ReleaseRunLease(context.Context, string, string) error
}

func withRunLease(ctx context.Context, owner string) context.Context {
	return context.WithValue(ctx, runLeaseContextKey{}, owner)
}

func runLeaseOwner(ctx context.Context) string {
	owner, _ := ctx.Value(runLeaseContextKey{}).(string)
	return owner
}

func NewStore(pool *pgxpool.Pool) Store { return &store{pool: pool} }

func (s *store) Start(ctx context.Context, input StartInput) (Session, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Session{}, fmt.Errorf("begin diagnosis session: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id string
	applicationIDs := append([]string{}, input.ApplicationIDs...)
	contextJSON := input.ApplicationContext
	if len(contextJSON) == 0 {
		contextJSON = json.RawMessage(`{}`)
	}
	err = tx.QueryRow(ctx, `INSERT INTO diagnosis_sessions (scope_id, application_ids, actor_user_id, scope_shared, provider_id, model_name, application_context, status, title, collaboration) VALUES ($1::text, $2::text[], NULLIF($3, '')::text, $4, NULLIF($5, '')::text, NULLIF($6, ''), $7::jsonb, 'queued', $8, $9) RETURNING id::text`, input.ScopeID, applicationIDs, input.ActorUserID, input.ScopeShared, input.ProviderID, input.ModelName, contextJSON, input.Title, collaborationOrDefault(input.Collaboration)).Scan(&id)
	if err != nil {
		return Session{}, mapStoreError(err)
	}
	if len(input.TargetResourceIDs) > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO diagnosis_targets(session_id, resource_id)
			SELECT $1, resource_id FROM unnest($2::text[]) AS target(resource_id)`, id, input.TargetResourceIDs); err != nil {
			return Session{}, mapStoreError(err)
		}
	}
	metadata, err := marshalMessageMetadata(AppendMessageInput{SkillID: input.SkillID, ExpertID: input.ExpertID, ExpertGroupID: input.ExpertGroupID, Links: input.Links, Attachments: input.Attachments})
	if err != nil {
		return Session{}, fmt.Errorf("encode diagnosis message metadata: %w", err)
	}
	var questionID string
	if err := tx.QueryRow(ctx, `INSERT INTO diagnosis_messages (session_id, role, content, metadata) VALUES ($1, 'user', $2, $3) RETURNING id`, id, input.Question, metadata).Scan(&questionID); err != nil {
		return Session{}, mapStoreError(err)
	}
	payload, _ := json.Marshal(map[string]any{"status": StatusQueued, "target_count": len(input.TargetResourceIDs)})
	if _, err := tx.Exec(ctx, `INSERT INTO diagnosis_events (session_id, event_type, payload) VALUES ($1::text, 'session.created', $2)`, id, payload); err != nil {
		return Session{}, mapStoreError(err)
	}
	if err := enqueueQuestion(ctx, tx, id, questionID); err != nil {
		return Session{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Session{}, fmt.Errorf("commit diagnosis session: %w", err)
	}
	return s.Get(ctx, id)
}

func (s *store) Get(ctx context.Context, id string) (Session, error) {
	return scanSession(s.pool.QueryRow(ctx, sessionSelect+` WHERE id = $1::text`, id))
}

func (s *store) List(ctx context.Context, scopeID, actorUserID string, limit int, before *pagination.Position) ([]Session, error) {
	at, id := before.Values()
	rows, err := s.pool.Query(ctx, sessionSelect+` WHERE scope_id = $1::text AND (actor_user_id = NULLIF($2, '')::text OR scope_shared) AND ($4::timestamptz IS NULL OR (created_at,id)<($4,$5)) ORDER BY created_at DESC,id DESC LIMIT $3`, scopeID, actorUserID, limit, at, id)
	if err != nil {
		return nil, fmt.Errorf("list diagnosis sessions: %w", err)
	}
	defer rows.Close()
	items := make([]Session, 0)
	for rows.Next() {
		item, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) SetScopeShared(ctx context.Context, sessionID string, shared bool) (Session, error) {
	return scanSession(s.pool.QueryRow(ctx, `UPDATE diagnosis_sessions SET scope_shared = $2, updated_at = now() WHERE id = $1::text RETURNING `+sessionFields, sessionID, shared))
}

func (s *store) Delete(ctx context.Context, sessionID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM diagnosis_sessions WHERE id = $1::text`, sessionID)
	if err != nil {
		return mapStoreError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *store) Targets(ctx context.Context, sessionID string) ([]Target, error) {
	if run := currentRun(ctx); run.ID != "" {
		items := make([]Target, 0, len(run.TargetIDs))
		for _, id := range run.TargetIDs {
			items = append(items, Target{SessionID: sessionID, ResourceID: id})
		}
		return items, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT session_id::text, resource_id::text, created_at FROM diagnosis_targets WHERE session_id = $1::text ORDER BY created_at, resource_id`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("list diagnosis targets: %w", err)
	}
	defer rows.Close()
	items := make([]Target, 0)
	for rows.Next() {
		var item Target
		if err := rows.Scan(&item.SessionID, &item.ResourceID, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan diagnosis target: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) AddTarget(ctx context.Context, sessionID, resourceID string) (Target, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Target{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, `SELECT id FROM diagnosis_sessions WHERE id=$1 FOR UPDATE`, sessionID); err != nil {
		return Target{}, err
	}
	var count int
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE resource_id=$2)>0 FROM diagnosis_targets WHERE session_id=$1`, sessionID, resourceID).Scan(&count, &exists); err != nil {
		return Target{}, err
	}
	if !exists && count >= 20 {
		return Target{}, invalid("a session may include at most 20 context resources")
	}
	var item Target
	err = tx.QueryRow(ctx, `INSERT INTO diagnosis_targets(session_id,resource_id) VALUES($1,$2) ON CONFLICT(session_id,resource_id) DO UPDATE SET resource_id=excluded.resource_id RETURNING session_id,resource_id,created_at`, sessionID, resourceID).Scan(&item.SessionID, &item.ResourceID, &item.CreatedAt)
	if err != nil {
		return Target{}, mapStoreError(err)
	}
	return item, tx.Commit(ctx)
}

func (s *store) RemoveTarget(ctx context.Context, sessionID, resourceID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM diagnosis_targets WHERE session_id=$1::text AND resource_id=$2::text`, sessionID, resourceID)
	if err != nil {
		return mapStoreError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ReplaceTargets updates the complete target set in one transaction. The
// session row lock keeps concurrent target edits from interleaving.
func (s *store) ReplaceTargets(ctx context.Context, sessionID string, resourceIDs, applicationIDs []string, applicationContext json.RawMessage) ([]Target, error) {
	// pgx encodes a nil slice as SQL NULL. Use a non-nil empty array so the
	// delete predicate also works when the caller intentionally clears all
	// targets.
	resourceIDs = append([]string{}, resourceIDs...)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	// A resource-only API call leaves the current application selection intact.
	if _, err = tx.Exec(ctx, `UPDATE diagnosis_sessions SET

	 application_ids=coalesce($2::text[],application_ids),
	 application_context=CASE WHEN $2::text[] IS NULL THEN application_context ELSE $3::jsonb END,
	 updated_at=now() WHERE id=$1`, sessionID, applicationIDs, applicationContext); err != nil {
		return nil, mapStoreError(err)
	}
	if len(resourceIDs) > 20 {
		return nil, invalid("a session may include at most 20 context resources")
	}
	if _, err = tx.Exec(ctx, `DELETE FROM diagnosis_targets WHERE session_id=$1 AND NOT (resource_id = ANY($2::text[]))`, sessionID, resourceIDs); err != nil {
		return nil, err
	}
	if len(resourceIDs) > 0 {
		if _, err = tx.Exec(ctx, `INSERT INTO diagnosis_targets(session_id,resource_id) SELECT $1,resource_id FROM unnest($2::text[]) AS resource_id ON CONFLICT(session_id,resource_id) DO NOTHING`, sessionID, resourceIDs); err != nil {
			return nil, mapStoreError(err)
		}
	}
	rows, err := tx.Query(ctx, `SELECT session_id::text, resource_id::text, created_at FROM diagnosis_targets WHERE session_id=$1 ORDER BY created_at, resource_id`, sessionID)
	if err != nil {
		return nil, err
	}
	items := make([]Target, 0, len(resourceIDs))
	for rows.Next() {
		var item Target
		if err := rows.Scan(&item.SessionID, &item.ResourceID, &item.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *store) Messages(ctx context.Context, sessionID string, limit int) ([]Message, error) {
	// Pair questions with their own replies even if a follow-up arrived first.
	// The model receives completed turns plus exactly the claimed question.
	run := currentRun(ctx)
	rows, err := s.pool.Query(ctx, `SELECT m.id,m.session_id,m.role,m.content,m.metadata,m.created_at
 FROM (SELECT * FROM diagnosis_runs WHERE session_id=$1 AND NOT superseded AND ($4::text[] IS NULL OR id=ANY($4)) AND
  ($3::int=0 OR sequence=$3 OR (sequence<$3 AND status IN ('succeeded','cancelled')))
  ORDER BY sequence DESC LIMIT CASE WHEN $2::int>0 THEN greatest(1,$2::int/2) END) r
 JOIN diagnosis_messages m ON m.id IN (r.question_message_id,r.answer_message_id)
 ORDER BY r.sequence DESC,(m.role='assistant') DESC LIMIT NULLIF($2,0)`, sessionID, limit, run.Sequence, s.window)
	if err != nil {
		return nil, fmt.Errorf("list diagnosis messages: %w", err)
	}
	defer rows.Close()
	// The runner applies the selected model's window. Bound the database read
	// separately so a long session with attachments cannot exhaust memory.
	remaining := 4 << 20
	items := make([]Message, 0)
	for rows.Next() {
		var item Message
		var metadata []byte
		if err := rows.Scan(&item.ID, &item.SessionID, &item.Role, &item.Content, &metadata, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan diagnosis message: %w", err)
		}
		if limit == 0 {
			remaining -= len(item.Content) + len(metadata) + 128
			if remaining < 0 && len(items) > 0 {
				if items[len(items)-1].Role == "assistant" {
					items = items[:len(items)-1]
				}
				break
			}
		}
		if err := json.Unmarshal(metadata, &item); err != nil {
			return nil, fmt.Errorf("decode diagnosis message metadata: %w", err)
		}
		items = append(items, item)
	}
	for left, right := 0, len(items)-1; left < right; left, right = left+1, right-1 {
		items[left], items[right] = items[right], items[left]
	}
	return items, rows.Err()
}

// Only the first unfinished question belongs in the conversation, including
// the gap between Finish and the next claim. Other guidance stays editable.
func (s *store) QueuedMessages(ctx context.Context, sessionID string) ([]Message, error) {
	rows, err := s.pool.Query(ctx, `SELECT m.id,m.session_id,m.role,m.content,m.metadata,m.created_at
FROM diagnosis_runs r
JOIN diagnosis_messages m ON m.id=r.question_message_id
WHERE r.session_id=$1 AND r.status='queued' AND ((SELECT status FROM diagnosis_sessions WHERE id=$1)='cancelled' OR r.sequence > (SELECT min(sequence) FROM diagnosis_runs
                   WHERE session_id=$1 AND status IN ('running','queued')))
ORDER BY r.sequence`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("list queued diagnosis messages: %w", err)
	}
	defer rows.Close()
	items := make([]Message, 0)
	for rows.Next() {
		var item Message
		var metadata []byte
		if err := rows.Scan(&item.ID, &item.SessionID, &item.Role, &item.Content, &metadata, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan queued diagnosis message: %w", err)
		}
		if err := json.Unmarshal(metadata, &item); err != nil {
			return nil, fmt.Errorf("decode queued diagnosis message metadata: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) UpdateQueuedMessage(ctx context.Context, sessionID, messageID string, input AppendMessageInput) (Message, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Message{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, `SELECT id FROM diagnosis_sessions WHERE id=$1 FOR UPDATE`, sessionID); err != nil {
		return Message{}, mapStoreError(err)
	}
	var item Message
	metadata, err := marshalMessageMetadata(input)
	if err != nil {
		return Message{}, err
	}
	err = tx.QueryRow(ctx, `UPDATE diagnosis_messages m SET content=$3,metadata=$4::jsonb || jsonb_strip_nulls(jsonb_build_object('guidance_for',m.metadata->'guidance_for'))
FROM diagnosis_runs r
WHERE r.session_id=$1 AND r.question_message_id=m.id AND m.id=$2 AND r.status='queued'
RETURNING m.id,m.session_id,m.role,m.content,m.metadata,m.created_at`, sessionID, messageID, input.Content, metadata).
		Scan(&item.ID, &item.SessionID, &item.Role, &item.Content, &metadata, &item.CreatedAt)
	if err != nil {
		return Message{}, mapStoreError(err)
	}
	if err = json.Unmarshal(metadata, &item); err != nil {
		return Message{}, fmt.Errorf("decode queued diagnosis message metadata: %w", err)
	}
	if input.Guide {
		if err = guideInTx(ctx, tx, sessionID, messageID); err != nil {
			return Message{}, err
		}
	}
	if _, err = insertEvent(ctx, tx, sessionID, "", CreateEventInput{Type: "message.updated", Payload: map[string]any{"message_id": messageID}}); err != nil {
		return Message{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Message{}, err
	}
	return item, nil
}

func (s *store) DeleteQueuedMessage(ctx context.Context, sessionID, messageID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, `SELECT id FROM diagnosis_sessions WHERE id=$1 FOR UPDATE`, sessionID); err != nil {
		return mapStoreError(err)
	}
	var runID string
	err = tx.QueryRow(ctx, `SELECT r.id FROM diagnosis_runs r
WHERE r.session_id=$1 AND r.question_message_id=$2 AND r.status='queued' FOR UPDATE`, sessionID, messageID).Scan(&runID)
	if err != nil {
		return mapStoreError(err)
	}
	if _, err = insertEvent(ctx, tx, sessionID, "", CreateEventInput{Type: "message.deleted", Payload: map[string]any{"message_id": messageID}}); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM diagnosis_runs WHERE id=$1`, runID); err != nil {
		return mapStoreError(err)
	}
	if _, err = tx.Exec(ctx, `DELETE FROM diagnosis_messages WHERE id=$1 AND session_id=$2`, messageID, sessionID); err != nil {
		return mapStoreError(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE diagnosis_sessions SET
 status=CASE
   WHEN status='cancelled' THEN status
   WHEN EXISTS(SELECT 1 FROM diagnosis_runs WHERE session_id=$1 AND status='running') THEN status
   WHEN EXISTS(SELECT 1 FROM diagnosis_runs WHERE session_id=$1 AND status='queued') THEN 'queued'
   ELSE coalesce((SELECT status FROM diagnosis_runs WHERE session_id=$1 ORDER BY sequence DESC LIMIT 1),'succeeded')
 END,
 completed_at=CASE WHEN NOT EXISTS(SELECT 1 FROM diagnosis_runs WHERE session_id=$1 AND status IN ('queued','running')) THEN now() ELSE NULL END,
 updated_at=now() WHERE id=$1`, sessionID); err != nil {
		return mapStoreError(err)
	}
	return tx.Commit(ctx)
}

func (s *store) ReorderQueuedMessages(ctx context.Context, sessionID string, messageIDs []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, `SELECT id FROM diagnosis_sessions WHERE id=$1 FOR UPDATE`, sessionID); err != nil {
		return mapStoreError(err)
	}
	rows, err := tx.Query(ctx, `SELECT question_message_id FROM diagnosis_runs
WHERE session_id=$1 AND status='queued' AND ((SELECT status FROM diagnosis_sessions WHERE id=$1)='cancelled' OR sequence > (SELECT min(sequence) FROM diagnosis_runs
                   WHERE session_id=$1 AND status IN ('running','queued')))
ORDER BY sequence FOR UPDATE`, sessionID)
	if err != nil {
		return err
	}
	queued := make([]string, 0, len(messageIDs))
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		queued = append(queued, id)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	if len(messageIDs) != len(queued) {
		return ErrConflict
	}
	positions := make(map[string]int, len(messageIDs))
	for index, id := range messageIDs {
		if _, exists := positions[id]; exists {
			return ErrConflict
		}
		positions[id] = index
	}
	for _, id := range queued {
		if _, exists := positions[id]; !exists {
			return ErrConflict
		}
	}
	var base int
	if err = tx.QueryRow(ctx, `SELECT coalesce(max(sequence),0) FROM diagnosis_runs WHERE session_id=$1`, sessionID).Scan(&base); err != nil {
		return err
	}
	for index, id := range messageIDs {
		if _, err = tx.Exec(ctx, `UPDATE diagnosis_runs SET sequence=$2 WHERE session_id=$1 AND question_message_id=$3 AND status='queued'`, sessionID, base+index+1, id); err != nil {
			return mapStoreError(err)
		}
	}
	if _, err = insertEvent(ctx, tx, sessionID, "", CreateEventInput{Type: "messages.reordered", Payload: map[string]any{"message_ids": messageIDs}}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// GuideQueuedMessage moves a queued question to the front and cancels the
// current run atomically. The session lease is deliberately retained until
// the old worker observes cancellation and releases it, which fences workers
// across replicas before the next run can be claimed.
func (s *store) GuideQueuedMessage(ctx context.Context, sessionID, messageID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, `SELECT id FROM diagnosis_sessions WHERE id=$1 FOR UPDATE`, sessionID); err != nil {
		return mapStoreError(err)
	}
	if err = guideInTx(ctx, tx, sessionID, messageID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func guideInTx(ctx context.Context, tx pgx.Tx, sessionID, messageID string) error {
	var targetRun string
	err := tx.QueryRow(ctx, `SELECT r.id FROM diagnosis_runs r
WHERE r.session_id=$1 AND r.question_message_id=$2 AND r.status='queued' FOR UPDATE`, sessionID, messageID).Scan(&targetRun)
	if err != nil {
		return mapStoreError(err)
	}
	if err = interruptTurn(ctx, tx, sessionID, false); err != nil {
		return mapStoreError(err)
	}
	var base int
	if err = tx.QueryRow(ctx, `SELECT coalesce(max(sequence),0) FROM diagnosis_runs WHERE session_id=$1`, sessionID).Scan(&base); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT id FROM diagnosis_runs
WHERE session_id=$1 AND status='queued' ORDER BY CASE WHEN id=$2 THEN 0 ELSE 1 END,sequence FOR UPDATE`, sessionID, targetRun)
	if err != nil {
		return err
	}
	var queued []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		queued = append(queued, id)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for index, id := range queued {
		if _, err = tx.Exec(ctx, `UPDATE diagnosis_runs SET sequence=$2 WHERE id=$1`, id, base+index+1); err != nil {
			return mapStoreError(err)
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE diagnosis_sessions SET status='queued',error_code='',error_message='',completed_at=NULL,updated_at=now() WHERE id=$1`, sessionID); err != nil {
		return mapStoreError(err)
	}
	if _, err = insertEvent(ctx, tx, sessionID, targetRun, CreateEventInput{Type: "diagnosis.guided", Payload: map[string]any{"message_id": messageID, "guided": true}}); err != nil {
		return err
	}
	return nil
}

// AppendMessage locks the session so a new question becomes visible atomically
// with its queued status. The current worker keeps its lease through cleanup.
func (s *store) AppendMessage(ctx context.Context, sessionID string, input AppendMessageInput) (Message, error) {
	if input.Role != "user" {
		return Message{}, ErrConflict
	}
	metadata, err := marshalMessageMetadata(input)
	if err != nil {
		return Message{}, fmt.Errorf("encode diagnosis message metadata: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Message{}, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var id string
	if err := tx.QueryRow(ctx, `SELECT id FROM diagnosis_sessions WHERE id=$1 FOR UPDATE`, sessionID).Scan(&id); err != nil {
		return Message{}, mapStoreError(err)
	}
	if input.ReplaceMessageID != "" {
		tag, e := tx.Exec(ctx, `UPDATE diagnosis_runs SET superseded=true,
        causal_chain_status=CASE WHEN causal_chain_status IN ('queued','running') THEN 'not_started' ELSE causal_chain_status END,
        causal_chain_lease_owner='',causal_chain_lease_until=NULL WHERE session_id=$1 AND NOT superseded AND sequence >=
		(SELECT sequence FROM diagnosis_runs WHERE session_id=$1 AND question_message_id=$2 AND NOT superseded)
		AND NOT EXISTS(SELECT 1 FROM diagnosis_runs WHERE session_id=$1 AND status IN ('running','queued'))`, id, input.ReplaceMessageID)
		if e != nil {
			return Message{}, e
		}
		if tag.RowsAffected() == 0 {
			return Message{}, ErrConflict
		}
	}
	var item Message
	// Claim and Finish hold the same session lock. During a handoff, new
	// guidance must also wait behind the already visible question.
	err = tx.QueryRow(ctx, `WITH answering AS (
 SELECT r.id FROM diagnosis_runs r
 WHERE r.session_id=$1 AND r.status IN ('running','queued')
 ORDER BY r.sequence LIMIT 1
)
INSERT INTO diagnosis_messages(session_id,role,content,metadata)
SELECT $1,$2,$3,$4::jsonb || COALESCE(
 (SELECT jsonb_build_object('guidance_for',id) FROM answering), '{}'::jsonb)
RETURNING id,session_id,role,content,created_at,metadata`, sessionID, input.Role, input.Content, metadata).Scan(&item.ID, &item.SessionID, &item.Role, &item.Content, &item.CreatedAt, &metadata)
	if err != nil {
		return Message{}, mapStoreError(err)
	}
	if err = enqueueQuestion(ctx, tx, id, item.ID); err != nil {
		return Message{}, err
	}
	if err := json.Unmarshal(metadata, &item); err != nil {
		return Message{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE diagnosis_sessions SET status='queued',error_code='',error_message='',completed_at=NULL,updated_at=now() WHERE id=$1 AND (status IN ('succeeded','failed') OR (status='cancelled' AND NOT $2))`, sessionID, item.GuidanceFor != ""); err != nil {
		return Message{}, mapStoreError(err)
	}
	if input.Guide && item.GuidanceFor != "" {
		if err = guideInTx(ctx, tx, id, item.ID); err != nil {
			return Message{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Message{}, err
	}
	return item, nil
}

func (s *store) PinMessageExecutionVersions(ctx context.Context, sessionID, messageID string, input ExecutionVersions) (Message, error) {
	if dereference(currentRun(ctx).QuestionMessageID) != messageID {
		return Message{}, ErrConflict
	}
	var item Message
	var metadata []byte
	tx, err := s.executionTx(ctx, sessionID, false)
	if err != nil {
		return Message{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	err = tx.QueryRow(ctx, `UPDATE diagnosis_messages
SET metadata=metadata || jsonb_strip_nulls(jsonb_build_object(
 'skill_id',nullif($3::text,''),'skill_version_id',nullif($4::text,''),
 'expert_id',nullif($5::text,''),'expert_version_id',nullif($6::text,''),
 'expert_group_id',nullif($7::text,''),'expert_group_version_id',nullif($8::text,'')))
WHERE id = $2::text AND session_id = $1::text AND role = 'user'
RETURNING id::text, session_id::text, role, content, metadata, created_at`, sessionID, messageID, input.SkillID, input.SkillVersionID, input.ExpertID, input.ExpertVersionID, input.ExpertGroupID, input.ExpertGroupVersionID).Scan(&item.ID, &item.SessionID, &item.Role, &item.Content, &metadata, &item.CreatedAt)
	if err != nil {
		return Message{}, mapStoreError(err)
	}
	if err := json.Unmarshal(metadata, &item); err != nil {
		return Message{}, fmt.Errorf("decode diagnosis message metadata: %w", err)
	}
	return item, tx.Commit(ctx)
}

func marshalMessageMetadata(input AppendMessageInput) ([]byte, error) {
	return json.Marshal(map[string]any{
		"skill_id": input.SkillID, "expert_id": input.ExpertID, "expert_group_id": input.ExpertGroupID,
		"links": input.Links, "attachments": input.Attachments,
	})
}

func (s *store) AppendEvent(ctx context.Context, sessionID string, input CreateEventInput) (Event, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Event{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if runLeaseOwner(ctx) != "" {
		if err = lockExecution(ctx, tx, sessionID, true); err != nil {
			return Event{}, err
		}
	} else if _, err = tx.Exec(ctx, `SELECT id FROM diagnosis_sessions WHERE id=$1 FOR UPDATE`, sessionID); err != nil {
		return Event{}, err
	}
	item, err := insertEvent(ctx, tx, sessionID, currentRun(ctx).ID, input)
	if err != nil {
		return Event{}, err
	}
	return item, tx.Commit(ctx)
}

// A single statement reads both the access projection and the event batch.
// The outer row is present even for an idle session, so revocation is checked
// before committing SSE headers and on every wake-up.
func (s *store) EventsAfter(ctx context.Context, id string, after int64, limit int) ([]Event, error) {
	return s.eventsAfter(ctx, id, "", 0, after, limit)
}

func (s *store) EventsAfterRun(ctx context.Context, id, runID string, attempt int, after int64, limit int) ([]Event, error) {
	return s.eventsAfter(ctx, id, runID, attempt, after, limit)
}

func (s *store) eventsAfter(ctx context.Context, id, runID string, attempt int, after int64, limit int) ([]Event, error) {
	rows, err := s.pool.Query(ctx, `SELECT s.scope_id,s.actor_user_id,s.scope_shared,e.id,e.event_type,e.payload,e.created_at
 FROM diagnosis_sessions s LEFT JOIN LATERAL (
 SELECT id,event_type,payload,created_at FROM diagnosis_events WHERE session_id=s.id AND id>$2 AND NOT EXISTS(SELECT 1 FROM diagnosis_runs r WHERE r.id=diagnosis_events.run_id AND (r.superseded OR diagnosis_events.payload->>'attempt' <> r.attempt::text))
 AND ($4::text='' OR (run_id=$4 AND payload->>'attempt'=$5::text)) ORDER BY id LIMIT $3
 ) e ON true WHERE s.id=$1 ORDER BY e.id`, id, after, limit, runID, strconv.Itoa(attempt))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Event
	for rows.Next() {
		var session Session
		var eventID *int64
		var kind *string
		var created *time.Time
		var payload json.RawMessage
		if err := rows.Scan(&session.ScopeID, &session.ActorUserID, &session.ScopeShared, &eventID, &kind, &payload, &created); err != nil {
			return nil, err
		}
		if items == nil {
			if err := ensureSessionAccess(ctx, session); err != nil {
				return nil, err
			}
			items = []Event{}
		}
		if eventID != nil {
			items = append(items, Event{ID: *eventID, SessionID: id, Type: *kind, Payload: payload, CreatedAt: *created})
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if items == nil {
		return nil, ErrNotFound
	}
	return items, nil
}

func (s *store) RecentEvents(ctx context.Context, sessionID, runID string, limit int) ([]Event, error) {
	if runID != "" {
		return s.readEvents(ctx, `SELECT * FROM (SELECT id,session_id,event_type,payload,created_at FROM diagnosis_events
			WHERE session_id=$1 AND run_id=$2 AND payload->>'attempt'=$3 AND event_type='assistant.progress' AND payload->>'kind'='analysis'
			ORDER BY id DESC LIMIT $4) latest ORDER BY id`, sessionID, runID, strconv.Itoa(currentRun(ctx).Attempt), limit)
	}
	// Only compact consecutive text in finished answers. Preserve action boundaries
	// and the last event ID of each block so SSE resumes at the correct cursor.
	return s.readEvents(ctx, `WITH visible AS (
      SELECT e.*, r.status IN ('succeeded','failed','cancelled') AND r.answer_message_id IS NOT NULL AS finished
      FROM diagnosis_events e LEFT JOIN diagnosis_runs r ON r.id=e.run_id
      WHERE e.session_id=$1 AND (r.id IS NULL OR (NOT r.superseded AND
        (e.payload->>'attempt' IS NULL OR e.payload->>'attempt'=r.attempt::text)))
      AND ($3::text[] IS NULL OR e.run_id=ANY($3) OR e.id IN (
        SELECT id FROM diagnosis_events WHERE session_id=$1 AND run_id IS NULL ORDER BY id DESC LIMIT 100))
    ), blocks AS (
      SELECT *, count(*) FILTER (WHERE event_type<>'assistant.delta') OVER (ORDER BY id) AS block
      FROM visible
    ), compact AS (
      SELECT id,session_id,event_type,
        CASE WHEN finished AND event_type IN ('assistant.completed','assistant.partial') THEN payload-'text' ELSE payload END AS payload,created_at
      FROM blocks WHERE NOT (coalesce(finished,false) AND event_type='assistant.delta')
      UNION ALL
      SELECT max(id),session_id,'assistant.delta',jsonb_set(payload-'text','{text}',to_jsonb(string_agg(payload->>'text','' ORDER BY id))),min(created_at)
      FROM blocks WHERE finished AND event_type='assistant.delta'
      GROUP BY block,session_id,run_id,payload-'text'
    )
    SELECT * FROM (SELECT * FROM compact ORDER BY id DESC LIMIT NULLIF($2::int,0)) latest ORDER BY id`, sessionID, limit, s.window)
}
func (s *store) readEvents(ctx context.Context, query string, args ...any) ([]Event, error) {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list diagnosis events: %w", err)
	}
	defer rows.Close()
	items := make([]Event, 0)
	for rows.Next() {
		var item Event
		if err := rows.Scan(&item.ID, &item.SessionID, &item.Type, &item.Payload, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan diagnosis event: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) SaveEvidence(ctx context.Context, sessionID string, input CreateEvidenceInput) (Evidence, error) {
	content := input.Content
	if len(content) == 0 {
		content = json.RawMessage(`{}`)
	}
	summary := input.Summary
	if len(summary) == 0 {
		summary = json.RawMessage(`{}`)
	}
	digest := sha256.Sum256(content)
	var item Evidence
	if input.RunID != currentRun(ctx).ID {
		return Evidence{}, ErrConflict
	}
	tx, err := s.executionTx(ctx, sessionID, false)
	if err != nil {
		return Evidence{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	err = tx.QueryRow(ctx, `INSERT INTO diagnosis_evidence (session_id, run_id, attempt, target_resource_id, source_resource_id, capability, collected_at, window_start, window_end, content_hash, summary, content, partial, untrusted) VALUES ($1::text, $2, $14, NULLIF($3, '')::text, NULLIF($4, '')::text, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING id::text, session_id::text, COALESCE(run_id::text, ''), target_resource_id::text, source_resource_id::text, capability, collected_at, window_start, window_end, content_hash, summary, content, partial, untrusted, created_at`, sessionID, input.RunID, input.TargetResourceID, input.SourceResourceID, input.Capability, input.CollectedAt, input.WindowStart, input.WindowEnd, hex.EncodeToString(digest[:]), summary, content, input.Partial, input.Untrusted, currentRun(ctx).Attempt).Scan(&item.ID, &item.SessionID, &item.RunID, &item.TargetResourceID, &item.SourceResourceID, &item.Capability, &item.CollectedAt, &item.WindowStart, &item.WindowEnd, &item.ContentHash, &item.Summary, &item.Content, &item.Partial, &item.Untrusted, &item.CreatedAt)
	if err != nil {
		return Evidence{}, mapStoreError(err)
	}
	return item, tx.Commit(ctx)
}

func (s *store) Evidence(ctx context.Context, sessionID, evidenceID string) ([]Evidence, error) {
	return s.listEvidence(ctx, evidenceID != "", `session_id=$1 AND ($2::text='' OR id=$2) AND ($3::text[] IS NULL OR run_id=ANY($3))`, sessionID, evidenceID, s.window)
}

func (s *store) RecentEvidence(ctx context.Context, sessionID string, targets []string, question string) ([]Evidence, error) {
	const limit = 8
	rows, err := s.pool.Query(ctx, `SELECT id::text, session_id::text, COALESCE(run_id::text, ''), target_resource_id::text, source_resource_id::text, capability, collected_at, window_start, window_end, content_hash, summary, content, partial, untrusted, created_at FROM diagnosis_evidence WHERE session_id=$1
 AND (target_resource_id IS NULL OR target_resource_id=ANY($3::text[]))
 AND (source_resource_id IS NULL OR source_resource_id=ANY($3::text[]))
 AND summary->>'status'='succeeded'
 AND (run_id,attempt) IN (SELECT id,attempt FROM diagnosis_runs WHERE session_id=$1 AND status='succeeded' AND NOT superseded)
 ORDER BY EXISTS(SELECT 1 FROM unnest(string_to_array(lower(capability),'_')) word WHERE length(word)>=3 AND strpos(lower($4),word)>0) DESC,
 partial, collected_at DESC,id DESC LIMIT $2`, sessionID, limit, targets, question)
	if err != nil {
		return nil, fmt.Errorf("list recent diagnosis evidence: %w", err)
	}
	defer rows.Close()
	items := make([]Evidence, 0, limit)
	for rows.Next() {
		var item Evidence
		if err := rows.Scan(&item.ID, &item.SessionID, &item.RunID, &item.TargetResourceID, &item.SourceResourceID, &item.Capability, &item.CollectedAt, &item.WindowStart, &item.WindowEnd, &item.ContentHash, &item.Summary, &item.Content, &item.Partial, &item.Untrusted, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan recent diagnosis evidence: %w", err)
		}
		items = append(items, item)
	}
	for left, right := 0, len(items)-1; left < right; left, right = left+1, right-1 {
		items[left], items[right] = items[right], items[left]
	}
	return items, rows.Err()
}

func (s *store) EvidenceForRun(ctx context.Context, sessionID, runID string) ([]Evidence, error) {
	return s.listEvidence(ctx, false, `session_id = $1::text AND run_id = $2::text`, sessionID, runID)
}

func (s *store) EvidencePage(ctx context.Context, sessionID string, limit int, before *pagination.Position) ([]Evidence, bool, *pagination.Position, error) {
	if limit < 1 || limit > pagination.MaxLimit {
		limit = 50
	}
	createdAt, id := before.Values()
	items, err := s.listEvidencePage(ctx, sessionID, limit+1, createdAt, id)
	if err != nil {
		return nil, false, nil, err
	}
	more := len(items) > limit
	if more {
		// listEvidencePage returns chronological order. The extra row is the oldest.
		items = items[1:]
	}
	var next *pagination.Position
	if more && len(items) > 0 {
		first := items[0]
		next = &pagination.Position{CreatedAt: first.CreatedAt, ID: first.ID}
	}
	return items, more, next, nil
}

func (s *store) listEvidencePage(ctx context.Context, sessionID string, limit int, beforeAt, beforeID any) ([]Evidence, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, session_id::text, COALESCE(run_id::text, ''), target_resource_id::text, source_resource_id::text, capability, collected_at, window_start, window_end, content_hash, summary, NULL::jsonb, partial, untrusted, created_at FROM diagnosis_evidence e WHERE session_id=$1::text AND EXISTS (SELECT 1 FROM diagnosis_runs r WHERE r.id=e.run_id AND r.attempt=e.attempt AND NOT r.superseded) AND ($2::timestamptz IS NULL OR (created_at,id)<($2,$3)) ORDER BY created_at DESC,id DESC LIMIT $4`, sessionID, beforeAt, beforeID, limit)
	if err != nil {
		return nil, fmt.Errorf("list diagnosis evidence page: %w", err)
	}
	defer rows.Close()
	items := make([]Evidence, 0, limit)
	for rows.Next() {
		var item Evidence
		if err := rows.Scan(&item.ID, &item.SessionID, &item.RunID, &item.TargetResourceID, &item.SourceResourceID, &item.Capability, &item.CollectedAt, &item.WindowStart, &item.WindowEnd, &item.ContentHash, &item.Summary, &item.Content, &item.Partial, &item.Untrusted, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan diagnosis evidence page: %w", err)
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for left, right := 0, len(items)-1; left < right; left, right = left+1, right-1 {
		items[left], items[right] = items[right], items[left]
	}
	return items, nil
}

func (s *store) listEvidence(ctx context.Context, withContent bool, filter string, args ...any) ([]Evidence, error) {
	projection := "NULL::jsonb"
	if withContent {
		projection = "content"
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text, session_id::text, COALESCE(run_id::text, ''), target_resource_id::text, source_resource_id::text, capability, collected_at, window_start, window_end, content_hash, summary, `+projection+`, partial, untrusted, created_at FROM diagnosis_evidence e WHERE `+filter+` AND EXISTS (SELECT 1 FROM diagnosis_runs r WHERE r.id=e.run_id AND r.attempt=e.attempt AND NOT r.superseded) ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("list diagnosis evidence: %w", err)
	}
	defer rows.Close()
	items := make([]Evidence, 0)
	for rows.Next() {
		var item Evidence
		if err := rows.Scan(&item.ID, &item.SessionID, &item.RunID, &item.TargetResourceID, &item.SourceResourceID, &item.Capability, &item.CollectedAt, &item.WindowStart, &item.WindowEnd, &item.ContentHash, &item.Summary, &item.Content, &item.Partial, &item.Untrusted, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan diagnosis evidence: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) SetCollaboration(ctx context.Context, sessionID string, value int) (Session, error) {
	return scanSession(s.pool.QueryRow(ctx, `UPDATE diagnosis_sessions SET collaboration = $2, updated_at = now() WHERE id = $1::text RETURNING `+sessionFields, sessionID, value))
}

func (s *store) Runs(ctx context.Context, sessionID string) ([]Run, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, session_id::text, sequence, question_message_id::text, status, started_at, completed_at, collaboration, target_states, answer_message_id,attempt,causal_chain_status FROM diagnosis_runs WHERE session_id = $1::text AND NOT superseded AND ($2::text[] IS NULL OR id=ANY($2)) ORDER BY sequence`, sessionID, s.window)
	if err != nil {
		return nil, fmt.Errorf("list diagnosis runs: %w", err)
	}
	defer rows.Close()
	items := []Run{}
	for rows.Next() {
		var item Run
		if err := rows.Scan(&item.ID, &item.SessionID, &item.Sequence, &item.QuestionMessageID, &item.Status, &item.StartedAt, &item.CompletedAt, &item.Collaboration, &item.TargetStates, &item.AnswerMessageID, &item.Attempt, &item.CausalChainStatus); err != nil {
			return nil, fmt.Errorf("scan diagnosis run: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) saveTargetStates(ctx context.Context, runID string, states json.RawMessage) error {
	r := currentRun(ctx)
	if runID != r.ID {
		return ErrConflict
	}
	tx, err := s.executionTx(ctx, r.SessionID, false)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, `UPDATE diagnosis_runs SET target_states=$2::jsonb WHERE id=$1`, runID, states); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *store) CausalChains(ctx context.Context, sessionID string) ([]CausalChain, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, session_id::text, run_id::text, version, status, summary, nodes, links, created_at FROM diagnosis_causal_chains WHERE session_id = $1::text AND run_id IN (SELECT id FROM diagnosis_runs WHERE session_id=$1 AND NOT superseded) AND ($2::text[] IS NULL OR run_id=ANY($2)) ORDER BY version DESC`, sessionID, s.window)
	if err != nil {
		return nil, fmt.Errorf("list diagnosis causal chains: %w", err)
	}
	defer rows.Close()
	items := []CausalChain{}
	for rows.Next() {
		var item CausalChain
		if err := rows.Scan(&item.ID, &item.SessionID, &item.RunID, &item.Version, &item.Status, &item.Summary, &item.Nodes, &item.Links, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan diagnosis causal chain: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) Report(ctx context.Context, sessionID string) (Report, error) {
	var item Report
	err := s.pool.QueryRow(ctx, `SELECT id::text, session_id::text, status, conclusion, recommendations, evidence_ids::text[], created_at,run_id FROM diagnosis_reports WHERE session_id=$1 AND run_id IN (SELECT id FROM diagnosis_runs WHERE session_id=$1 AND NOT superseded) AND ($2::text[] IS NULL OR run_id=ANY($2)) ORDER BY created_at DESC LIMIT 1`, sessionID, s.window).Scan(&item.ID, &item.SessionID, &item.Status, &item.Conclusion, &item.Recommendations, &item.EvidenceIDs, &item.CreatedAt, &item.RunID)
	if err != nil {
		return Report{}, mapStoreError(err)
	}
	return item, nil
}

func (s *store) HeartbeatRun(ctx context.Context, sessionID, owner string, lease time.Duration) (bool, error) {
	// A queued follow-up must wait until the previous owner releases its post-processing lease.
	tag, err := s.pool.Exec(ctx, `UPDATE diagnosis_sessions SET lease_expires_at=clock_timestamp()+$3::interval,updated_at=now()
		WHERE id=$1 AND lease_owner=$2 AND lease_owner<>'' AND lease_expires_at>clock_timestamp()
		AND status NOT IN ('cancelled','failed')
		AND (SELECT status FROM diagnosis_runs WHERE session_id=$1 AND status<>'queued' ORDER BY sequence DESC LIMIT 1)
		 IN ('running','succeeded')`, sessionID, owner, lease.String())
	if err != nil {
		return false, mapStoreError(err)
	}
	return tag.RowsAffected() == 1, nil
}

func (s *store) ReleaseRunLease(ctx context.Context, sessionID, owner string) error {
	_, err := s.pool.Exec(ctx, `UPDATE diagnosis_sessions SET lease_owner='',
 lease_expires_at=(SELECT clock_timestamp()+make_interval(secs=>power(2,least(attempt-1,5)))
 FROM diagnosis_runs WHERE session_id=$1 AND status='running'),updated_at=now()
		WHERE id=$1::text AND lease_owner=$2`, sessionID, owner)
	return mapStoreError(err)
}

func (s *store) SetStatus(ctx context.Context, sessionID string, status Status) error {
	if status != StatusCollecting && status != StatusAnalyzing {
		return invalid("diagnosis status must be an active state")
	}
	tag, err := s.pool.Exec(ctx, `UPDATE diagnosis_sessions SET status=$2,updated_at=now() WHERE id=$1 AND lease_owner=$3 AND lease_expires_at>clock_timestamp() AND status IN ('planning','collecting','analyzing')`, sessionID, status, runLeaseOwner(ctx))
	if err != nil {
		return mapStoreError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

const sessionFields = `id::text, scope_id::text, application_ids::text[], actor_user_id::text, scope_shared, COALESCE(provider_id::text, ''), COALESCE(model_name, ''), application_context, status, title, error_code, error_message, started_at, completed_at, created_at, updated_at, collaboration`
const sessionSelect = `SELECT ` + sessionFields + ` FROM diagnosis_sessions`

type rowScanner interface{ Scan(...any) error }

func scanSession(row rowScanner) (Session, error) {
	var item Session
	if err := row.Scan(&item.ID, &item.ScopeID, &item.ApplicationIDs, &item.ActorUserID, &item.ScopeShared, &item.ProviderID, &item.ModelName, &item.ApplicationContext, &item.Status, &item.Title, &item.ErrorCode, &item.ErrorMessage, &item.StartedAt, &item.CompletedAt, &item.CreatedAt, &item.UpdatedAt, &item.Collaboration); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Session{}, ErrNotFound
		}
		return Session{}, fmt.Errorf("scan diagnosis session: %w", err)
	}
	return item, nil
}

func mapStoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23503", "23514", "22P02":
			return invalid("diagnosis references invalid or unavailable data")
		case "23505":
			return ErrConflict
		}
	}
	return fmt.Errorf("store diagnosis data: %w", err)
}

func readSnapshot(ctx context.Context, store Store, session Session) (Snapshot, error) {
	events, err := store.RecentEvents(ctx, session.ID, "", 0)
	if err != nil {
		return Snapshot{}, err
	}
	targets, err := store.Targets(ctx, session.ID)
	if err != nil {
		return Snapshot{}, err
	}
	messages, err := store.Messages(ctx, session.ID, 102)
	if err != nil {
		return Snapshot{}, err
	}
	var queuedMessages []Message
	if queueReader, ok := store.(interface {
		QueuedMessages(context.Context, string) ([]Message, error)
	}); ok {
		queuedMessages, err = queueReader.QueuedMessages(ctx, session.ID)
		if err != nil {
			return Snapshot{}, err
		}
		if len(queuedMessages) > 0 {
			queued := make(map[string]bool, len(queuedMessages))
			for _, message := range queuedMessages {
				queued[message.ID] = true
			}
			messages = slices.DeleteFunc(messages, func(message Message) bool { return queued[message.ID] })
		}
	}
	evidence, _, evidenceNext, err := store.EvidencePage(ctx, session.ID, 50, nil)
	if err != nil {
		return Snapshot{}, err
	}
	runs, err := store.Runs(ctx, session.ID)
	if err != nil {
		return Snapshot{}, err
	}
	chains, err := store.CausalChains(ctx, session.ID)
	if err != nil {
		return Snapshot{}, err
	}
	result := Snapshot{Session: session, Targets: targets, Messages: messages, QueuedMessages: queuedMessages, Evidence: evidence, Runs: runs, CausalChains: chains, Events: events}
	if evidenceNext != nil {
		cursor, cursorErr := pagination.EncodeCursor(*evidenceNext)
		if cursorErr != nil {
			return Snapshot{}, cursorErr
		}
		result.EvidenceNext = &cursor
	}
	if report, err := store.Report(ctx, session.ID); err == nil {
		result.Report = &report
	} else if !errors.Is(err, ErrNotFound) {
		return Snapshot{}, err
	}
	return result, nil
}
