package diagnosis

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store interface {
	Start(context.Context, StartInput) (Session, error)
	Get(context.Context, string) (Session, error)
	List(context.Context, string, string, int) ([]Session, error)
	SetScopeShared(context.Context, string, bool) (Session, error)
	SetCollaboration(context.Context, string, int) (Session, error)
	Delete(context.Context, string) error
	Targets(context.Context, string) ([]Target, error)
	AddTarget(context.Context, string, string) (Target, error)
	RemoveTarget(context.Context, string, string) error
	Messages(context.Context, string, int) ([]Message, error)
	AppendMessage(context.Context, string, AppendMessageInput) (Message, error)
	PinMessageSkillVersion(context.Context, string, string, string, string) (Message, error)
	PinMessageExecutionVersions(context.Context, string, string, AppendMessageInput) (Message, error)
	PinSessionSkillSnapshot(context.Context, string, map[string]string) (Session, error)
	CreatePlan(context.Context, string, string, []PlanStep) (Plan, error)
	Plan(context.Context, string) (Plan, error)
	UpdateStep(context.Context, string, string, string) (PlanStep, error)
	AppendEvent(context.Context, string, CreateEventInput) (Event, error)
	EventsAfter(context.Context, string, int64, int) ([]Event, error)
	SaveEvidence(context.Context, string, CreateEvidenceInput) (Evidence, error)
	Evidence(context.Context, string) ([]Evidence, error)
	RecentEvidence(context.Context, string, int) ([]Evidence, error)
	EvidenceForRun(context.Context, string, string) ([]Evidence, error)
	CreateRun(context.Context, string, string, int) (Run, error)
	FinishRun(context.Context, string, string) (Run, error)
	Runs(context.Context, string) ([]Run, error)
	SaveCausalChain(context.Context, CausalChain) (CausalChain, error)
	CausalChains(context.Context, string) ([]CausalChain, error)
	SaveReport(context.Context, Report) (Report, error)
	Report(context.Context, string) (Report, error)
	// ClaimRun atomically moves a queued session into planning.  Its boolean
	// result is false when another worker already owns an active run.
	ClaimRun(context.Context, string) (Session, bool, error)
	SetStatus(context.Context, string, Status) (Session, error)
	Reopen(context.Context, string) (Session, error)
	Finish(context.Context, string, Status, string, string) (Session, error)
}

type store struct{ pool *pgxpool.Pool }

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
	if len(applicationIDs) == 0 && input.ApplicationID != "" {
		applicationIDs = []string{input.ApplicationID}
	}
	contextJSON := input.ApplicationContext
	if len(contextJSON) == 0 {
		contextJSON = json.RawMessage(`{}`)
	}
	if len(applicationIDs) > 0 {
		input.ApplicationID = applicationIDs[0]
	}
	err = tx.QueryRow(ctx, `INSERT INTO diagnosis_sessions (scope_id, application_id, application_ids, actor_user_id, scope_shared, provider_id, model_name, application_context, status, title, collaboration) VALUES ($1::text, NULLIF($2, '')::text, $3::text[], NULLIF($4, '')::text, $5, NULLIF($6, '')::text, NULLIF($7, ''), $8::jsonb, 'queued', $9, $10) RETURNING id::text`, input.ScopeID, input.ApplicationID, applicationIDs, input.ActorUserID, input.ScopeShared, input.ProviderID, input.ModelName, contextJSON, input.Title, collaborationOrDefault(input.Collaboration)).Scan(&id)
	if err != nil {
		return Session{}, mapStoreError(err)
	}
	if len(input.TargetResourceIDs) > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO diagnosis_targets(session_id, resource_id)
			SELECT $1, resource_id FROM unnest($2::text[]) AS target(resource_id)`, id, input.TargetResourceIDs); err != nil {
			return Session{}, mapStoreError(err)
		}
	}
	metadata, err := marshalMessageMetadata(AppendMessageInput{SkillID: input.SkillID, SkillVersionID: input.SkillVersionID, ExpertID: input.ExpertID, ExpertVersionID: input.ExpertVersionID, ExpertGroupID: input.ExpertGroupID, ExpertGroupVersionID: input.ExpertGroupVersionID, SkillVersionDefault: input.SkillVersionDefault, ExpertVersionDefault: input.ExpertVersionDefault, ExpertGroupVersionDefault: input.ExpertGroupVersionDefault, Links: input.Links, Attachments: input.Attachments})
	if err != nil {
		return Session{}, fmt.Errorf("encode diagnosis message metadata: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO diagnosis_messages (session_id, role, content, metadata) VALUES ($1::text, 'user', $2, $3::jsonb)`, id, input.Question, metadata); err != nil {
		return Session{}, mapStoreError(err)
	}
	payload, _ := json.Marshal(map[string]any{"status": StatusQueued, "target_count": len(input.TargetResourceIDs)})
	if _, err := tx.Exec(ctx, `INSERT INTO diagnosis_events (session_id, event_type, payload) VALUES ($1::text, 'session.created', $2)`, id, payload); err != nil {
		return Session{}, mapStoreError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Session{}, fmt.Errorf("commit diagnosis session: %w", err)
	}
	return s.Get(ctx, id)
}

func (s *store) Get(ctx context.Context, id string) (Session, error) {
	return scanSession(s.pool.QueryRow(ctx, sessionSelect+` WHERE id = $1::text`, id))
}

func (s *store) List(ctx context.Context, scopeID, actorUserID string, limit int) ([]Session, error) {
	rows, err := s.pool.Query(ctx, sessionSelect+` WHERE scope_id = $1::text AND (actor_user_id = NULLIF($2, '')::text OR scope_shared) ORDER BY created_at DESC LIMIT $3`, scopeID, actorUserID, limit)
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
	var item Target
	err := s.pool.QueryRow(ctx, `INSERT INTO diagnosis_targets (session_id, resource_id) VALUES ($1::text, $2::text) ON CONFLICT DO NOTHING RETURNING session_id::text, resource_id::text, created_at`, sessionID, resourceID).Scan(&item.SessionID, &item.ResourceID, &item.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Target{SessionID: sessionID, ResourceID: resourceID}, nil
	}
	if err != nil {
		return Target{}, mapStoreError(err)
	}
	return item, nil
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

func (s *store) Messages(ctx context.Context, sessionID string, limit int) ([]Message, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, session_id::text, role, content, metadata, created_at FROM diagnosis_messages WHERE session_id = $1::text ORDER BY created_at DESC, id DESC LIMIT $2`, sessionID, limit)
	if err != nil {
		return nil, fmt.Errorf("list diagnosis messages: %w", err)
	}
	defer rows.Close()
	items := make([]Message, 0)
	for rows.Next() {
		var item Message
		var metadata []byte
		if err := rows.Scan(&item.ID, &item.SessionID, &item.Role, &item.Content, &metadata, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan diagnosis message: %w", err)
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

// AppendMessage locks the session so a new question becomes visible atomically
// with its queued status. The current worker keeps its lease through cleanup.
func (s *store) AppendMessage(ctx context.Context, sessionID string, input AppendMessageInput) (Message, error) {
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
	var item Message
	err = tx.QueryRow(ctx, `INSERT INTO diagnosis_messages(session_id,role,content,metadata) VALUES($1,$2,$3,$4::jsonb) RETURNING id,session_id,role,content,created_at`, sessionID, input.Role, input.Content, metadata).Scan(&item.ID, &item.SessionID, &item.Role, &item.Content, &item.CreatedAt)
	if err != nil {
		return Message{}, mapStoreError(err)
	}
	if input.Role == "user" {
		if _, err = tx.Exec(ctx, `UPDATE diagnosis_sessions SET status='queued',error_code='',error_message='',completed_at=NULL,updated_at=now() WHERE id=$1 AND status IN ('succeeded','failed','cancelled')`, sessionID); err != nil {
			return Message{}, mapStoreError(err)
		}
	}
	if err := json.Unmarshal(metadata, &item); err != nil {
		return Message{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Message{}, err
	}
	return item, nil
}

// PinMessageSkillVersion records the exact published version that the engine
// resolved for a user-selected skill. Published versions are immutable, so a
// later follow-up can safely reuse this version even if the skill default moves.
func (s *store) PinMessageSkillVersion(ctx context.Context, sessionID, messageID, skillID, skillVersionID string) (Message, error) {
	return s.PinMessageExecutionVersions(ctx, sessionID, messageID, AppendMessageInput{SkillID: skillID, SkillVersionID: skillVersionID})
}

func (s *store) PinMessageExecutionVersions(ctx context.Context, sessionID, messageID string, input AppendMessageInput) (Message, error) {
	var item Message
	var metadata []byte
	err := s.pool.QueryRow(ctx, `UPDATE diagnosis_messages
SET metadata = jsonb_set(
    jsonb_set(
      jsonb_set(
        jsonb_set(
          jsonb_set(
            jsonb_set(metadata, '{skill_id}', to_jsonb($3::text), true),
            '{skill_version_id}', to_jsonb($4::text), true
          ),
          '{expert_id}', to_jsonb($5::text), true
        ),
        '{expert_version_id}', to_jsonb($6::text), true
      ),
      '{expert_group_id}', to_jsonb($7::text), true
    ),
    '{expert_group_version_id}', to_jsonb($8::text), true
)
WHERE id = $2::text AND session_id = $1::text AND role = 'user'
RETURNING id::text, session_id::text, role, content, metadata, created_at`, sessionID, messageID, input.SkillID, input.SkillVersionID, input.ExpertID, input.ExpertVersionID, input.ExpertGroupID, input.ExpertGroupVersionID).Scan(&item.ID, &item.SessionID, &item.Role, &item.Content, &metadata, &item.CreatedAt)
	if err != nil {
		return Message{}, mapStoreError(err)
	}
	if err := json.Unmarshal(metadata, &item); err != nil {
		return Message{}, fmt.Errorf("decode diagnosis message metadata: %w", err)
	}
	return item, nil
}

func (s *store) PinSessionSkillSnapshot(ctx context.Context, sessionID string, versions map[string]string) (Session, error) {
	encoded, err := json.Marshal(versions)
	if err != nil {
		return Session{}, fmt.Errorf("encode diagnosis skill snapshot: %w", err)
	}
	return scanSession(s.pool.QueryRow(ctx, `UPDATE diagnosis_sessions SET skill_snapshot=$2::jsonb,updated_at=now() WHERE id=$1::text RETURNING `+sessionFields, sessionID, encoded))
}

func marshalMessageMetadata(input AppendMessageInput) ([]byte, error) {
	return json.Marshal(map[string]any{
		"skill_id": input.SkillID, "skill_version_id": input.SkillVersionID, "expert_id": input.ExpertID, "expert_version_id": input.ExpertVersionID, "expert_group_id": input.ExpertGroupID, "expert_group_version_id": input.ExpertGroupVersionID,
		"skill_version_default": input.SkillVersionDefault, "expert_version_default": input.ExpertVersionDefault, "expert_group_version_default": input.ExpertGroupVersionDefault,
		"links": input.Links, "attachments": input.Attachments,
	})
}

func (s *store) CreatePlan(ctx context.Context, sessionID, summary string, steps []PlanStep) (Plan, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Plan{}, fmt.Errorf("begin diagnosis plan: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO diagnosis_plans (session_id, summary) VALUES ($1::text, $2) ON CONFLICT (session_id) DO UPDATE SET summary = EXCLUDED.summary, updated_at = now() RETURNING id::text`, sessionID, summary).Scan(&id); err != nil {
		return Plan{}, mapStoreError(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM diagnosis_plan_steps WHERE plan_id = $1::text`, id); err != nil {
		return Plan{}, mapStoreError(err)
	}
	for index, step := range steps {
		if _, err := tx.Exec(ctx, `INSERT INTO diagnosis_plan_steps (plan_id, sequence, phase, status, title, detail) VALUES ($1::text, $2, $3, $4, $5, $6)`, id, index+1, step.Phase, step.Status, step.Title, step.Detail); err != nil {
			return Plan{}, mapStoreError(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Plan{}, fmt.Errorf("commit diagnosis plan: %w", err)
	}
	return s.plan(ctx, sessionID)
}

func (s *store) UpdateStep(ctx context.Context, stepID, status, detail string) (PlanStep, error) {
	var item PlanStep
	err := s.pool.QueryRow(ctx, `UPDATE diagnosis_plan_steps SET status = $2, detail = $3, updated_at = now() WHERE id = $1::text RETURNING id::text, plan_id::text, sequence, phase, status, title, detail, created_at, updated_at`, stepID, status, detail).Scan(&item.ID, &item.PlanID, &item.Sequence, &item.Phase, &item.Status, &item.Title, &item.Detail, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return PlanStep{}, mapStoreError(err)
	}
	return item, nil
}

func (s *store) AppendEvent(ctx context.Context, sessionID string, input CreateEventInput) (Event, error) {
	payload, err := json.Marshal(input.Payload)
	if err != nil {
		return Event{}, fmt.Errorf("encode diagnosis event: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Event{}, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var id string
	if err := tx.QueryRow(ctx, `SELECT id FROM diagnosis_sessions WHERE id=$1 FOR UPDATE`, sessionID).Scan(&id); err != nil {
		return Event{}, mapStoreError(err)
	}
	var item Event
	err = tx.QueryRow(ctx, `INSERT INTO diagnosis_events (session_id, event_type, payload) VALUES ($1::text, $2, $3) RETURNING id, session_id::text, event_type, payload, created_at`, sessionID, input.Type, payload).Scan(&item.ID, &item.SessionID, &item.Type, &item.Payload, &item.CreatedAt)
	if err != nil {
		return Event{}, mapStoreError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Event{}, err
	}
	return item, nil
}

func (s *store) EventsAfter(ctx context.Context, sessionID string, after int64, limit int) ([]Event, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, session_id::text, event_type, payload, created_at FROM diagnosis_events WHERE session_id = $1::text AND id > $2 ORDER BY id LIMIT $3`, sessionID, after, limit)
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
	err := s.pool.QueryRow(ctx, `INSERT INTO diagnosis_evidence (session_id, run_id, target_resource_id, source_resource_id, capability, collected_at, window_start, window_end, content_hash, summary, content, partial, untrusted) VALUES ($1::text, NULLIF($2, '')::text, NULLIF($3, '')::text, NULLIF($4, '')::text, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING id::text, session_id::text, COALESCE(run_id::text, ''), target_resource_id::text, source_resource_id::text, capability, collected_at, window_start, window_end, content_hash, summary, content, partial, untrusted, created_at`, sessionID, input.RunID, input.TargetResourceID, input.SourceResourceID, input.Capability, input.CollectedAt, input.WindowStart, input.WindowEnd, hex.EncodeToString(digest[:]), summary, content, input.Partial, input.Untrusted).Scan(&item.ID, &item.SessionID, &item.RunID, &item.TargetResourceID, &item.SourceResourceID, &item.Capability, &item.CollectedAt, &item.WindowStart, &item.WindowEnd, &item.ContentHash, &item.Summary, &item.Content, &item.Partial, &item.Untrusted, &item.CreatedAt)
	if err != nil {
		return Evidence{}, mapStoreError(err)
	}
	return item, nil
}

func (s *store) Evidence(ctx context.Context, sessionID string) ([]Evidence, error) {
	return s.listEvidence(ctx, `session_id = $1::text`, sessionID)
}

func (s *store) RecentEvidence(ctx context.Context, sessionID string, limit int) ([]Evidence, error) {
	if limit <= 0 || limit > 8 {
		limit = 8
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text, session_id::text, COALESCE(run_id::text, ''), target_resource_id::text, source_resource_id::text, capability, collected_at, window_start, window_end, content_hash, summary, content, partial, untrusted, created_at FROM diagnosis_evidence WHERE session_id = $1::text ORDER BY collected_at DESC, id DESC LIMIT $2`, sessionID, limit)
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
	return s.listEvidence(ctx, `session_id = $1::text AND run_id = $2::text`, sessionID, runID)
}

func (s *store) listEvidence(ctx context.Context, filter string, args ...any) ([]Evidence, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, session_id::text, COALESCE(run_id::text, ''), target_resource_id::text, source_resource_id::text, capability, collected_at, window_start, window_end, content_hash, summary, content, partial, untrusted, created_at FROM diagnosis_evidence WHERE `+filter+` ORDER BY created_at, id`, args...)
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

func (s *store) CreateRun(ctx context.Context, sessionID, questionMessageID string, collaboration int) (Run, error) {
	var item Run
	err := s.pool.QueryRow(ctx, `INSERT INTO diagnosis_runs (session_id, sequence, question_message_id, collaboration) SELECT $1::text, COALESCE(MAX(sequence), 0) + 1, NULLIF($2, '')::text, $3 FROM diagnosis_runs WHERE session_id = $1::text RETURNING id::text, session_id::text, sequence, question_message_id::text, status, started_at, completed_at, collaboration`, sessionID, questionMessageID, collaborationOrDefault(collaboration)).Scan(&item.ID, &item.SessionID, &item.Sequence, &item.QuestionMessageID, &item.Status, &item.StartedAt, &item.CompletedAt, &item.Collaboration)
	if err != nil {
		return Run{}, mapStoreError(err)
	}
	return item, nil
}

func (s *store) FinishRun(ctx context.Context, runID, status string) (Run, error) {
	var item Run
	err := s.pool.QueryRow(ctx, `UPDATE diagnosis_runs SET status = $2, completed_at = now() WHERE id = $1::text RETURNING id::text, session_id::text, sequence, question_message_id::text, status, started_at, completed_at, collaboration`, runID, status).Scan(&item.ID, &item.SessionID, &item.Sequence, &item.QuestionMessageID, &item.Status, &item.StartedAt, &item.CompletedAt, &item.Collaboration)
	if err != nil {
		return Run{}, mapStoreError(err)
	}
	return item, nil
}

func (s *store) Runs(ctx context.Context, sessionID string) ([]Run, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, session_id::text, sequence, question_message_id::text, status, started_at, completed_at, collaboration, target_states FROM diagnosis_runs WHERE session_id = $1::text ORDER BY sequence`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("list diagnosis runs: %w", err)
	}
	defer rows.Close()
	items := []Run{}
	for rows.Next() {
		var item Run
		if err := rows.Scan(&item.ID, &item.SessionID, &item.Sequence, &item.QuestionMessageID, &item.Status, &item.StartedAt, &item.CompletedAt, &item.Collaboration, &item.TargetStates); err != nil {
			return nil, fmt.Errorf("scan diagnosis run: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) SaveCausalChain(ctx context.Context, input CausalChain) (CausalChain, error) {
	if err := s.validateCausalChain(ctx, input); err != nil {
		return CausalChain{}, err
	}
	nodes, _ := json.Marshal(input.Nodes)
	links, _ := json.Marshal(input.Links)
	var item CausalChain
	err := s.pool.QueryRow(ctx, `WITH retired AS (UPDATE diagnosis_causal_chains SET status = 'superseded' WHERE session_id = $1::text AND status = 'active') INSERT INTO diagnosis_causal_chains (session_id, run_id, version, status, summary, nodes, links) SELECT $1::text, $2::text, COALESCE(MAX(version), 0) + 1, $3, $4, $5, $6 FROM diagnosis_causal_chains WHERE session_id = $1::text RETURNING id::text, session_id::text, run_id::text, version, status, summary, nodes, links, created_at`, input.SessionID, input.RunID, input.Status, input.Summary, nodes, links).Scan(&item.ID, &item.SessionID, &item.RunID, &item.Version, &item.Status, &item.Summary, &item.Nodes, &item.Links, &item.CreatedAt)
	if err != nil {
		return CausalChain{}, mapStoreError(err)
	}
	return item, nil
}

func (s *store) saveTargetStates(ctx context.Context, runID string, states json.RawMessage) error {
	_, err := s.pool.Exec(ctx, `UPDATE diagnosis_runs SET target_states=$2::jsonb WHERE id=$1`, runID, states)
	return err
}

func (s *store) CausalChains(ctx context.Context, sessionID string) ([]CausalChain, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, session_id::text, run_id::text, version, status, summary, nodes, links, created_at FROM diagnosis_causal_chains WHERE session_id = $1::text ORDER BY version DESC`, sessionID)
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

func (s *store) validateCausalChain(ctx context.Context, chain CausalChain) error {
	if chain.SessionID == "" || chain.RunID == "" || (chain.Status != "active" && chain.Status != "partial") {
		return invalid("causal chain is invalid")
	}
	var count int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM diagnosis_runs WHERE id = $1::text AND session_id = $2::text`, chain.RunID, chain.SessionID).Scan(&count); err != nil || count != 1 {
		return invalid("causal chain run must belong to the diagnosis session")
	}
	evidence := map[string]struct{}{}
	for _, node := range chain.Nodes {
		for _, id := range node.EvidenceIDs {
			evidence[id] = struct{}{}
		}
	}
	for _, link := range chain.Links {
		for _, id := range link.EvidenceIDs {
			evidence[id] = struct{}{}
		}
	}
	ids := make([]string, 0, len(evidence))
	for id := range evidence {
		ids = append(ids, id)
	}
	return s.validateEvidenceReferences(ctx, chain.SessionID, ids)
}

func (s *store) SaveReport(ctx context.Context, input Report) (Report, error) {
	if err := s.validateEvidenceReferences(ctx, input.SessionID, input.EvidenceIDs); err != nil {
		return Report{}, err
	}
	var item Report
	err := s.pool.QueryRow(ctx, `INSERT INTO diagnosis_reports (session_id, status, conclusion, recommendations, evidence_ids) VALUES ($1::text, $2, $3, $4, $5::text[]) ON CONFLICT (session_id) DO UPDATE SET status = EXCLUDED.status, conclusion = EXCLUDED.conclusion, recommendations = EXCLUDED.recommendations, evidence_ids = EXCLUDED.evidence_ids RETURNING id::text, session_id::text, status, conclusion, recommendations, evidence_ids::text[], created_at`, input.SessionID, input.Status, input.Conclusion, input.Recommendations, input.EvidenceIDs).Scan(&item.ID, &item.SessionID, &item.Status, &item.Conclusion, &item.Recommendations, &item.EvidenceIDs, &item.CreatedAt)
	if err != nil {
		return Report{}, mapStoreError(err)
	}
	return item, nil
}

func (s *store) validateEvidenceReferences(ctx context.Context, sessionID string, evidenceIDs []string) error {
	if len(evidenceIDs) == 0 {
		return nil
	}
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM diagnosis_evidence WHERE session_id = $1::text AND id = ANY($2::text[])`, sessionID, evidenceIDs).Scan(&count)
	if err != nil {
		return mapStoreError(err)
	}
	if count != len(evidenceIDs) {
		return invalid("all referenced Evidence must belong to the diagnosis session")
	}
	return nil
}

func (s *store) Report(ctx context.Context, sessionID string) (Report, error) {
	var item Report
	err := s.pool.QueryRow(ctx, `SELECT id::text, session_id::text, status, conclusion, recommendations, evidence_ids::text[], created_at FROM diagnosis_reports WHERE session_id = $1::text`, sessionID).Scan(&item.ID, &item.SessionID, &item.Status, &item.Conclusion, &item.Recommendations, &item.EvidenceIDs, &item.CreatedAt)
	if err != nil {
		return Report{}, mapStoreError(err)
	}
	return item, nil
}

func (s *store) ClaimRun(ctx context.Context, sessionID string) (Session, bool, error) {
	var item Session
	err := s.pool.QueryRow(ctx, `UPDATE diagnosis_sessions
		SET status = 'planning', updated_at = now()
		WHERE id = $1::text AND status = 'queued'
		RETURNING id::text, scope_id::text, COALESCE(provider_id::text, ''), COALESCE(model_name, ''),
			actor_user_id::text, status, title, error_code, error_message,
			started_at, completed_at, created_at, updated_at`, sessionID).
		Scan(&item.ID, &item.ScopeID, &item.ProviderID, &item.ModelName,
			&item.ActorUserID, &item.Status, &item.Title, &item.ErrorCode,
			&item.ErrorMessage, &item.StartedAt, &item.CompletedAt, &item.CreatedAt,
			&item.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, mapStoreError(err)
	}
	return item, true, nil
}

func (s *store) ClaimRunLease(ctx context.Context, sessionID, owner string, lease time.Duration) (Session, bool, error) {
	var item Session
	err := s.pool.QueryRow(ctx, `WITH candidate AS MATERIALIZED (
			SELECT id FROM diagnosis_sessions
			WHERE id=$1::text AND status IN ('queued','planning','collecting','analyzing') AND (lease_expires_at IS NULL OR lease_expires_at<=now())
			FOR UPDATE
		), abandoned_runs AS (
			UPDATE diagnosis_runs SET status='failed',completed_at=now()
			WHERE session_id IN (SELECT id FROM candidate) AND status='running'
		)
		UPDATE diagnosis_sessions
		SET started_at=CASE WHEN status='queued' THEN now() ELSE started_at END,status='planning', lease_owner=$2, lease_expires_at=now()+$3::interval, updated_at=now()
		WHERE id IN (SELECT id FROM candidate)
		RETURNING `+sessionFields, sessionID, owner, lease.String()).Scan(
		&item.ID, &item.ScopeID, &item.ApplicationID, &item.ApplicationIDs, &item.ActorUserID, &item.ScopeShared,
		&item.ProviderID, &item.ModelName, &item.ApplicationContext, &item.SkillSnapshot, &item.Status, &item.Title, &item.ErrorCode,
		&item.ErrorMessage, &item.StartedAt, &item.CompletedAt, &item.CreatedAt, &item.UpdatedAt,
		&item.Collaboration)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, mapStoreError(err)
	}
	return item, true, nil
}

func (s *store) HeartbeatRun(ctx context.Context, sessionID, owner string, lease time.Duration) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE diagnosis_sessions SET lease_expires_at=now()+$3::interval,updated_at=now()
		WHERE id=$1::text AND lease_owner=$2 AND lease_expires_at>now()`, sessionID, owner, lease.String())
	if err != nil {
		return false, mapStoreError(err)
	}
	return tag.RowsAffected() == 1, nil
}

func (s *store) ReleaseRunLease(ctx context.Context, sessionID, owner string) error {
	_, err := s.pool.Exec(ctx, `UPDATE diagnosis_sessions SET lease_owner='',lease_expires_at=NULL,updated_at=now()
		WHERE id=$1::text AND lease_owner=$2`, sessionID, owner)
	return mapStoreError(err)
}

func (s *store) Finish(ctx context.Context, sessionID string, status Status, code, message string) (Session, error) {
	if status != StatusSucceeded && status != StatusFailed && status != StatusCancelled {
		return Session{}, invalid("a diagnosis can only finish as succeeded, failed, or cancelled")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Session{}, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var id string
	if err := tx.QueryRow(ctx, `SELECT id FROM diagnosis_sessions WHERE id=$1 FOR UPDATE`, sessionID).Scan(&id); err != nil {
		return Session{}, mapStoreError(err)
	}
	owner := runLeaseOwner(ctx)
	// Finish and concurrent user appends serialize on the same session row.
	// Queue an unanswered question in this transaction, including when the
	// previous assistant message was committed after that question.
	query := `WITH completion AS (
 SELECT CASE WHEN $2::text IN ('succeeded','failed') AND EXISTS (
  SELECT 1 FROM diagnosis_runs WHERE session_id=$1 AND status='running'
  AND question_message_id<>(SELECT id FROM diagnosis_messages WHERE session_id=$1 AND role='user' ORDER BY created_at DESC,id DESC LIMIT 1)
 ) THEN 'queued' ELSE $2 END AS status
 ) UPDATE diagnosis_sessions SET status=completion.status,
 error_code=CASE WHEN completion.status='queued' THEN '' ELSE $3 END,
 error_message=CASE WHEN completion.status='queued' THEN '' ELSE $4 END,
 completed_at=CASE WHEN completion.status<>'queued' THEN now() END,updated_at=now()`
	if owner == "" {
		query += `,lease_owner='',lease_expires_at=NULL`
	}
	query += ` FROM completion WHERE id=$1 AND diagnosis_sessions.status NOT IN ('succeeded','failed','cancelled')`
	args := []any{sessionID, status, code, message}
	if owner != "" {
		query += ` AND lease_owner=$5 AND lease_expires_at>now()`
		args = append(args, owner)
	}
	tag, err := tx.Exec(ctx, query, args...)
	if err != nil {
		return Session{}, mapStoreError(err)
	}
	if tag.RowsAffected() == 0 {
		return Session{}, ErrConflict
	}
	if err := tx.Commit(ctx); err != nil {
		return Session{}, err
	}
	return s.Get(ctx, sessionID)
}

func (s *store) SetStatus(ctx context.Context, sessionID string, status Status) (Session, error) {
	if status != StatusQueued && status != StatusPlanning && status != StatusCollecting && status != StatusAnalyzing {
		return Session{}, invalid("diagnosis status must be an active state")
	}
	owner := runLeaseOwner(ctx)
	query := `UPDATE diagnosis_sessions SET status=$2,updated_at=now() WHERE id=$1::text AND status NOT IN ('succeeded','failed','cancelled')`
	args := []any{sessionID, status}
	if owner != "" {
		query += ` AND lease_owner=$3 AND lease_expires_at>now()`
		args = append(args, owner)
	}
	tag, err := s.pool.Exec(ctx, query, args...)
	if err != nil {
		return Session{}, mapStoreError(err)
	}
	if tag.RowsAffected() == 0 {
		return Session{}, ErrConflict
	}
	return s.Get(ctx, sessionID)
}

func (s *store) Reopen(ctx context.Context, sessionID string) (Session, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE diagnosis_sessions SET status='queued',error_code='',error_message='',completed_at=NULL,updated_at=now() WHERE id=$1::text AND status IN ('succeeded','failed','cancelled')`, sessionID)
	if err != nil {
		return Session{}, mapStoreError(err)
	}
	if tag.RowsAffected() == 0 {
		return s.Get(ctx, sessionID)
	}
	return s.Get(ctx, sessionID)
}

func (s *store) plan(ctx context.Context, sessionID string) (Plan, error) {
	var item Plan
	err := s.pool.QueryRow(ctx, `SELECT id::text, session_id::text, summary, created_at, updated_at FROM diagnosis_plans WHERE session_id = $1::text`, sessionID).Scan(&item.ID, &item.SessionID, &item.Summary, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return Plan{}, mapStoreError(err)
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text, plan_id::text, sequence, phase, status, title, detail, created_at, updated_at FROM diagnosis_plan_steps WHERE plan_id = $1::text ORDER BY sequence`, item.ID)
	if err != nil {
		return Plan{}, fmt.Errorf("list diagnosis plan steps: %w", err)
	}
	defer rows.Close()
	item.Steps = make([]PlanStep, 0)
	for rows.Next() {
		var step PlanStep
		if err := rows.Scan(&step.ID, &step.PlanID, &step.Sequence, &step.Phase, &step.Status, &step.Title, &step.Detail, &step.CreatedAt, &step.UpdatedAt); err != nil {
			return Plan{}, fmt.Errorf("scan diagnosis plan step: %w", err)
		}
		item.Steps = append(item.Steps, step)
	}
	if err := rows.Err(); err != nil {
		return Plan{}, err
	}
	return item, nil
}

func (s *store) Plan(ctx context.Context, sessionID string) (Plan, error) {
	return s.plan(ctx, sessionID)
}

const sessionFields = `id::text, scope_id::text, COALESCE(application_id::text, ''), application_ids::text[], actor_user_id::text, scope_shared, COALESCE(provider_id::text, ''), COALESCE(model_name, ''), application_context, skill_snapshot, status, title, error_code, error_message, started_at, completed_at, created_at, updated_at, collaboration`
const sessionSelect = `SELECT ` + sessionFields + ` FROM diagnosis_sessions`

type rowScanner interface{ Scan(...any) error }

func scanSession(row rowScanner) (Session, error) {
	var item Session
	if err := row.Scan(&item.ID, &item.ScopeID, &item.ApplicationID, &item.ApplicationIDs, &item.ActorUserID, &item.ScopeShared, &item.ProviderID, &item.ModelName, &item.ApplicationContext, &item.SkillSnapshot, &item.Status, &item.Title, &item.ErrorCode, &item.ErrorMessage, &item.StartedAt, &item.CompletedAt, &item.CreatedAt, &item.UpdatedAt, &item.Collaboration); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Session{}, ErrNotFound
		}
		return Session{}, fmt.Errorf("scan diagnosis session: %w", err)
	}
	if len(item.ApplicationIDs) == 0 && item.ApplicationID != "" {
		item.ApplicationIDs = []string{item.ApplicationID}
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
