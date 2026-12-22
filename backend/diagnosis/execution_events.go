package diagnosis

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"opsseek/backend/engine"
)

// executionEventCoordinator owns the ordering between streamed assistant text,
// durable messages, and terminal events for one diagnosis execution.
type executionEventCoordinator struct {
	orchestrator *Orchestrator
	sessionID    string
	requireProof bool
	onSkillEvent func(engine.Event) error

	mu                       sync.Mutex
	assistantTurnText        map[int]string
	toolDecisionTurns        map[int]bool
	pendingAssistantComplete *engine.Event
	pendingTerminalEvents    []engine.Event
}

func newExecutionEventCoordinator(orchestrator *Orchestrator, sessionID string, requireProof bool, onSkillEvent func(engine.Event) error) *executionEventCoordinator {
	return &executionEventCoordinator{
		orchestrator:      orchestrator,
		sessionID:         sessionID,
		requireProof:      requireProof,
		onSkillEvent:      onSkillEvent,
		assistantTurnText: make(map[int]string),
		toolDecisionTurns: make(map[int]bool),
	}
}

func (c *executionEventCoordinator) Handle(ctx context.Context, event engine.Event) error {
	if strings.EqualFold(strings.TrimSpace(event.Type), "execution.skill.activated") && c.onSkillEvent != nil {
		if err := c.onSkillEvent(event); err != nil {
			return err
		}
	}

	switch event.Type {
	case "assistant.delta":
		if text, ok := event.Payload["text"].(string); ok && text != "" {
			iteration := eventIteration(event.Payload)
			c.mu.Lock()
			c.assistantTurnText[iteration] += text
			c.mu.Unlock()
		}
	case "assistant.progress":
		if strings.EqualFold(strings.TrimSpace(engineEventString(event.Payload["kind"])), "tool_decision") {
			c.markToolDecision(event.Payload)
		}
	case "tool.requested":
		// Some adapters expose the tool lifecycle before the explanatory
		// progress event. Treat that iteration as process narration too.
		c.markToolDecision(event.Payload)
	case "assistant.completed":
		c.mu.Lock()
		defer c.mu.Unlock()
		c.pendingAssistantComplete = &event
		return nil
	case "execution.completed", "execution.failed", "execution.cancelled":
		c.mu.Lock()
		defer c.mu.Unlock()
		c.pendingTerminalEvents = append(c.pendingTerminalEvents, event)
		return nil
	}
	return c.appendEvent(ctx, event)
}

func (c *executionEventCoordinator) markToolDecision(payload map[string]any) {
	c.mu.Lock()
	c.toolDecisionTurns[eventIteration(payload)] = true
	c.mu.Unlock()
}

// Stage the canonical answer and all terminal markers for a single commit.
func (c *executionEventCoordinator) result(fallback string, partial bool) Completion {
	c.mu.Lock()
	defer c.mu.Unlock()
	payload := map[string]any{}
	if event := c.pendingAssistantComplete; event != nil {
		payload = cloneEventPayload(event.Payload)
		if text, _ := payload["text"].(string); strings.TrimSpace(text) != "" {
			fallback = text
		}
	}
	if !c.requireProof && payload["evidence_validated"] != true && payload["evidence_incomplete"] != true {
		if text := c.partialAnswerTextLocked(); strings.TrimSpace(text) != "" {
			fallback = text
		}
	}
	out := Completion{Answer: safeText(fallback, 0)}
	if strings.TrimSpace(out.Answer) != "" {
		kind := "assistant.completed"
		if partial {
			kind = "assistant.partial"
		}
		payload["text"] = out.Answer
		out.Events = append(out.Events, CreateEventInput{Type: kind, Payload: payload})
	}
	for _, event := range c.pendingTerminalEvents {
		out.Events = append(out.Events, CreateEventInput{Type: event.Type, Payload: event.Payload})
	}
	return out
}

func (c *executionEventCoordinator) partialAnswerTextLocked() string {
	iterations := make([]int, 0, len(c.assistantTurnText))
	for iteration := range c.assistantTurnText {
		if !c.toolDecisionTurns[iteration] {
			iterations = append(iterations, iteration)
		}
	}
	sort.Ints(iterations)
	var text strings.Builder
	for _, iteration := range iterations {
		text.WriteString(c.assistantTurnText[iteration])
	}
	return text.String()
}

func (c *executionEventCoordinator) appendEvent(ctx context.Context, event engine.Event) error {
	return c.orchestrator.appendEvent(ctx, c.sessionID, CreateEventInput{Type: event.Type, Payload: event.Payload})
}

func eventIteration(payload map[string]any) int {
	switch value := payload["iteration"].(type) {
	case int:
		return value
	case float64:
		return int(value)
	default:
		return 0
	}
}

func engineEventString(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func cloneEventPayload(payload map[string]any) map[string]any {
	copy := make(map[string]any, len(payload)+1)
	for key, value := range payload {
		copy[key] = value
	}
	return copy
}
