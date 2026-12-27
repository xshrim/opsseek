package diagnosis

import (
	"context"
	"strings"
	"time"
)

type sessionForker interface {
	forkPoint(context.Context, string, string) (Run, []byte, error)
	fork(context.Context, Session, Run) (Session, error)
}

func (s *Service) Fork(ctx context.Context, sessionID, answerID string) (Session, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	source, err := s.store.Get(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return Session{}, err
	}
	if err = ensureSessionOwner(ctx, source); err != nil {
		return Session{}, err
	}
	store, ok := s.store.(sessionForker)
	if !ok {
		return Session{}, ErrConflict
	}
	point, config, err := store.forkPoint(ctx, source.ID, strings.TrimSpace(answerID))
	if err != nil {
		return Session{}, err
	}
	if err = source.applyExecutionConfig(config); err != nil {
		return Session{}, err
	}
	if err = s.checkExecutionSelection(ctx, source, point.TargetIDs); err != nil {
		return Session{}, err
	}
	return store.fork(ctx, source, point)
}

// The selected turn's immutable execution config precedes any later edits to
// the session settings. Recheck the turn in the transaction before copying.
func (s *store) forkPoint(ctx context.Context, sessionID, answerID string) (Run, []byte, error) {
	var r Run
	var config []byte
	err := s.pool.QueryRow(ctx, `SELECT id,sequence,target_ids,execution_config,collaboration
 FROM diagnosis_runs WHERE session_id=$1 AND answer_message_id=$2 AND status='succeeded' AND NOT superseded`, sessionID, answerID).Scan(&r.ID, &r.Sequence, &r.TargetIDs, &config, &r.Collaboration)
	return r, config, mapStoreError(err)
}

func (s *store) fork(ctx context.Context, source Session, point Run) (Session, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ"); err != nil {
		return Session{}, err
	}
	branch, err := scanSession(tx.QueryRow(ctx, `INSERT INTO diagnosis_sessions
 (scope_id,actor_user_id,provider_id,model_name,application_ids,application_context,collaboration,status,title,completed_at)
 SELECT scope_id,actor_user_id,NULLIF($4,''),NULLIF($5,''),$6,$7,$8,'succeeded',left('分叉 · '||title,200),now()
 FROM diagnosis_sessions WHERE id=$1 AND actor_user_id=$2 AND EXISTS (
 SELECT 1 FROM diagnosis_runs WHERE session_id=$1 AND id=$3 AND status='succeeded' AND NOT superseded)
 RETURNING `+sessionFields, source.ID, diagnosisActorID(ctx), point.ID, source.ProviderID, source.ModelName, source.ApplicationIDs, source.ApplicationContext, point.Collaboration))
	if err != nil {
		return Session{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO diagnosis_targets(session_id,resource_id) SELECT $1,unnest($2::text[])`, branch.ID, point.TargetIDs); err != nil {
		return Session{}, mapStoreError(err)
	}

	// Allocate independent IDs for the entire visible prefix, including history
	// outside the UI page. No source lease, pending work or queue is inherited.
	if _, err = tx.Exec(ctx, `CREATE TEMP TABLE fork_turns ON COMMIT DROP AS
 SELECT * FROM diagnosis_runs WHERE session_id=$1 AND sequence<=$2 AND NOT superseded
 AND status IN ('succeeded','failed','cancelled')`, source.ID, point.Sequence); err != nil {
		return Session{}, mapStoreError(err)
	}
	if _, err = tx.Exec(ctx, `CREATE TEMP TABLE fork_ids (old_id text PRIMARY KEY,new_id text DEFAULT gen_random_uuid()::text) ON COMMIT DROP;
 INSERT INTO fork_ids(old_id)
 SELECT id FROM fork_turns
 UNION ALL SELECT question_message_id FROM fork_turns WHERE question_message_id IS NOT NULL
 UNION ALL SELECT answer_message_id FROM fork_turns WHERE answer_message_id IS NOT NULL
 UNION ALL SELECT e.id FROM diagnosis_evidence e JOIN fork_turns r ON r.id=e.run_id AND r.attempt=e.attempt
 UNION ALL SELECT p.id FROM diagnosis_reports p JOIN fork_turns r ON r.id=p.run_id;
 CREATE TEMP TABLE fork_events ON COMMIT DROP AS
 SELECT e.id AS old_id,nextval(pg_get_serial_sequence('diagnosis_events','id')) AS new_id
 FROM diagnosis_events e JOIN fork_turns r ON r.id=e.run_id
 WHERE e.payload->>'attempt' IS NULL OR e.payload->>'attempt'=r.attempt::text ORDER BY e.id;
 CREATE UNIQUE INDEX ON fork_events(old_id);
 INSERT INTO fork_ids(old_id,new_id) SELECT 'event-'||old_id,'event-'||new_id FROM fork_events;
 CREATE FUNCTION pg_temp.fork_citations(body text) RETURNS text LANGUAGE plpgsql STABLE STRICT AS $body$
 DECLARE ref record;
 BEGIN
   FOR ref IN SELECT DISTINCT m[1] AS kind,old_id,new_id
     FROM regexp_matches(body,'\[(evidence|knowledge):([a-z0-9_-]+)\]','g') m
     JOIN pg_temp.fork_ids ON old_id=m[2] LOOP
     body:=replace(body,'['||ref.kind||':'||ref.old_id||']','['||ref.kind||':'||ref.new_id||']');
   END LOOP;
   RETURN body;
 END $body$;
 CREATE FUNCTION pg_temp.fork_refs(doc jsonb,field text DEFAULT '') RETURNS jsonb LANGUAGE plpgsql STABLE STRICT AS $body$
 BEGIN
   IF field IN ('arguments','output','raw','input','content') THEN RETURN doc; END IF;
   CASE jsonb_typeof(doc)
     WHEN 'object' THEN
       RETURN coalesce((SELECT jsonb_object_agg(key,pg_temp.fork_refs(value,key)) FROM jsonb_each(doc)),'{}');
     WHEN 'array' THEN
       RETURN coalesce((SELECT jsonb_agg(pg_temp.fork_refs(value,field) ORDER BY ord) FROM jsonb_array_elements(doc) WITH ORDINALITY a(value,ord)),'[]');
     WHEN 'string' THEN
       IF field IN ('run_id','message_id','message_ids','report_id','evidence_id','evidence_ids','observation_ids','cited_evidence_ids') THEN
         RETURN coalesce((SELECT to_jsonb(new_id) FROM pg_temp.fork_ids WHERE old_id=doc#>>'{}'),doc);
       ELSIF field IN ('text','summary','statement','conclusion','recommendations') THEN
         RETURN to_jsonb(pg_temp.fork_citations(doc#>>'{}'));
       END IF;
     ELSE NULL;
   END CASE;
   RETURN doc;
 END $body$;`); err != nil {
		return Session{}, mapStoreError(err)
	}

	for _, query := range []string{
		`INSERT INTO diagnosis_messages(id,session_id,role,content,metadata,created_at)
 SELECT f.new_id,$1,m.role,CASE WHEN m.role='assistant' THEN pg_temp.fork_citations(m.content) ELSE m.content END,
 CASE WHEN m.metadata ? 'guidance_for' THEN (m.metadata-'guidance_for') ||
 coalesce((SELECT jsonb_build_object('guidance_for',new_id) FROM fork_ids WHERE old_id=m.metadata->>'guidance_for'),'{}')
 ELSE m.metadata END,m.created_at FROM diagnosis_messages m JOIN fork_ids f ON f.old_id=m.id`,
		`INSERT INTO diagnosis_runs(id,session_id,sequence,question_message_id,answer_message_id,status,started_at,completed_at,collaboration,target_states,target_ids,attempt,execution_config,causal_chain_status)
 SELECT f.new_id,$1,r.sequence,q.new_id,a.new_id,r.status,r.started_at,r.completed_at,r.collaboration,pg_temp.fork_refs(r.target_states),r.target_ids,r.attempt,r.execution_config,
 CASE WHEN r.causal_chain_status IN ('queued','running') THEN 'not_started' ELSE r.causal_chain_status END
 FROM fork_turns r JOIN fork_ids f ON f.old_id=r.id LEFT JOIN fork_ids q ON q.old_id=r.question_message_id LEFT JOIN fork_ids a ON a.old_id=r.answer_message_id`,
		`INSERT INTO diagnosis_evidence(id,session_id,run_id,attempt,target_resource_id,source_resource_id,capability,collected_at,window_start,window_end,content_hash,summary,content,partial,untrusted,created_at)
 SELECT f.new_id,$1,r.new_id,e.attempt,e.target_resource_id,e.source_resource_id,e.capability,e.collected_at,e.window_start,e.window_end,e.content_hash,e.summary,e.content,e.partial,e.untrusted,e.created_at
 FROM diagnosis_evidence e JOIN fork_ids f ON f.old_id=e.id JOIN fork_ids r ON r.old_id=e.run_id`,
		`INSERT INTO diagnosis_reports(id,session_id,run_id,status,conclusion,recommendations,evidence_ids,created_at)
 SELECT f.new_id,$1,r.new_id,p.status,pg_temp.fork_citations(p.conclusion),pg_temp.fork_refs(p.recommendations,'recommendations'),
 ARRAY(SELECT new_id FROM unnest(p.evidence_ids) WITH ORDINALITY refs(id,pos) JOIN fork_ids ON old_id=refs.id ORDER BY pos),p.created_at
 FROM diagnosis_reports p JOIN fork_ids f ON f.old_id=p.id JOIN fork_ids r ON r.old_id=p.run_id`,
		`INSERT INTO diagnosis_causal_chains(session_id,run_id,status,summary,nodes,links,created_at)
 SELECT $1,r.new_id,c.status,pg_temp.fork_citations(c.summary),pg_temp.fork_refs(c.nodes),pg_temp.fork_refs(c.links),c.created_at
 FROM diagnosis_causal_chains c JOIN fork_ids r ON r.old_id=c.run_id`,
		`INSERT INTO diagnosis_events(id,session_id,run_id,event_type,payload,created_at) OVERRIDING SYSTEM VALUE
 SELECT seq.new_id,$1,f.new_id,e.event_type,pg_temp.fork_refs(e.payload-'chain_pending') || jsonb_build_object('run_id',f.new_id),e.created_at
 FROM diagnosis_events e JOIN fork_events seq ON seq.old_id=e.id JOIN fork_ids f ON f.old_id=e.run_id`,
	} {
		if _, err = tx.Exec(ctx, query, branch.ID); err != nil {
			return Session{}, mapStoreError(err)
		}
	}
	if _, err = tx.Exec(ctx, "DROP FUNCTION pg_temp.fork_refs(jsonb,text),pg_temp.fork_citations(text)"); err != nil {
		return Session{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Session{}, mapStoreError(err)
	}
	return branch, nil
}
