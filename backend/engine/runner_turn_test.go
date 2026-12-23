package engine

import (
	"testing"

	"google.golang.org/genai"
)

func TestModelTurnStateResetsAndKeepsStreamedTextCanonical(t *testing.T) {
	var turn modelTurnState
	turn.begin()
	turn.addText("live answer", true, false, func(Event) error { return nil })
	turn.addText("aggregate answer", false, false, nil)
	if got := turn.output(true); got != "live answer" {
		t.Fatalf("streamed output = %q, want canonical live text", got)
	}
	if got := turn.output(false); got != "live answer" {
		t.Fatalf("non-streaming output = %q, want partial text", got)
	}

	turn.hasFunctionCall = true
	turn.toolNames = append(turn.toolNames, "inspect")
	turn.observeUsage(&genai.GenerateContentResponseUsageMetadata{TotalTokenCount: 20}, true)
	turn.observeUsage(&genai.GenerateContentResponseUsageMetadata{TotalTokenCount: 10}, true)
	if !turn.hasFunctionCall || len(turn.toolNames) != 1 || turn.usage.TotalTokenCount != 20 {
		t.Fatal("partial model turn state was not retained")
	}

	turn.begin()
	if !turn.open || turn.hasFunctionCall || len(turn.toolNames) != 0 || turn.usage != nil || turn.text.Len() != 0 || turn.partialText.Len() != 0 || turn.streamText.Len() != 0 {
		t.Fatal("new model turn retained state from the previous turn")
	}
}

func TestConversationCompletesToolSentenceBeforeContinuing(t *testing.T) {
	var state agentLoopState
	req := Request{Purpose: PurposeDiagnosis, Profile: ProfileInteractive}
	var live string
	sink := func(e Event) error { live += e.Payload["text"].(string); return nil }
	state.turn.begin()
	live += state.turn.addText("我先核对", true, false, sink)
	state.turn.addText("我先核对日志。", false, false, sink)
	state.turn.hasFunctionCall = true
	state.commitText(req, sink)
	if live != "我先核对日志。" {
		t.Fatal(live)
	}
	state.turn.begin()
	live += "\n\n"
	live += state.turn.addText("需要修正，", true, false, sink)
	state.turn.addText("需要修正，超时来自缓存。", false, false, sink)
	state.commitText(req, sink)
	if want := "我先核对日志。\n\n需要修正，超时来自缓存。"; live != want || state.output.String() != want {
		t.Fatalf("live=%q saved=%q", live, state.output.String())
	}
}

func TestModelTurnStatePrefersFinalUsage(t *testing.T) {
	var turn modelTurnState
	turn.observeUsage(&genai.GenerateContentResponseUsageMetadata{TotalTokenCount: 32}, true)
	turn.observeUsage(&genai.GenerateContentResponseUsageMetadata{TotalTokenCount: 24}, false)
	turn.observeUsage(&genai.GenerateContentResponseUsageMetadata{TotalTokenCount: 40}, true)
	if turn.usage.TotalTokenCount != 24 || !turn.usageFinal {
		t.Fatalf("usage = %#v, final = %v; want final usage to win", turn.usage, turn.usageFinal)
	}
}
