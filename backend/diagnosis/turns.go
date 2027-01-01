package diagnosis

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"opsseek/backend/engine"
	"opsseek/backend/observability"
)

const maxRunAttempts = 3

type claimedRunKey struct{}

func currentRun(ctx context.Context) Run { r, _ := ctx.Value(claimedRunKey{}).(Run); return r }
func (session Session) executionContext(ctx context.Context, token string) context.Context {
	return context.WithValue(withRunLease(ctx, token), claimedRunKey{}, session.activeRun)
}

// Call with the session locked, in the same transaction as the user message.
func enqueueQuestion(ctx context.Context, tx pgx.Tx, sessionID, questionID string) error {
	var runID string
	err := tx.QueryRow(ctx, `INSERT INTO diagnosis_runs(session_id,sequence,question_message_id,status)
 SELECT id,1+coalesce((SELECT max(sequence) FROM diagnosis_runs WHERE session_id=$1),0),$2,'queued'
 FROM diagnosis_sessions WHERE id=$1 RETURNING id`, sessionID, questionID).Scan(&runID)
	if err != nil {
		return mapStoreError(err)
	}
	_, err = insertEvent(ctx, tx, sessionID, runID, CreateEventInput{Type: "message.created", Payload: map[string]any{"role": "user", "message_id": questionID}})
	return err
}

// The queue wakes a session. Only the oldest unfinished question may run.
// Recovery claims the same run with a fresh attempt and execution identity.
func (s *store) ClaimRunLease(ctx context.Context, id, token string, lease time.Duration) (Session, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Session{}, false, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	item, err := scanSession(tx.QueryRow(ctx, `UPDATE diagnosis_sessions SET
 started_at=CASE WHEN status='queued' THEN now() ELSE started_at END,status='planning',
 lease_owner=$2,lease_expires_at=now()+$3::interval,updated_at=now()
 WHERE id=$1 AND status IN ('queued','planning','collecting','analyzing')
 AND (lease_expires_at IS NULL OR lease_expires_at<=now()) RETURNING `+sessionFields, id, token, lease.String()))
	if errors.Is(err, ErrNotFound) {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, err
	}
	r := &item.activeRun
	var config []byte
	// Read the session selection under the same lock as the application context.
	err = tx.QueryRow(ctx, `WITH head AS (
 SELECT id AS run_id,CASE WHEN attempt=0 THEN ARRAY(
 SELECT resource_id FROM diagnosis_targets WHERE session_id=$1 ORDER BY created_at,resource_id
 ) ELSE target_ids END AS selected
 FROM diagnosis_runs WHERE session_id=$1 AND status IN ('queued','running') ORDER BY sequence LIMIT 1
 )
 UPDATE diagnosis_runs SET status='running',attempt=attempt+1,started_at=coalesce(started_at,now()),
 target_ids=head.selected,target_states=coalesce((SELECT jsonb_agg(jsonb_build_object('resource_id',target,'status','pending')) FROM unnest(head.selected) target),'[]'),
 collaboration=CASE WHEN attempt=0 THEN $2 ELSE collaboration END,
 execution_config=coalesce(execution_config,(SELECT jsonb_build_object(
 'provider_id',provider_id,'model_name',model_name,
 'application_ids',application_ids,'context',application_context) FROM diagnosis_sessions WHERE id=$1))
 FROM head WHERE id=head.run_id
 RETURNING id,session_id,sequence,question_message_id,collaboration,target_ids,status,started_at,attempt,execution_config`, id, item.Collaboration).
		Scan(&r.ID, &r.SessionID, &r.Sequence, &r.QuestionMessageID, &r.Collaboration, &r.TargetIDs, &r.Status, &r.StartedAt, &r.Attempt, &config)
	if err != nil {
		return Session{}, false, mapStoreError(err)
	}
	if err = item.applyExecutionConfig(config); err != nil {
		return Session{}, false, err
	}
	if r.Attempt > 1 {
		owner := engine.Request{Purpose: engine.PurposeDiagnosis, ScopeID: item.ScopeID, ActorID: dereference(item.ActorUserID)}
		for attempt := 1; attempt <= min(r.Attempt-1, maxRunAttempts); attempt++ {
			usage, recoverErr := engine.RecoverAttempt(ctx, tx, owner, r.ID, attempt)
			if recoverErr != nil {
				return Session{}, false, recoverErr
			}
			r.priorUsage.TotalTokens += usage.TotalTokens
			r.priorUsage.ToolCallCount += usage.ToolCallCount
			r.priorUsage.Estimated = r.priorUsage.Estimated || usage.Estimated
		}
		observability.RecordLeaseRecovery(ctx, "diagnosis")
	}
	item.Collaboration = r.Collaboration
	if err = tx.Commit(ctx); err != nil {
		return Session{}, false, err
	}
	return item, true, nil
}

func (s *Session) applyExecutionConfig(config []byte) error {
	var saved struct {
		ProviderID     string          `json:"provider_id"`
		ModelName      string          `json:"model_name"`
		ApplicationIDs []string        `json:"application_ids"`
		Context        json.RawMessage `json:"context"`
	}
	if err := json.Unmarshal(config, &saved); err != nil {
		return err
	}
	s.ProviderID, s.ModelName = saved.ProviderID, saved.ModelName
	s.ApplicationIDs, s.ApplicationContext = saved.ApplicationIDs, saved.Context
	return nil
}

// Acquire locks in the same order as turn completion. The session serializes
// event IDs before either becomes visible to readers.
func lockChainSession(ctx context.Context, tx pgx.Tx, runID string) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM diagnosis_sessions WHERE id=(SELECT session_id FROM diagnosis_runs WHERE id=$1) FOR UPDATE`, runID)
	return err
}

func (s *store) ClaimCausalChain(ctx context.Context, id, owner string, lease time.Duration) (CausalChainWork, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CausalChainWork{}, false, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if err = lockChainSession(ctx, tx, id); err != nil {
		return CausalChainWork{}, false, err
	}
	var sessionID string
	var attempts, runAttempt int
	err = tx.QueryRow(ctx, `SELECT session_id,causal_chain_attempt,attempt
	FROM diagnosis_runs WHERE id=$1 AND NOT superseded FOR UPDATE`, id).Scan(&sessionID, &attempts, &runAttempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return CausalChainWork{}, false, nil
	}
	if err != nil {
		return CausalChainWork{}, false, mapStoreError(err)
	}
	var available bool
	if err = tx.QueryRow(ctx, `SELECT causal_chain_status='queued' OR
 (causal_chain_status='running' AND causal_chain_lease_until<=clock_timestamp())
 FROM diagnosis_runs WHERE id=$1`, id).Scan(&available); err != nil {
		return CausalChainWork{}, false, err
	}
	if !available {
		return CausalChainWork{}, false, tx.Commit(ctx)
	}
	if attempts >= 3 {
		if _, err = tx.Exec(ctx, `UPDATE diagnosis_runs SET causal_chain_status='failed',causal_chain_lease_owner='',causal_chain_lease_until=NULL WHERE id=$1`, id); err != nil {
			return CausalChainWork{}, false, err
		}
		if err = appendCausalChainEvent(ctx, tx, sessionID, id, "causal_chain.failed", runAttempt); err != nil {
			return CausalChainWork{}, false, err
		}
		return CausalChainWork{}, false, tx.Commit(ctx)
	}
	var work CausalChainWork
	var config []byte
	err = tx.QueryRow(ctx, `UPDATE diagnosis_runs SET causal_chain_status='running',causal_chain_attempt=causal_chain_attempt+1,
 causal_chain_lease_owner=$2,causal_chain_lease_until=clock_timestamp()+$3::interval
 WHERE id=$1 RETURNING causal_chain_attempt,id::text,session_id::text,sequence,question_message_id::text,status,
 started_at,completed_at,collaboration,target_states,answer_message_id,attempt,execution_config,target_ids`, id, owner, lease.String()).
		Scan(&work.Attempt, &work.Run.ID, &work.Run.SessionID, &work.Run.Sequence, &work.Run.QuestionMessageID,
			&work.Run.Status, &work.Run.StartedAt, &work.Run.CompletedAt, &work.Run.Collaboration,
			&work.Run.TargetStates, &work.Run.AnswerMessageID, &work.Run.Attempt, &config, &work.Run.TargetIDs)
	if err != nil {
		return CausalChainWork{}, false, mapStoreError(err)
	}
	work.Run.CausalChainStatus = "running"
	work.Session, err = scanSession(tx.QueryRow(ctx, sessionSelect+` WHERE id=$1`, sessionID))
	if err != nil {
		return CausalChainWork{}, false, err
	}
	if err = work.Session.applyExecutionConfig(config); err != nil {
		return CausalChainWork{}, false, err
	}
	work.Session.Collaboration = work.Run.Collaboration
	err = tx.QueryRow(ctx, `SELECT id::text,session_id::text,run_id::text,status,conclusion,recommendations,evidence_ids,created_at
 FROM diagnosis_reports WHERE run_id=$1`, id).Scan(&work.Report.ID, &work.Report.SessionID, &work.Report.RunID,
		&work.Report.Status, &work.Report.Conclusion, &work.Report.Recommendations, &work.Report.EvidenceIDs, &work.Report.CreatedAt)
	if err != nil {
		return CausalChainWork{}, false, mapStoreError(err)
	}
	reader := &store{pool: tx}
	work.Evidence, err = reader.EvidenceForRun(ctx, sessionID, id)
	if err != nil {
		return CausalChainWork{}, false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return CausalChainWork{}, false, err
	}
	return work, true, nil
}

func (s *store) HeartbeatCausalChain(ctx context.Context, id, owner string, lease time.Duration) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE diagnosis_runs SET causal_chain_lease_until=clock_timestamp()+$3::interval
    WHERE id=$1 AND NOT superseded AND causal_chain_status='running' AND causal_chain_lease_owner=$2
    AND causal_chain_lease_until>clock_timestamp()`, id, owner, lease.String())
	if err != nil {
		return false, mapStoreError(err)
	}
	return tag.RowsAffected() == 1, nil
}

func (s *store) FinishCausalChain(ctx context.Context, id, owner string, chain *CausalChain) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if err = lockChainSession(ctx, tx, id); err != nil {
		return err
	}
	var sessionID string
	var attempt int
	err = tx.QueryRow(ctx, `SELECT session_id,attempt FROM diagnosis_runs WHERE id=$1 AND NOT superseded AND causal_chain_status='running'
 AND causal_chain_lease_owner=$2 AND causal_chain_lease_until>clock_timestamp() FOR UPDATE`, id, owner).Scan(&sessionID, &attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return mapStoreError(err)
	}
	eventType := "causal_chain.failed"
	if chain != nil {
		chain.normalizeSlices()
		if err = tx.QueryRow(ctx, `INSERT INTO diagnosis_causal_chains(session_id,run_id,status,summary,nodes,links)
 VALUES ($1,$2,$3,$4,$5,$6)
 RETURNING id::text,created_at`, sessionID, id, chain.Status, chain.Summary, chain.Nodes, chain.Links).
			Scan(&chain.ID, &chain.CreatedAt); err != nil {
			return mapStoreError(err)
		}
		chain.SessionID, chain.RunID = sessionID, id
		eventType = "causal_chain.ready"
	}
	chainStatus := "failed"
	if chain != nil {
		chainStatus = "succeeded"
	}
	if _, err = tx.Exec(ctx, `UPDATE diagnosis_runs SET causal_chain_status=$2,causal_chain_lease_owner='',causal_chain_lease_until=NULL WHERE id=$1`, id, chainStatus); err != nil {
		return err
	}
	if err = appendCausalChainEvent(ctx, tx, sessionID, id, eventType, attempt); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func appendCausalChainEvent(ctx context.Context, tx pgx.Tx, sessionID, runID, eventType string, attempt int) error {
	var payload []byte
	var err error
	if attempt > 0 {
		payload, err = json.Marshal(map[string]any{"run_id": runID, "attempt": attempt})
	} else {
		payload, err = json.Marshal(map[string]any{"run_id": runID})
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO diagnosis_events(session_id,run_id,event_type,payload) VALUES($1,$2,$3,$4)`, sessionID, runID, eventType, payload)
	return err
}

// All worker writes serialize with cancellation, including writes made by
// detached cleanup contexts. Only the owner may finish supplemental work.
func lockExecution(ctx context.Context, tx pgx.Tx, id string, post bool) error {
	run := currentRun(ctx)
	if run.SessionID != id || runLeaseOwner(ctx) == "" {
		return ErrConflict
	}
	var ok bool
	err := tx.QueryRow(ctx, `SELECT lease_owner=$2 AND lease_expires_at>clock_timestamp()
 FROM diagnosis_sessions WHERE id=$1 FOR UPDATE`, id, runLeaseOwner(ctx)).Scan(&ok)
	if err != nil {
		return mapStoreError(err)
	}
	if !ok {
		return ErrConflict
	}
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM diagnosis_runs WHERE id=$1 AND session_id=$2 AND attempt=$3 AND
 (status='running' OR ($4 AND status='succeeded')))`, run.ID, id, run.Attempt, post).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrConflict
	}
	return nil
}

func (s *store) executionTx(ctx context.Context, id string, post bool) (pgx.Tx, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if err = lockExecution(ctx, tx, id, post); err != nil {
		_ = tx.Rollback(context.WithoutCancel(ctx))
		return nil, err
	}
	return tx, nil
}

type Completion struct {
	TargetStates    []engine.TargetExecutionState
	Status          Status
	Code, Message   string
	Answer          string
	Report          *Report
	SkipCausalChain bool
	Events          []CreateEventInput
	recoverPartial  bool
}

func (c Completion) terminalEvent() CreateEventInput {
	if c.Report != nil {
		return CreateEventInput{Type: "report.ready", Payload: map[string]any{"report_id": c.Report.ID, "evidence_ids": c.Report.EvidenceIDs, "status": c.Report.Status, "chain_pending": !c.SkipCausalChain}}
	}
	return CreateEventInput{Type: "diagnosis." + string(c.Status), Payload: map[string]any{"code": c.Code, "message": c.Message, "answer_unverified": c.Code == "evidence_access" || c.Code == "forbidden"}}
}

func insertEvent(ctx context.Context, tx pgx.Tx, id, runID string, input CreateEventInput) (Event, error) {
	if input.Payload == nil {
		input.Payload = map[string]any{}
	}
	payload, err := json.Marshal(input.Payload)
	if err != nil {
		return Event{}, err
	}
	var item Event
	err = tx.QueryRow(ctx, `INSERT INTO diagnosis_events(session_id,run_id,event_type,payload)
 VALUES($1,nullif($2,''),$3,$4::jsonb || jsonb_strip_nulls(jsonb_build_object('run_id',nullif($2,''),'attempt',nullif($5::int,0))))
 RETURNING id,session_id,event_type,payload,created_at`, id, runID, input.Type, payload, currentRun(ctx).Attempt).
		Scan(&item.ID, &item.SessionID, &item.Type, &item.Payload, &item.CreatedAt)
	return item, mapStoreError(err)
}

// The session lock fences late deltas. A tool decision can classify a whole
// iteration as process-only after its first deltas have already been written.
func recoverAnswer(ctx context.Context, tx pgx.Tx, r Run) (string, error) {
	var answer string
	err := tx.QueryRow(ctx, `WITH paragraphs AS (
 SELECT min(id) first_id, string_agg(payload->>'text','' ORDER BY id)
   FILTER (WHERE event_type='assistant.delta') body
 FROM diagnosis_events
 WHERE session_id=$1 AND run_id=$2 AND payload->>'attempt'=$3::int::text
   AND event_type IN ('assistant.delta','assistant.progress')
 GROUP BY payload->>'iteration'
 HAVING count(*) FILTER (WHERE event_type='assistant.progress' AND payload->>'kind'='tool_decision'
   AND payload->'in_answer' IS DISTINCT FROM 'true'::jsonb)=0
 )
 SELECT coalesce(string_agg(body,E'\n\n' ORDER BY first_id),'') FROM paragraphs
 WHERE body ~ '[^[:space:]]'`, r.SessionID, r.ID, r.Attempt).Scan(&answer)
	if err != nil {
		return "", err
	}
	return safeText(engine.SafeDisplayText(answer), 0), nil
}

func (c Completion) saveAnswer(ctx context.Context, tx pgx.Tx, r Run) (string, error) {
	if c.recoverPartial && r.Attempt > 0 && strings.TrimSpace(c.Answer) == "" {
		answer, err := recoverAnswer(ctx, tx, r)
		if err != nil {
			return "", err
		}
		c.Answer = answer
		if answer != "" {
			_, err = insertEvent(ctx, tx, r.SessionID, r.ID, CreateEventInput{Type: "assistant.partial", Payload: map[string]any{"text": answer}})
			if err != nil {
				return "", err
			}
		}
	}
	if strings.TrimSpace(c.Answer) == "" {
		return "", nil
	}
	var answerID string
	err := tx.QueryRow(ctx, `INSERT INTO diagnosis_messages(session_id,role,content,metadata) VALUES($1,'assistant',$2,jsonb_build_object('partial',$3::boolean)) RETURNING id`, r.SessionID, c.Answer, c.Status != StatusSucceeded).Scan(&answerID)
	return answerID, err
}

func interruptTurn(ctx context.Context, tx pgx.Tx, r Run) error {
	c := Completion{Status: StatusCancelled, recoverPartial: true}
	answerID, err := c.saveAnswer(ctx, tx, r)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `WITH collected AS (
 SELECT target_resource_id, jsonb_agg(id ORDER BY created_at,id) ids, count(*) calls,
 bool_or(NOT partial AND summary->>'status'='succeeded') observed,
 bool_or(summary->>'status'='failed') failed
 FROM diagnosis_evidence WHERE run_id=$1 AND attempt=$3 AND target_resource_id IS NOT NULL
 AND coalesce(summary->>'knowledge_base_id','')='' GROUP BY target_resource_id
 )
 UPDATE diagnosis_runs SET status='cancelled',completed_at=now(),
 target_states=coalesce((SELECT jsonb_agg(
 CASE WHEN state->>'status' IN ('observed','failed','forbidden') THEN state
 WHEN c.ids IS NULL THEN state || '{"status":"cancelled"}'
 ELSE coalesce(state,jsonb_build_object('resource_id',c.target_resource_id)) || jsonb_build_object('status',CASE WHEN c.observed THEN 'observed' WHEN c.failed THEN 'failed' ELSE 'cancelled' END,
 'tool_calls',c.calls,'evidence_ids',c.ids) END ORDER BY pos NULLS LAST,c.target_resource_id)
 FROM jsonb_array_elements(target_states) WITH ORDINALITY x(state,pos)
 FULL JOIN collected c ON c.target_resource_id=state->>'resource_id'),'[]'),
 answer_message_id=nullif($2,'') WHERE id=$1`, r.ID, answerID, r.Attempt)
	return err
}

func (s *store) Finish(ctx context.Context, id string, c Completion) error {
	if !terminalDiagnosisStatus(c.Status) || (c.Status == StatusSucceeded) != (c.Report != nil) || (c.Report != nil && c.Answer == "") {
		return ErrConflict
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	r := currentRun(ctx)
	external := runLeaseOwner(ctx) == ""
	if external {
		if c.Status != StatusCancelled || c.Answer != "" || len(c.Events) > 0 {
			return ErrConflict
		}
		if err = tx.QueryRow(ctx, `SELECT id FROM diagnosis_sessions WHERE id=$1 AND status IN ('queued','planning','collecting','analyzing') FOR UPDATE`, id).Scan(&r.SessionID); err != nil {
			return mapStoreError(err)
		}
		var active bool
		if err = tx.QueryRow(ctx, `SELECT id,attempt,status='running' FROM diagnosis_runs WHERE session_id=$1 AND status IN ('running','queued') ORDER BY sequence LIMIT 1 FOR UPDATE`, id).Scan(&r.ID, &r.Attempt, &active); err != nil {
			return mapStoreError(err)
		}
		tag, err := tx.Exec(ctx, `UPDATE diagnosis_sessions SET
		 lease_owner=CASE WHEN $2 THEN lease_owner ELSE '' END,
		 lease_expires_at=CASE WHEN $2 THEN lease_expires_at ELSE NULL END,
		 updated_at=now() WHERE id=$1 AND status IN ('queued','planning','collecting','analyzing')`, id, active)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrConflict
		}
		ctx = context.WithValue(ctx, claimedRunKey{}, r)
		if err = interruptTurn(ctx, tx, r); err != nil {
			return err
		}
	} else {
		if err = lockExecution(ctx, tx, id, false); err != nil {
			return err
		}
		answerID, err := c.saveAnswer(ctx, tx, r)
		if err != nil {
			return err
		}
		if report := c.Report; report != nil {
			report.RunID = r.ID
			err = tx.QueryRow(ctx, `INSERT INTO diagnosis_reports(session_id,run_id,status,conclusion,recommendations,evidence_ids)
   SELECT $1,$2,$3,$4,$5,$6::text[] WHERE (SELECT count(*) FROM diagnosis_evidence WHERE session_id=$1 AND run_id=$2 AND attempt=$7 AND id=ANY($6))=cardinality($6)
   RETURNING id,created_at`, id, r.ID, report.Status, report.Conclusion, report.Recommendations, report.EvidenceIDs, r.Attempt).Scan(&report.ID, &report.CreatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return invalid("all referenced evidence must belong to the current diagnosis run")
			}
			if err != nil {
				return err
			}
		}
		if len(c.TargetStates) == 0 {
			status := "not_checked"
			if c.Status == StatusCancelled {
				status = "cancelled"
			}
			c.TargetStates = make([]engine.TargetExecutionState, len(r.TargetIDs))
			for i, target := range r.TargetIDs {
				c.TargetStates[i] = engine.TargetExecutionState{ResourceID: target, Status: status}
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE diagnosis_runs SET status=$2,completed_at=now(),answer_message_id=nullif($3,''),
 target_states=$4,causal_chain_status=CASE WHEN $5 THEN 'queued' ELSE 'not_started' END WHERE id=$1`,
			r.ID, c.Status, answerID, c.TargetStates, c.Report != nil && !c.SkipCausalChain); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `WITH next AS (SELECT $2<>'cancelled' AND EXISTS(SELECT 1 FROM diagnosis_runs WHERE session_id=$1 AND status='queued') pending)
 UPDATE diagnosis_sessions SET status=CASE WHEN pending THEN 'queued' ELSE $2 END,
 error_code=CASE WHEN pending THEN '' ELSE $3 END,error_message=CASE WHEN pending THEN '' ELSE $4 END,
 completed_at=CASE WHEN NOT pending THEN now() END,updated_at=now() FROM next WHERE id=$1`, id, c.Status, c.Code, c.Message)
	if err != nil {
		return err
	}
	for _, event := range append(c.Events, c.terminalEvent()) {
		if _, err = insertEvent(ctx, tx, id, r.ID, event); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
