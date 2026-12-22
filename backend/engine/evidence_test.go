package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestEvidenceReportDistinguishesAcquisitionStates(t *testing.T) {
	request := Request{RequireEvidence: true}
	result := Result{Evidence: []EvidenceReference{
		{ID: "observation", Status: StatusSucceeded},
		{ID: "partial", Status: StatusSucceeded, Partial: true},
		{ID: "timeout", Status: StatusFailed, ErrorCode: "timeout"},
	}, Output: `{"facts":[{"statement":"observable finding","evidence_ids":["observation"]}],"inferences":[],"unchecked":[{"statement":"query timed out","evidence_ids":["timeout"]}],"suggestions":[]}`}
	ids, err := validateEvidenceOutput(t.Context(), request, &result)
	if err != nil || len(ids) != 2 {
		t.Fatalf("verify report: %v %v", ids, err)
	}
	output := result.Output
	for _, invalid := range []string{"forged", "partial", "timeout"} {
		result.Output = strings.Replace(output, "observation", invalid, 1)
		if _, err := validateEvidenceOutput(t.Context(), request, &result); err == nil {
			t.Fatalf("accepted %q as support for a fact", invalid)
		}
	}
}

func TestMarkdownEvidenceReportRequiresLimitations(t *testing.T) {
	request := Request{RequireEvidence: true}
	result := Result{Evidence: []EvidenceReference{{ID: "ok", Status: StatusSucceeded}, {ID: "timeout", Status: StatusFailed}}}
	report := "## 事实\n- 数据库连接正常 [evidence:ok]\n## 推断\n无\n## 待核实项\n%s\n## 建议\n无"
	result.Output = fmt.Sprintf(report, "个别采样窗口超时 [evidence:timeout]")
	if _, err := validateEvidenceOutput(t.Context(), request, &result); err != nil {
		t.Fatal(err)
	}
	result.Output = fmt.Sprintf(report, "无")
	if _, err := validateEvidenceOutput(t.Context(), request, &result); err == nil {
		t.Fatal("accepted a report that omitted incomplete observations")
	}
}

func TestMarkdownEvidenceReportAllowsFlexibleStructureAndKnowledgeMarkers(t *testing.T) {
	request := Request{RequireEvidence: true}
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

func TestInteractiveDiagnosisPreservesInlineCitationsAndUncitedText(t *testing.T) {
	output := "### 连接检查\n\n- 服务可达，\n  延迟正常 [evidence:ok]\n- 推断为流量突增\n\n| 服务 | 状态 |\n| --- | --- |\n| 缓存 | 正常 [evidence:ok] |\n| 队列 | 积压 |\n\n---\n\n### 建议\n- 核对日志\n\n```text\n[evidence:example]\n```"
	output = "响应耗时 **20 ms**[evidence:ok]，低于上周平均值。\n\n" + output
	runtime := New(fakeRunner{run: func(_ context.Context, req Request) (Result, error) {
		if !strings.Contains(req.Instruction, diagnosisSourceGuidance) || strings.Contains(req.Instruction, evidenceOutputContract) {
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
		Purpose: PurposeDiagnosis, Profile: ProfileInteractive, RequireEvidence: true,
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

func TestMissingCitationDoesNotBypassValidation(t *testing.T) {
	request := Request{RequireEvidence: true, Purpose: PurposeDiagnosis, Profile: ProfileInteractive}
	for _, marker := range []string{"[evidence:unknown]", "[evidence:bad id]", "[knowledge:ok]", "[evidence:failed]", "[evidence:ok] [evidence:]"} {
		result := Result{Output: "- 可能异常\n- 已确认 " + marker, Evidence: []EvidenceReference{{ID: "ok", Status: StatusSucceeded}, {ID: "failed", Status: StatusFailed}}}
		if _, err := validateEvidenceOutput(t.Context(), request, &result); err == nil {
			t.Fatalf("accepted invalid citation %s", marker)
		}
	}
	result := Result{Output: "没有引用的结论"}
	if _, err := validateEvidenceOutput(t.Context(), request, &result); err != nil || !result.EvidenceIncomplete || result.Output != "没有引用的结论" {
		t.Fatalf("uncited answer=%+v error=%v", result, err)
	}
	request.Purpose = PurposeInspection
	result = Result{Output: "没有引用的结论"}
	if _, err := validateEvidenceOutput(t.Context(), request, &result); err == nil {
		t.Fatal("accepted uncited inspection")
	}
}

func TestEvidenceAccessRechecksCitationsAsOneBatch(t *testing.T) {
	calls := 0
	var checked []EvidenceReference
	request := Request{
		RequireEvidence: true,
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
		Output: `{"facts":[{"statement":"第一项事实","evidence_ids":["one"]},{"statement":"第二项事实","evidence_ids":["two"]}],"inferences":[],"unchecked":[],"suggestions":[]}`,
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
