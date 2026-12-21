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
	ids, err := validateEvidenceOutput(t.Context(), request, result)
	if err != nil || len(ids) != 2 {
		t.Fatalf("verify report: %v %v", ids, err)
	}
	output := result.Output
	for _, invalid := range []string{"forged", "partial", "timeout"} {
		result.Output = strings.Replace(output, "observation", invalid, 1)
		if _, err := validateEvidenceOutput(t.Context(), request, result); err == nil {
			t.Fatalf("accepted %q as support for a fact", invalid)
		}
	}
}

func TestMarkdownEvidenceReportRequiresLimitations(t *testing.T) {
	request := Request{RequireEvidence: true}
	result := Result{Evidence: []EvidenceReference{{ID: "ok", Status: StatusSucceeded}, {ID: "timeout", Status: StatusFailed}}}
	report := "## 事实\n- 数据库连接正常 [evidence:ok]\n## 推断\n无\n## 待核实项\n%s\n## 建议\n无"
	result.Output = fmt.Sprintf(report, "个别采样窗口超时 [evidence:timeout]")
	if _, err := validateEvidenceOutput(t.Context(), request, result); err != nil {
		t.Fatal(err)
	}
	result.Output = fmt.Sprintf(report, "无")
	if _, err := validateEvidenceOutput(t.Context(), request, result); err == nil {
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
	ids, err := validateEvidenceOutput(t.Context(), request, result)
	if err != nil {
		t.Fatalf("flexible Markdown report rejected: %v", err)
	}
	if len(ids) != 2 {
		t.Fatalf("citation IDs = %#v, want both tool and knowledge evidence", ids)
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
	if _, err := validateEvidenceOutput(context.Background(), request, result); err != nil {
		t.Fatalf("validateEvidenceOutput() error = %v", err)
	}
	if calls != 1 || len(checked) != 2 {
		t.Fatalf("access calls=%d checked=%d, want one batch with both citations", calls, len(checked))
	}

	request.EvidenceAccess = func(context.Context, []EvidenceReference) map[string]bool {
		return map[string]bool{"one": true}
	}
	if _, err := validateEvidenceOutput(context.Background(), request, result); err == nil {
		t.Fatal("accepted a citation omitted from the batch authorization result")
	}
}
