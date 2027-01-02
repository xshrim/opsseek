package engine

import "strings"

const DefaultSkillPreloadLimit = 4

// SkillRoutingCandidate is an already-authorized skill candidate. Authorization
// and object matching happen outside Engine. Engine only decides relevance and
// how many skill bodies should enter the prompt.
type SkillRoutingCandidate struct {
	Summary BuiltinSkillSummary
	Score   int
	Reason  string
}

// RouteBuiltinSkills ranks candidates using the question, skill metadata and
// conversation carryover. It deliberately has no resource or storage access,
// which keeps the routing policy shared by diagnosis and inspection.
func RouteBuiltinSkills(question string, objectCount int, candidates []SkillRoutingCandidate, previous []SkillActivationReference) []AutomaticSkill {
	type ranked struct {
		skill AutomaticSkill
		score int
	}
	rankedItems := make([]ranked, 0, len(candidates))
	for _, candidate := range candidates {
		item := candidate.Summary
		topicScore, topicMatched := skillTopicMatch(item, question)
		score := candidate.Score + topicScore
		reason := candidate.Reason
		if topicMatched {
			if reason != "" {
				reason += "；"
			}
			reason += "问题主题匹配"
		}
		preload := item.SkillID != "" || objectCount == 1 || strings.EqualFold(item.ApplicableObjects, "application") || topicMatched
		carryover := previousSkill(item, previous)
		if carryover {
			preload = questionNeedsSkill(item, question, topicMatched)
		}
		for _, tag := range splitValues(item.Tags) {
			if isGenericSkillTag(tag) {
				continue
			}
			if strings.Contains(strings.ToLower(question), strings.ToLower(tag)) {
				preload = true
				score += 20
			}
		}
		rankedItems = append(rankedItems, ranked{skill: AutomaticSkill{
			SkillID: item.SkillID, ID: item.ID, VersionID: item.VersionID,
			Reason: reason, Preload: preload, Carryover: carryover,
		}, score: score})
	}
	// Stable insertion sort avoids importing a second policy dependency and
	// preserves catalog order for equal scores.
	for i := 1; i < len(rankedItems); i++ {
		current := rankedItems[i]
		j := i - 1
		for ; j >= 0 && rankedItems[j].score < current.score; j-- {
			rankedItems[j+1] = rankedItems[j]
		}
		rankedItems[j+1] = current
	}
	preloaded := 0
	result := make([]AutomaticSkill, 0, len(rankedItems))
	for _, item := range rankedItems {
		if item.skill.Preload {
			if preloaded >= DefaultSkillPreloadLimit {
				item.skill.Preload = false
			} else {
				preloaded++
			}
		}
		result = append(result, item.skill)
	}
	return result
}

// RecommendBuiltinSkills uses new, server-derived observation signals to find
// skills worth considering during an active run. It never loads instructions
// or grants tools. The caller remains responsible for presenting the
// recommendation and the model must explicitly call read_builtin_skill.
func RecommendBuiltinSkills(question string, signals []string, candidates []SkillRoutingCandidate, loaded map[string]bool) []SkillRecommendation {
	context := strings.TrimSpace(question + " " + strings.Join(signals, " "))
	ranked := make([]SkillRecommendation, 0, len(candidates))
	for _, candidate := range candidates {
		if loaded[candidate.Summary.ID] {
			continue
		}
		topicScore, matched := skillTopicMatch(candidate.Summary, context)
		if !matched || topicScore < 45 {
			continue
		}
		reason := candidate.Reason
		if reason != "" {
			reason += "；"
		}
		reason += "工具结果出现相关调查方向"
		ranked = append(ranked, SkillRecommendation{ID: candidate.Summary.ID, VersionID: candidate.Summary.VersionID, Reason: reason, Score: candidate.Score + topicScore})
	}
	for i := 1; i < len(ranked); i++ {
		current := ranked[i]
		j := i - 1
		for ; j >= 0 && ranked[j].Score < current.Score; j-- {
			ranked[j+1] = ranked[j]
		}
		ranked[j+1] = current
	}
	if len(ranked) > DefaultSkillPreloadLimit {
		ranked = ranked[:DefaultSkillPreloadLimit]
	}
	return ranked
}

func previousSkill(item BuiltinSkillSummary, previous []SkillActivationReference) bool {
	for _, value := range previous {
		if value.ID == item.ID && (value.VersionID == "" || value.VersionID == item.VersionID) {
			return true
		}
	}
	return false
}

func questionNeedsSkill(item BuiltinSkillSummary, question string, topicMatched bool) bool {
	if topicMatched {
		return true
	}
	question = strings.ToLower(strings.TrimSpace(question))
	if question == "" {
		return false
	}
	for _, tag := range splitValues(item.Tags) {
		if !isGenericSkillTag(tag) && strings.Contains(question, strings.ToLower(tag)) {
			return true
		}
	}
	if strings.EqualFold(item.ApplicableObjects, "application") {
		for _, word := range []string{"分析", "诊断", "排查", "故障", "异常", "状态", "健康", "性能", "源码", "代码", "实现", "引擎"} {
			if strings.Contains(question, word) {
				return true
			}
		}
	}
	return false
}

func skillTopicMatch(item BuiltinSkillSummary, question string) (int, bool) {
	question = strings.ToLower(strings.TrimSpace(question))
	if question == "" {
		return 0, false
	}
	identity := strings.ToLower(item.ID + " " + item.ApplicableObjects + " " + item.Tags + " " + item.Description)
	topics := []struct {
		name  string
		words []string
	}{
		{name: "repository", words: []string{"源码", "代码", "实现", "函数", "模块", "依赖", "版本", "提交", "仓库", "engine", "引擎"}},
		{name: "knowledge", words: []string{"知识", "手册", "规范", "文档", "已知问题", "架构说明"}},
		{name: "database", words: []string{"数据库", "sql", "连接", "慢查询", "锁", "事务", "表结构", "postgres", "mysql", "oracle", "mongodb", "oceanbase"}},
		{name: "log", words: []string{"日志", "报错", "异常堆栈", "堆栈", "错误日志", "loki"}},
		{name: "metric", words: []string{"指标", "监控", "延迟", "吞吐", "cpu", "内存", "错误率", "告警", "prometheus"}},
		{name: "message", words: []string{"kafka", "redis", "rabbitmq", "nats", "rocketmq", "消息", "队列", "积压"}},
	}
	for _, topic := range topics {
		questionMatch := false
		for _, word := range topic.words {
			if strings.Contains(question, word) {
				questionMatch = true
				break
			}
		}
		if !questionMatch {
			continue
		}
		if topicIdentityMatches(identity, topic.name) {
			return 45, true
		}
	}
	return 0, false
}

func topicIdentityMatches(identity, topic string) bool {
	if strings.Contains(identity, topic) {
		return true
	}
	aliases := map[string][]string{
		"repository": {"代码", "源码"},
		"knowledge":  {"知识"},
		"log":        {"日志", "loki"},
		"metric":     {"指标", "prometheus"},
		"message":    {"kafka", "redis", "rabbitmq", "nats", "rocketmq", "消息"},
		"database":   {"数据库", "postgres", "mysql", "oracle", "mongodb", "oceanbase"},
	}
	for _, alias := range aliases[topic] {
		if strings.Contains(identity, alias) {
			return true
		}
	}
	return false
}

func splitValues(value string) []string {
	return strings.FieldsFunc(strings.ToLower(value), func(r rune) bool { return r == ',' || r == '，' || r == ';' || r == '；' || r == ' ' })
}

func isGenericSkillTag(value string) bool {
	switch value {
	case "诊断", "巡检", "监控", "报告", "优化", "维护":
		return true
	default:
		return false
	}
}
