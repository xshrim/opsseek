package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCitationsDoNotRewriteWorkflowOrControlValues(t *testing.T) {
	for _, purpose := range []Purpose{PurposeWorkflow, PurposeGeneral, PurposeInspection} {
		raw := `{"id":"[evidence:literal]","facts":["ok[evidence:missing]"]}`
		r := Result{Output: raw}
		_, err := validateEvidenceOutput(t.Context(), Request{Purpose: purpose, OutputSchema: json.RawMessage("{}")}, &r)
		if purpose == PurposeInspection {
			raw = strings.Replace(raw, "[evidence:missing]", "", 1)
		}
		if err != nil || r.Output != raw {
			t.Fatalf("%s: %s %v", purpose, r.Output, err)
		}
	}
}

func TestInterruptedDiagnosisRechecksAccessBeforeKeepingText(t *testing.T) {
	for _, allowed := range []bool{true, false} {
		runtime := New(fakeRunner{run: func(context.Context, Request) (Result, error) {
			return Result{Status: StatusFailed, ErrorCode: "upstream", Output: "已检查数据库[evidence:bad]"}, context.DeadlineExceeded
		}})
		got, err := runtime.Execute(t.Context(), Request{ScopeID: "scope", Purpose: PurposeDiagnosis, Profile: ProfileInteractive, Stream: true, Task: "检查", EvidenceReferences: []EvidenceReference{{ID: "current", Status: StatusSucceeded}}, EvidenceAccess: func(context.Context, []EvidenceReference) map[string]bool { return map[string]bool{"current": allowed} }})
		if err == nil || allowed && got.Output != "已检查数据库" || !allowed && (got.Output != "" || got.ErrorCode != "evidence_access") {
			t.Fatalf("allowed=%v result=%+v err=%v", allowed, got, err)
		}
	}
}

func TestOptionalCitationsInStructuredOutput(t *testing.T) {
	req := Request{Purpose: PurposeInspection, OutputSchema: json.RawMessage(`{"type":"object"}`)}
	for _, tc := range []struct {
		input, want string
		count       int
	}{
		{`{"content":"状态正常","unchecked":[]}`, `{"content":"状态正常","unchecked":[]}`, 0},
		{`{"content":"状态正常[evidence:fake]","unchecked":["缓慢[evidence:ok]"]}`, `{"content":"状态正常","unchecked":["缓慢[evidence:ok]"]}`, 1},
		{`{"level":"critical","level":"normal","reason":"异常[knowledge:ok]"}`, `{"level":"critical","level":"normal","reason":"异常"}`, 0},
		{`{"facts":["正常[evidence:ok]","超时[evidence:failed]","部分[evidence:partial]"]}`, `{"facts":["正常[evidence:ok]","超时","部分"]}`, 1},
	} {
		result := Result{Output: tc.input, Evidence: []EvidenceReference{{ID: "ok", Status: StatusSucceeded}, {ID: "failed", Status: StatusFailed}, {ID: "partial", Status: StatusSucceeded, Partial: true}}}
		ids, err := validateEvidenceOutput(t.Context(), req, &result)
		if err != nil || len(ids) != tc.count || result.Output != tc.want {
			t.Fatalf("output=%s citations=%v err=%v", result.Output, ids, err)
		}
	}
}

func TestMarkdownEvidenceReportAllowsFlexibleStructureAndKnowledgeMarkers(t *testing.T) {
	request := Request{Purpose: PurposeDiagnosis, RequireEvidenceStorage: true}
	result := Result{
		Evidence: []EvidenceReference{
			{ID: "tool", Status: StatusSucceeded},
			{ID: "knowledge", KnowledgeBaseID: "kb-1", Status: StatusSucceeded},
		},
		Output: "# 当前结论\n\n| 项目 | 结果 |\n| --- | --- |\n| 数据库 | 正常 [evidence:tool] |\n\n参考手册 [knowledge:knowledge]",
	}
	ids, err := validateEvidenceOutput(t.Context(), request, &result)
	if err != nil {
		t.Fatalf("flexible Markdown report rejected: %v", err)
	}
	if len(ids) != 2 {
		t.Fatalf("citation IDs = %#v, want both tool and knowledge evidence", ids)
	}
}

func TestInspectionDoesNotRequestInlineCitations(t *testing.T) {
	runtime := New(fakeRunner{run: func(_ context.Context, req Request) (Result, error) {
		if strings.Contains(req.Instruction, citationGuidance) {
			t.Fatalf("unexpected inspection instruction: %s", req.Instruction)
		}
		return Result{Output: "正常"}, nil
	}})
	result, err := runtime.Execute(t.Context(), Request{
		ScopeID: "scope", Task: "检查连接", Purpose: PurposeInspection, Profile: ProfileInspection,
		RequireEvidenceStorage: true, EvidenceReferences: []EvidenceReference{{ID: "ok", Status: StatusSucceeded}},
	})
	if err != nil || result.Output != "正常" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestInteractiveDiagnosisPreservesInlineCitationsAndUncitedText(t *testing.T) {
	output := "### 连接检查\n\n- 服务可达，\n  延迟正常 [evidence:ok]\n- 推断为流量突增\n\n| 服务 | 状态 |\n| --- | --- |\n| 缓存 | 正常 [evidence:ok] |\n| 队列 | 积压 |\n\n---\n\n### 建议\n- 核对日志\n\n```text\n[evidence:example]\n```"
	output = "响应耗时 **20 ms**[evidence:ok]，低于上周平均值。\n\n" + output
	runtime := New(fakeRunner{run: func(_ context.Context, req Request) (Result, error) {
		if !strings.Contains(req.Instruction, citationGuidance) {
			t.Fatalf("unexpected diagnosis instruction: %s", req.Instruction)
		}
		if err := req.EventSink(Event{Type: "assistant.delta", Payload: map[string]any{"text": output}}); err != nil {
			return Result{}, err
		}
		return Result{Output: output}, nil
	}})
	var completed string
	result, err := runtime.Execute(t.Context(), Request{
		ExecutionID: "diagnosis-markdown", ScopeID: "scope", Task: "检查连接", Stream: true,
		Purpose: PurposeDiagnosis, Profile: ProfileInteractive, RequireEvidenceStorage: true,
		EvidenceReferences: []EvidenceReference{{ID: "ok", Status: StatusSucceeded}},
		EventSink: func(event Event) error {
			if event.Type == "assistant.completed" {
				completed, _ = event.Payload["text"].(string)
			}
			return nil
		},
	})
	if err != nil || result.Status != StatusSucceeded || result.EvidenceIncomplete || completed != result.Output ||
		len(result.CitedEvidenceIDs) != 1 || result.CitedEvidenceIDs[0] != "ok" {
		t.Fatalf("result=%+v completed=%q err=%v", result, completed, err)
	}
	if result.Output != output {
		t.Fatalf("got %q want %q", result.Output, output)
	}
}

func TestConversationDropsInvalidCitationsAndKeepsText(t *testing.T) {
	request := Request{RequireEvidenceStorage: true, Purpose: PurposeDiagnosis, Profile: ProfileInteractive}
	for _, marker := range []string{"[evidence:unknown]", "[evidence:bad id]", "[knowledge:ok]", "[evidence:failed]", "[evidence:ok] [evidence:]"} {
		result := Result{Output: "- 可能异常\n- 已确认 " + marker, Evidence: []EvidenceReference{{ID: "ok", Status: StatusSucceeded}, {ID: "failed", Status: StatusFailed}}}
		ids, err := validateEvidenceOutput(t.Context(), request, &result)
		if err != nil || !result.EvidenceIncomplete || strings.Contains(result.Output, marker) || !strings.Contains(result.Output, "已确认") || (len(ids) > 0 && (len(ids) != 1 || ids[0] != "ok")) {
			t.Fatalf("could not clean invalid citation %s: %+v %v %v", marker, result, ids, err)
		}
	}
	result := Result{Output: "没有引用的结论"}
	if _, err := validateEvidenceOutput(t.Context(), request, &result); err != nil || result.EvidenceIncomplete || result.Output != "没有引用的结论" {
		t.Fatalf("uncited answer=%+v error=%v", result, err)
	}
	request.Purpose = PurposeInspection
	result = Result{Output: "没有引用的结论"}
	if _, err := validateEvidenceOutput(t.Context(), request, &result); err != nil || result.Output != "没有引用的结论" {
		t.Fatal("rejected uncited inspection")
	}
}

func TestConversationFollowUpRetainsOnlyCurrentSources(t *testing.T) {
	const answer = "沿用上次的说明[evidence:old]，实测 20ms[evidence:now]。示例 `[evidence:old]`"
	runtime := New(fakeRunner{run: func(context.Context, Request) (Result, error) {
		return Result{Output: answer}, nil
	}})
	var completed string
	result, err := runtime.Execute(t.Context(), Request{
		ExecutionID: "followup", ScopeID: "scope", Purpose: PurposeDiagnosis, Profile: ProfileInteractive, Task: "继续解释", Stream: true,
		EvidenceSink:       func(context.Context, ToolObservation) (string, error) { return "now", nil },
		EvidenceReferences: []EvidenceReference{{ID: "now", Status: StatusSucceeded}},
		EventSink: func(event Event) error {
			if event.Type == "assistant.completed" {
				completed, _ = event.Payload["text"].(string)
			}
			return nil
		},
	})
	if err != nil || result.Status != StatusSucceeded || result.Output != strings.Replace(answer, "[evidence:old]", "", 1) || completed != result.Output || len(result.CitedEvidenceIDs) != 1 || result.CitedEvidenceIDs[0] != "now" {
		t.Fatalf("result=%+v completed=%q err=%v", result, completed, err)
	}
}

func TestEvidenceAccessRechecksUncitedObservationsAsOneBatch(t *testing.T) {
	calls := 0
	var checked []EvidenceReference
	request := Request{
		RequireEvidenceStorage: true,
		EvidenceAccess: func(_ context.Context, references []EvidenceReference) map[string]bool {
			calls++
			checked = append(checked, references...)
			return map[string]bool{"one": true, "two": true}
		},
	}
	result := Result{
		Evidence: []EvidenceReference{
			{ID: "one", ResourceID: "resource-1", Status: StatusSucceeded},
			{ID: "two", ResourceID: "resource-1", Status: StatusSucceeded},
		},
		Output: "无引用的报告",
	}
	if _, err := validateEvidenceOutput(context.Background(), request, &result); err != nil {
		t.Fatalf("validateEvidenceOutput() error = %v", err)
	}
	if calls != 1 || len(checked) != 2 {
		t.Fatalf("access calls=%d checked=%d, want one batch with both citations", calls, len(checked))
	}

	request.EvidenceAccess = func(context.Context, []EvidenceReference) map[string]bool {
		return map[string]bool{"one": true}
	}
	if _, err := validateEvidenceOutput(context.Background(), request, &result); err == nil {
		t.Fatal("accepted a citation omitted from the batch authorization result")
	}
}
