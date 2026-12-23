package engine

import (
	"strings"
	"testing"
)

func TestHistoryKeepsCurrentQuestionAndRecentPairs(t *testing.T) {
	messages := []Message{{"user", "老问题"}, {"assistant", strings.Repeat("历史", 900)}, {"user", "近况"}, {"assistant", "运行中"}, {"user", "现在呢？"}}
	got := conversationHistory(messages, 1024)
	if len(got) != 4 || got[0].Role != "assistant" || !strings.Contains(got[0].Content, "历史摘录") || got[1] != messages[2] || got[2] != messages[3] || got[3] != messages[4] {
		t.Fatalf("history: %+v", got)
	}
	got = conversationHistory(messages, 4)
	if len(got) != 1 || got[0] != messages[4] {
		t.Fatalf("lost current question: %+v", got)
	}
	if got = conversationHistory(messages, 32768); len(got) != len(messages) {
		t.Fatal("short history was compacted")
	}
}

func TestHistoryPrioritizesCorrectionsAndReservesInput(t *testing.T) {
	req := Request{Profile: ProfileInteractive, Purpose: PurposeDiagnosis, Instruction: strings.Repeat("约束", 100), Budget: Budget{MaxOutputTokens: 1024}, Messages: []Message{{"user", strings.Repeat("背景。", 800) + "纠正：只查仓库 B"}, {"assistant", "已排除超时。"}, {"user", "继续"}}}
	budget := historyBudget(req, 2048)
	if budget >= 1024 {
		t.Fatal("instruction budget missing")
	}
	got := conversationHistory(req.Messages, budget)
	if len(got) != 2 || !strings.Contains(got[0].Content, "user: 纠正：只查仓库 B") || !strings.Contains(got[0].Content, "assistant: 已排除超时") {
		t.Fatal(got)
	}
	req.Messages = conversationHistory(req.Messages, 0)
	prompt, err := executionPrompt(req)
	if err != nil || !strings.Contains(prompt, "current_question") || !strings.Contains(prompt, "继续") {
		t.Fatal(prompt, err)
	}
}
