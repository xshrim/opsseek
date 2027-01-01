package engine

import (
	"strings"

	"google.golang.org/genai"
)

// modelTurnState keeps all state that must be committed together when ADK
// closes one model response. In particular, streaming text is the canonical
// answer when the same turn also emitted deltas.
type modelTurnState struct {
	open            bool
	usage           *genai.GenerateContentResponseUsageMetadata
	usageFinal      bool
	text            strings.Builder
	partialText     strings.Builder
	streamText      strings.Builder
	callBytes       int
	hasFunctionCall bool
	toolNames       []string
}

func (s *modelTurnState) begin() {
	s.text.Reset()
	s.partialText.Reset()
	s.streamText.Reset()
	s.callBytes = 0
	s.hasFunctionCall = false
	s.toolNames = s.toolNames[:0]
	s.usage = nil
	s.usageFinal = false
	s.open = true
}

func (s *modelTurnState) output(includeStream bool) string {
	answer := s.partialText.String()
	if includeStream && s.streamText.Len() > 0 {
		answer = s.streamText.String()
	}
	if answer == "" {
		answer = s.text.String()
	}
	return answer
}

// Some providers end a stream with an aggregate containing an extra suffix.
// Only extend an exact prefix. Replacing streamed Markdown can lose newlines.
func (s *modelTurnState) publicText() string {
	text := s.output(true)
	full := scrubVisibleText(s.text.String())
	if len(full) > len(text) && strings.HasPrefix(full, text) {
		return full
	}
	return scrubVisibleText(text)
}

func (s *modelTurnState) addText(text string, partial, thought bool, sink EventSink) string {
	if thought || text == "" {
		return ""
	}
	if !partial {
		s.text.WriteString(text)
		return ""
	}
	s.partialText.WriteString(text)
	if sink == nil {
		s.streamText.WriteString(text)
		return ""
	}
	visible := safeStreamingDelta(text, 0)
	if visible != "" {
		s.streamText.WriteString(visible)
	}
	return visible
}

func (s *modelTurnState) observeUsage(metadata *genai.GenerateContentResponseUsageMetadata, partial bool) {
	if metadata == nil || (metadata.TotalTokenCount <= 0 && metadata.PromptTokenCount <= 0 && metadata.CandidatesTokenCount <= 0) {
		return
	}
	if !partial {
		s.usage = metadata
		s.usageFinal = true
		return
	}
	if !s.usageFinal && (s.usage == nil || metadata.TotalTokenCount >= s.usage.TotalTokenCount) {
		s.usage = metadata
	}
}
