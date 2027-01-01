package diagnosis

import (
	"context"
	"strings"
	"sync"
	"time"

	"opsseek/backend/engine"
)

// executionEventCoordinator owns the ordering between streamed assistant text,
// durable messages, and terminal events for one diagnosis execution.
type executionEventCoordinator struct {
	orchestrator *Orchestrator
	sessionID    string
	onSkillEvent func(engine.Event) error

	mu                       sync.Mutex
	pendingAssistantComplete *engine.Event
	pendingTerminalEvents    []engine.Event
}

func newExecutionEventCoordinator(orchestrator *Orchestrator, sessionID string, onSkillEvent func(engine.Event) error) *executionEventCoordinator {
	return &executionEventCoordinator{
		orchestrator: orchestrator,
		sessionID:    sessionID,
		onSkillEvent: onSkillEvent,
	}
}

func (c *executionEventCoordinator) Handle(ctx context.Context, event engine.Event) error {
	if strings.EqualFold(strings.TrimSpace(event.Type), "execution.skill.activated") && c.onSkillEvent != nil {
		if err := c.onSkillEvent(event); err != nil {
			return err
		}
	}

	switch event.Type {
	case "investigation.updated":
		if event.Payload["completed_at"] != nil {
			persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			return c.appendEvent(persist, event)
		}
	case "assistant.completed":
		c.mu.Lock()
		defer c.mu.Unlock()
		c.pendingAssistantComplete = &event
		return nil
	}
	if event.TerminalStatus() != "" {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.pendingTerminalEvents = append(c.pendingTerminalEvents, event)
		return nil
	}
	return c.appendEvent(ctx, event)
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

func (c *executionEventCoordinator) appendEvent(ctx context.Context, event engine.Event) error {
	return c.orchestrator.appendEvent(ctx, c.sessionID, CreateEventInput{Type: event.Type, Payload: event.Payload})
}

func cloneEventPayload(payload map[string]any) map[string]any {
	copy := make(map[string]any, len(payload)+1)
	for key, value := range payload {
		copy[key] = value
	}
	return copy
}
