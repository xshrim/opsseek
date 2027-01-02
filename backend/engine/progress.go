package engine

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// TerminalStatus is derived from the execution boundary. A failed action
// within a running execution is not a terminal event.
func (e Event) TerminalStatus() Status {
	switch e.Type {
	case "execution.completed", "workflow.completed":
		return StatusSucceeded
	case "execution.failed", "workflow.failed":
		return StatusFailed
	case "execution.cancelled", "workflow.cancelled":
		return StatusCancelled
	}
	return ""
}

// Normalize tool progress once before storage and live publication. The
// projector uses the same fallback for previously persisted calls.
func (p ProgressPayload) actionID() string {
	if p.CallID != "" || p.CallSequence <= 0 {
		return p.CallID
	}
	return strconv.Itoa(p.CallSequence)
}

func (e Event) normalizeProgress() {
	switch e.Type {
	case "tool.requested", "tool.started", "tool.completed", "tool.failed", "knowledge.requested", "knowledge.started", "knowledge.completed", "knowledge.failed":
		p := ProgressPayload{}
		p.CallID, _ = e.Payload["call_id"].(string)
		switch n := e.Payload["call_sequence"].(type) {
		case int:
			p.CallSequence = n
		case int64:
			p.CallSequence = int(n)
		}
		if id := p.actionID(); id != "" {
			e.Payload["call_id"] = id
		}
		if purpose, ok := e.Payload["purpose"].(string); ok {
			e.Payload["purpose"] = SafeDisplayText(purpose)
		}
	}
}

// ProgressStep is the bounded public projection of an activity event.
// Assistant text belongs to the caller's conversation or report decoder.
type ProgressStep struct {
	Sequence     int64      `json:"sequence,omitempty"`
	At           *time.Time `json:"at,omitempty"`
	CallID       string     `json:"call_id,omitempty"`
	Iteration    int        `json:"iteration,omitempty"`
	Duration     *int64     `json:"duration_ms,omitempty"`
	Input        string     `json:"input,omitempty"`
	Output       string     `json:"output,omitempty"`
	Provider     string     `json:"provider,omitempty"`
	InputTokens  *int       `json:"input_tokens,omitempty"`
	OutputTokens *int       `json:"output_tokens,omitempty"`
	HasTools     *bool      `json:"has_tool_calls,omitempty"`
	Type         string     `json:"type"`
	Text         string     `json:"text"`
	Tool         string     `json:"tool,omitempty"`
}

// ProgressPayload accepts the same event fields on replay as on live delivery.
type ProgressPayload struct {
	Tool                                string
	Model                               string `json:"model_name"`
	Provider                            string `json:"provider_name"`
	CallID                              string `json:"call_id"`
	CallSequence                        int    `json:"call_sequence"`
	Iteration                           int
	Duration                            *int64 `json:"duration_ms"`
	InputTokens                         *int   `json:"input_tokens"`
	OutputTokens                        *int   `json:"output_tokens"`
	HasTools                            *bool  `json:"has_tool_calls"`
	Purpose, Text, Error                string
	Arguments, Output                   any
	TaskRef                             string `json:"task_ref"`
	Expert, Status, Objective, Expected string
	SkillID                             string `json:"skill_id"`
	SkillVersionID                      string `json:"skill_version_id"`
	Reason                              string `json:"reason"`
	Result                              any
	EventType                           string `json:"event_type"`
	Detail                              json.RawMessage
}

func (p ProgressPayload) Project(step *ProgressStep) bool {
	text := p.Text
	switch step.Type {
	case "investigation.updated":
		if p.Status == "queued" {
			return false
		}
		step.CallID = p.TaskRef
		step.Tool = SafeDisplayText(p.Expert)
		step.Input = SafeDisplayText(p.Expected)
		text = p.Objective
		switch p.Status {
		case "running":
			step.Type = "investigation.requested"
		case "succeeded":
			step.Type = "investigation.completed"
		case "cancelled":
			step.Type = "investigation.cancelled"
		default:
			step.Type = "investigation.failed"
		}
		if p.Status != "running" {
			step.Output = SafeToolDetail(p.Result)
		}
	case "investigation.progress":
		var detail struct{ Purpose, Tool, Name string }
		if json.Unmarshal(p.Detail, &detail) != nil {
			return false
		}
		switch p.EventType {
		case "tool.requested", "knowledge.requested":
			text = detail.Purpose
			if text == "" {
				text = detail.Tool
			}
		case "execution.skill.activated":
			text = detail.Name
		default:
			return false
		}
		if text == "" {
			return false
		}
		text = p.Expert + " · " + text
		step.Type = "assistant.progress"
	case "execution.skill.recommended":
		name := p.SkillID
		if name == "" {
			name = p.Text
		}
		text = "建议加载技能"
		if name != "" {
			text += " · " + name
		}
		step.Input = SafeToolDetail(map[string]any{"skill_id": p.SkillID, "skill_version_id": p.SkillVersionID, "reason": p.Reason})
		step.Type = "assistant.progress"
	case "model.started":
		text = p.Model
		step.Provider = SafeDisplayText(p.Provider)
	case "model.completed", "model.failed":
		step.InputTokens, step.OutputTokens, step.HasTools = p.InputTokens, p.OutputTokens, p.HasTools
		text = p.Error
	case "assistant.progress":
		if text == "" || text == "正在继续排查。" || strings.HasPrefix(strings.TrimSpace(text), "{") {
			return false
		}
	case "tool.requested", "tool.completed", "tool.failed", "knowledge.requested", "knowledge.completed", "knowledge.failed":
		step.Tool = SafeDisplayText(p.Tool)
		step.CallID = p.actionID()
		text = p.Purpose
		step.Input = SafeToolDetail(p.Arguments)
		step.Output = SafeToolDetail(p.Output)
		if step.Output == "" {
			step.Output = SafeDisplayText(p.Error)
		}
	default:
		return false
	}
	step.Iteration, step.Duration, step.Text = p.Iteration, p.Duration, SafeDisplayText(text)
	return true
}
