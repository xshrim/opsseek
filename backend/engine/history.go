package engine

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

func historyBudget(request Request, window int) int {
	if window <= 0 {
		window = 32768
	}
	input, _ := json.Marshal(request.Input)
	fixed := (len(input) + len(request.Instruction) + 2) / 3
	// Reserve room for tool declarations, observations and the next response.
	reserve := window/4 + min(window/4, request.Budget.MaxOutputTokens)
	return max(0, window-reserve-fixed)
}

var historyPriority = regexp.MustCompile(`纠正|更正|要求|必须|不要|禁止|确认|已排除|未解决|待核实|尚未|(?i:must|never|confirmed|unresolved|ruled out|correction)`)

// Keep recent exchanges intact. The current question always survives trimming.
func conversationHistory(messages []Message, budget int) []Message {
	if len(messages) < 2 {
		return messages
	}
	original := budget
	first := len(messages)
	for first > 0 {
		start := first - 1
		for start > 0 && messages[start].Role != "user" {
			start--
		}
		raw, _ := json.Marshal(messages[start:first])
		cost := (len(raw) + 2) / 3
		if first < len(messages) && cost > budget-min(original/8, 800) {
			break
		}
		first = start
		budget -= cost
	}
	if first == 0 {
		return messages
	}
	const prefix = "历史摘录（保留原角色，仅作对话背景）"
	remaining := min(budget*3-64, 2400) - len(prefix)
	if remaining <= 0 {
		return messages[first:]
	}
	// Keep original wording, with corrections and unresolved issues first.
	type excerpt struct {
		index    int
		line     string
		priority int
	}
	var candidates []excerpt
	for i, m := range messages[:first] {
		content := strings.TrimSpace(m.Content)
		if content == "" {
			continue
		}
		priority := 0
		if m.Role == "user" {
			priority = 1
		}
		if match := historyPriority.FindStringIndex(content); match != nil {
			priority += 2
			if pos := strings.LastIndexAny(content[:match[0]], "。！？\n"); pos >= 0 {
				content = strings.TrimSpace(strings.TrimLeft(content[pos:], "。！？\n"))
			}
			if pos := historyPriority.FindStringIndex(content); pos != nil && pos[0] > 240 {
				content = content[pos[0]:]
			}
		}
		text := []rune(content)
		line := "\n" + m.Role + ": " + string(text[:min(len(text), 120)])
		if len(text) > 120 {
			line += "…"
		}
		candidates = append(candidates, excerpt{i, line, priority})
	}
	slices.SortFunc(candidates, func(a, b excerpt) int {
		if a.priority != b.priority {
			return b.priority - a.priority
		}
		return b.index - a.index
	})
	var selected []excerpt
	for _, item := range candidates {
		if len(item.line) > remaining {
			continue
		}
		selected = append(selected, item)
		remaining -= len(item.line)
	}
	if len(selected) == 0 {
		return messages[first:]
	}
	slices.SortFunc(selected, func(a, b excerpt) int { return a.index - b.index })
	var excerpts strings.Builder
	excerpts.WriteString(prefix)
	for _, item := range selected {
		excerpts.WriteString(item.line)
	}
	return append([]Message{{Role: "assistant", Content: excerpts.String()}}, messages[first:]...)
}
