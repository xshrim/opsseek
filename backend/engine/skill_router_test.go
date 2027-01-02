package engine

import "testing"

func TestRouteBuiltinSkillsLimitsPreloadAndRanksTopics(t *testing.T) {
	candidates := []SkillRoutingCandidate{
		{Summary: BuiltinSkillSummary{ID: "application", ApplicableObjects: "Application", Tags: "诊断"}, Score: 100},
		{Summary: BuiltinSkillSummary{ID: "repository", ApplicableObjects: "Repository", Tags: "诊断,代码"}, Score: 100},
		{Summary: BuiltinSkillSummary{ID: "database", ApplicableObjects: "PostgreSQL", Tags: "诊断,数据库"}, Score: 100},
		{Summary: BuiltinSkillSummary{ID: "logs", ApplicableObjects: "Loki", Tags: "诊断,日志"}, Score: 100},
		{Summary: BuiltinSkillSummary{ID: "metrics", ApplicableObjects: "Prometheus", Tags: "诊断,指标"}, Score: 100},
	}
	items := RouteBuiltinSkills("结合源码和数据库连接分析", 5, candidates, nil)
	preloaded := 0
	for _, item := range items {
		if item.Preload {
			preloaded++
		}
	}
	if preloaded > DefaultSkillPreloadLimit || preloaded < 2 {
		t.Fatalf("preloaded=%d items=%+v", preloaded, items)
	}
	seen := map[string]bool{}
	for _, item := range items {
		seen[item.ID] = item.Preload
	}
	if !seen["repository"] || !seen["database"] {
		t.Fatalf("relevant skills should preload: %+v", items)
	}
}

func TestRouteBuiltinSkillsCarriesOnlyRelevantPreviousSkill(t *testing.T) {
	items := RouteBuiltinSkills("继续分析源码实现", 2, []SkillRoutingCandidate{
		{Summary: BuiltinSkillSummary{ID: "repository", VersionID: "v1", ApplicableObjects: "Repository", Tags: "诊断,代码"}, Score: 100},
		{Summary: BuiltinSkillSummary{ID: "database", VersionID: "v1", ApplicableObjects: "PostgreSQL", Tags: "诊断,数据库"}, Score: 100},
	}, []SkillActivationReference{{ID: "repository", VersionID: "v1"}, {ID: "database", VersionID: "v1"}})
	if !items[0].Carryover || !items[0].Preload {
		t.Fatalf("repository carryover=%+v", items[0])
	}
	if items[1].Carryover && items[1].Preload {
		t.Fatalf("unrelated database should not preload: %+v", items[1])
	}
}

func TestRecommendBuiltinSkillsUsesNewSignalsWithoutLoading(t *testing.T) {
	items := RecommendBuiltinSkills("分析应用", []string{"repository_search", "src/engine/runtime.go"}, []SkillRoutingCandidate{
		{Summary: BuiltinSkillSummary{ID: "repository", VersionID: "v1", ApplicableObjects: "Repository", Tags: "诊断,代码"}, Score: 100, Reason: "已授权技能候选"},
		{Summary: BuiltinSkillSummary{ID: "database", VersionID: "v1", ApplicableObjects: "PostgreSQL", Tags: "诊断,数据库"}, Score: 100, Reason: "已授权技能候选"},
	}, map[string]bool{})
	if len(items) != 1 || items[0].ID != "repository" {
		t.Fatalf("recommendations=%+v", items)
	}
	if items[0].Reason == "" {
		t.Fatal("recommendation reason is required")
	}
}
