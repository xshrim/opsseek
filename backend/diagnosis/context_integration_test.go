//go:build integration

package diagnosis

import (
	"context"
	"opsseek/backend/internal/testdb"
	"testing"
	"time"
)

func TestQueueAndExecutionContext(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	s := NewStore(pool)
	var scope string
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(pool.QueryRow(ctx, "SELECT scope_id FROM platforms LIMIT 1").Scan(&scope))
	_, err := pool.Exec(ctx, "INSERT INTO resources(id,scope_id,name,kind) VALUES('repo',$1,'opsseek','Repository'),('discovered',$1,'logs','Repository')", scope)
	check(err)
	_, err = pool.Exec(ctx, "INSERT INTO providers(id,scope_id,name,config) VALUES('channel',$1,'test','{}')", scope)
	check(err)
	x, err := s.Start(ctx, StartInput{ScopeID: scope, Question: "分析A服务超时", ScopeShared: true, TargetResourceIDs: []string{"repo"}, Collaboration: 2, ProviderID: "channel", ModelName: "first"})
	check(err)
	claim := func(key string) (Session, context.Context) {
		a, ok, e := s.ClaimRunLease(ctx, x.ID, key, time.Minute)
		check(e)
		if !ok {
			t.Fatal("not claimed")
		}
		return a, a.executionContext(ctx, key)
	}
	first, one := claim("one")
	ask := func(q string, guide bool) Message {
		m, e := s.AppendMessage(ctx, x.ID, AppendMessageInput{Role: "user", Content: q, Guide: guide})
		check(e)
		return m
	}
	ask("稍后查数据库", false)
	_, err = s.SetCollaboration(ctx, x.ID, 5)
	check(err)
	_, err = s.SetModel(ctx, x.ID, "channel", "second")
	check(err)
	_, err = s.ReplaceTargets(ctx, x.ID, []string{}, []string{}, []byte("{}"))
	check(err)
	_, err = pool.Exec(ctx, "UPDATE diagnosis_sessions SET lease_expires_at=now()-interval '1 second' WHERE id=$1", x.ID)
	check(err)
	retry, two := claim("two")
	if retry.activeRun.ID != first.activeRun.ID || retry.activeRun.Attempt != 2 || retry.ModelName != "first" || retry.Collaboration != 2 || len(retry.activeRun.TargetIDs) != 1 {
		t.Fatalf("retry changed context: %+v", retry)
	}
	if s.Finish(one, x.ID, successfulTurn("过期")) == nil {
		t.Fatal("stale owner saved a reply")
	}
	_, err = s.AppendEvent(two, x.ID, CreateEventInput{Type: "assistant.delta", Payload: map[string]any{"text": "已开始分析A。"}})
	check(err)
	_, err = s.SaveEvidence(two, x.ID, CreateEvidenceInput{RunID: retry.activeRun.ID, TargetResourceID: "repo", SourceResourceID: "repo", Capability: "repository_read", CollectedAt: time.Now(), Summary: []byte(`{"status":"succeeded"}`)})
	check(err)
	_, err = s.SaveEvidence(two, x.ID, CreateEvidenceInput{RunID: retry.activeRun.ID, TargetResourceID: "discovered", SourceResourceID: "discovered", Capability: "repository_read", CollectedAt: time.Now(), Summary: []byte(`{"status":"succeeded"}`)})
	check(err)
	guide := ask("先看它的日志", true)
	var observed string
	check(pool.QueryRow(ctx, "SELECT target_states->0->>'status' FROM diagnosis_runs WHERE id=$1", retry.activeRun.ID).Scan(&observed))
	if observed != "observed" {
		t.Fatalf("interruption lost evidence: %s", observed)
	}
	var dynamic bool
	check(pool.QueryRow(ctx, `SELECT target_states->1->>'resource_id'='discovered' AND target_states->1->>'status'='observed' AND jsonb_array_length(target_states->1->'evidence_ids')=1 FROM diagnosis_runs WHERE id=$1`, retry.activeRun.ID).Scan(&dynamic))
	if !dynamic {
		t.Fatal("interruption lost discovered resource")
	}
	check(s.ReleaseRunLease(ctx, x.ID, "two"))
	next, three := claim("three")
	if *next.activeRun.QuestionMessageID != guide.ID || next.ModelName != "second" || next.Collaboration != 5 || len(next.activeRun.TargetIDs) != 0 {
		t.Fatalf("wrong guided context: %+v", next)
	}
	msgs, err := s.Messages(three, x.ID, 0)
	check(err)
	if len(msgs) != 3 || msgs[0].Content != "分析A服务超时" || msgs[1].Content != "已开始分析A。" || !msgs[1].Partial || msgs[2].ID != guide.ID {
		t.Fatalf("wrong history: %+v", msgs)
	}
	ask("排队", false)
	check(s.Finish(ctx, x.ID, Completion{Status: StatusCancelled, Code: "cancelled"}))
	check(s.ReleaseRunLease(ctx, x.ID, "three"))
	ask("暂停中追加", false)
	snap, err := s.Snapshot(ctx, x.ID, 0)
	check(err)
	if len(snap.QueuedMessages) != 3 || snap.Session.Status != StatusCancelled || len(snap.Messages) != 3 {
		t.Fatalf("pause: %v %+v %+v", snap.Session.Status, snap.Messages, snap.QueuedMessages)
	}
	edited, err := s.(queuedMessageEditor).UpdateQueuedMessage(ctx, x.ID, snap.QueuedMessages[1].ID, AppendMessageInput{Content: "更新并立即执行", Guide: true, Links: []string{"https://example.org/test"}})
	check(err)
	resumed, resumeCtx := claim("resumed")
	if *resumed.activeRun.QuestionMessageID != edited.ID || edited.Content != "更新并立即执行" || len(edited.Links) != 1 || edited.Links[0] != "https://example.org/test" || edited.GuidanceFor == "" {
		t.Fatal("edited message did not become the head")
	}
	for _, queued := range snap.QueuedMessages {
		if queued.ID != edited.ID {
			check(s.(queuedMessageDeleter).DeleteQueuedMessage(ctx, x.ID, queued.ID))
		}
	}
	_, err = s.SaveEvidence(resumeCtx, x.ID, CreateEvidenceInput{RunID: resumed.activeRun.ID, TargetResourceID: "repo", SourceResourceID: "repo", Capability: "repository_read", CollectedAt: time.Now(), Summary: []byte(`{"status":"succeeded"}`), Content: []byte(`{"value":"ok"}`)})
	check(err)
	check(s.Finish(resumeCtx, x.ID, successfulTurn("已执行")))
	prior, err := s.RecentEvidence(ctx, x.ID, []string{"repo"}, "read")
	check(err)
	if len(prior) != 1 {
		t.Fatalf("missing prior evidence: %+v", prior)
	}
	prior, err = s.RecentEvidence(ctx, x.ID, nil, "read")
	check(err)
	if len(prior) != 0 {
		t.Fatal("removed resource still appears in history")
	}
	check(s.ReleaseRunLease(ctx, x.ID, "resumed"))
	_, err = s.SetModel(ctx, x.ID, "channel", "third")
	check(err)
	chain, ok, err := s.(CausalChainStore).ClaimCausalChain(ctx, resumed.activeRun.ID, "chain", time.Minute)
	check(err)
	if !ok || chain.Session.ModelName != "second" {
		t.Fatalf("chain model changed: %q", chain.Session.ModelName)
	}
	replacement, err := s.AppendMessage(ctx, x.ID, AppendMessageInput{Role: "user", Content: "改为分析B", ReplaceMessageID: msgs[0].ID})
	check(err)
	var pending int
	check(pool.QueryRow(ctx, "SELECT count(*) FROM diagnosis_runs WHERE session_id=$1 AND superseded AND (causal_chain_status IN ('queued','running') OR causal_chain_lease_until IS NOT NULL)", x.ID).Scan(&pending))
	if pending != 0 {
		t.Fatal("superseded tasks still dispatchable")
	}
	_, four := claim("four")
	msgs, err = s.Messages(four, x.ID, 20)
	check(err)
	if len(msgs) != 1 || msgs[0].ID != replacement.ID {
		t.Fatalf("superseded messages leaked: %+v", msgs)
	}
	snap, err = s.Snapshot(ctx, x.ID, 0)
	check(err)
	if len(snap.QueuedMessages) != 0 || len(snap.Runs) != 1 {
		t.Fatalf("unexpected runs: %+v", snap.Runs)
	}
	check(s.Finish(four, x.ID, Completion{Status: StatusFailed, Answer: "已确认B的状态", Code: "timeout"}))
	check(s.ReleaseRunLease(ctx, x.ID, "four"))
	ask("继续", false)
	_, five := claim("five")
	msgs, err = s.Messages(five, x.ID, 0)
	check(err)
	if len(msgs) != 3 || !msgs[1].Partial || msgs[1].Content != "已确认B的状态" || msgs[2].Content != "继续" {
		t.Fatalf("missing public partial: %+v", msgs)
	}
}
