package inspection

import (
	"context"
	"encoding/json"
	"errors"

	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/pagination"
)

// A cursor miss (including a different replica) falls back to the current turn.
type draftCache struct {
	mu      sync.Mutex
	entries map[string]draftCheckpoint
}
type draftCheckpoint struct {
	sequence int64
	text     string
	expires  time.Time
}

func (c *draftCache) load(id string, seq int64) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.entries[id]
	if !ok || time.Now().After(v.expires) || v.sequence != seq {
		return "", false
	}
	return v.text, true
}
func (c *draftCache) save(id string, seq int64, raw string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if raw == "" {
		delete(c.entries, id)
		return
	}
	if c.entries == nil {
		c.entries = make(map[string]draftCheckpoint)
	}
	if len(c.entries) >= 32 {
		for k, v := range c.entries {
			if time.Now().After(v.expires) {
				delete(c.entries, k)
			}
		}
	}
	if len(c.entries) >= 32 {
		for k := range c.entries {
			delete(c.entries, k)
			break
		}
	}
	c.entries[id] = draftCheckpoint{seq, raw, time.Now().Add(time.Minute)}
}

type DebugProgress struct {
	ExecutorName string      `json:"executor_name"`
	Cursor       string      `json:"cursor,omitempty"`
	Status       string      `json:"status"`
	Event        *Event      `json:"event,omitempty"`
	Content      string      `json:"content,omitempty"`
	ErrorCode    string      `json:"error_code,omitempty"`
	ErrorMessage string      `json:"error_message,omitempty"`
	Steps        []DebugStep `json:"steps"`
}

type DebugStep = engine.ProgressStep

func (s *Service) DebugProgress(ctx context.Context, scope, id, actor, cursor string) (DebugProgress, error) {
	if actor == "" || scope == "" || !allowsScope(ctx, scope) {
		return DebugProgress{}, authorization.ErrForbidden
	}
	return s.store.DebugProgress(ctx, scope, id, actor, cursor)
}

func (s *store) DebugProgress(ctx context.Context, scope, id, actor, cursor string) (DebugProgress, error) {
	progress := DebugProgress{Steps: []DebugStep{}}
	filter, restricted := authorization.ResourceUseFilterFromContext(ctx)
	var allowed bool
	err := s.pool.QueryRow(ctx, `SELECT coalesce(nullif(r.task_snapshot->>'actor',''),r.triggered_by),r.status,
 CASE WHEN r.status='succeeded' THEN '' ELSE r.content END,
 (SELECT to_jsonb(result) FROM inspection_results result WHERE result.id=r.id),r.error_code,r.error_message,
 bool_and(COALESCE(res.scope_id=ANY($4::text[]) OR t.resource_id=ANY($5::text[]),t.resource_id IS NULL))
 AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(NULLIF(r.task_snapshot->'resolved_applications','null'::jsonb)) a
   WHERE NOT COALESCE(a->>'project_scope_id'=ANY($4::text[]),false))
 FROM inspection_runs r LEFT JOIN inspection_run_targets t ON t.run_id=r.id
 LEFT JOIN resources res ON res.id=t.resource_id
 WHERE r.id=$1 AND r.scope_id=$2 AND r.trigger='debug' AND r.triggered_by=$3
 GROUP BY r.id`, id, scope, actor, filter.ScopeIDs, filter.ResourceIDs).Scan(&progress.ExecutorName, &progress.Status, &progress.Content, &progress.Event, &progress.ErrorCode, &progress.ErrorMessage, &allowed)
	if errors.Is(err, pgx.ErrNoRows) {
		return DebugProgress{}, ErrNotFound
	}
	if err != nil {
		return DebugProgress{}, err
	}
	if restricted && !allowed {
		return DebugProgress{}, authorization.ErrForbidden
	}
	progress.ErrorMessage = engine.SafeDisplayText(progress.ErrorMessage)
	progress.Content = engine.InspectionText(progress.Content)
	if progress.Event != nil {
		progress.Event.Content = engine.InspectionText(progress.Event.Content)
	}
	// Debug has a single attempt. Execution IDs on the run are only finalized
	// after the worker finishes, so use the same deterministic IDs as the runner.
	executionID := engine.AttemptExecutionID("inspection", id, 1, "report", 1)
	var after int64
	if cursor != "" {
		seq, err := pagination.DecodeCursor[int64](cursor)
		if err != nil || seq < 0 {
			return DebugProgress{}, invalid("invalid debug cursor")
		}
		after = seq
	}
	running := progress.Status == RunRunning
	prior, hit := s.previews.load(id, after)
	if !running {
		prior = ""
		s.previews.save(id, 0, "")
	}
	initial := after
	rows, err := s.pool.Query(ctx, `WITH draft AS (
 SELECT CASE WHEN $4 AND $6 AND EXISTS (
 SELECT 1 FROM engine_execution_events WHERE execution_id=$1 AND sequence>$5 AND type='assistant.delta'
 AND scope_id=$2 AND actor_id=$3)
 THEN (SELECT max(sequence) FROM engine_execution_events WHERE execution_id=$1 AND type='model.started') END AS start
 )
 SELECT sequence,sequence>$5,type,occurred_at,payload
 FROM draft CROSS JOIN engine_execution_events WHERE execution_id=$1 AND scope_id=$2 AND actor_id=$3
 AND (sequence>$5 OR (type IN ('model.started','assistant.delta') AND sequence>=start))
 AND (type IN ('investigation.updated','investigation.progress','execution.skill.recommended','model.started','model.completed','model.failed','tool.requested','tool.completed','tool.failed','knowledge.requested','knowledge.completed','knowledge.failed')
 OR (type='assistant.progress' AND payload->>'kind'='tool_decision')
 OR (type='assistant.delta' AND $4))
 ORDER BY sequence`, executionID, scope, actor, running, after, !hit && after > 0)
	if err != nil {
		return DebugProgress{}, err
	}
	defer rows.Close()
	var draft strings.Builder
	draft.WriteString(prior)
	changed := false
	for rows.Next() {
		var step DebugStep
		var fresh bool
		var p engine.ProgressPayload
		if err := rows.Scan(&step.Sequence, &fresh, &step.Type, &step.At, &p); err != nil {
			return DebugProgress{}, err
		}
		after = max(after, step.Sequence)
		switch step.Type {
		case "model.started":
			draft.Reset()
			changed = true
		case "assistant.delta":
			if draft.Len() < 256<<10 {
				draft.WriteString(p.Text[:min(len(p.Text), (256<<10)-draft.Len())])
				changed = true
			}
			continue
		}
		if !fresh || !p.Project(&step) {
			continue
		}

		progress.Steps = append(progress.Steps, step)
	}
	if err := rows.Err(); err != nil {
		return DebugProgress{}, err
	}
	if running && initial != after && (hit || changed || initial == 0) {
		s.previews.save(id, after, draft.String())
	}
	if changed {
		if report := ReportPreview(draft.String()); report != "" {
			progress.Steps = append(progress.Steps, DebugStep{Type: "report", Text: engine.SafeDisplayText(report)})
		}
	}
	progress.Cursor, err = pagination.EncodeCursor(after)
	return progress, err
}

// ReportPreview decodes only the top-level report string. Never send the raw structured
// response, nested fields, tool arguments or observations to the browser.
func ReportPreview(raw string) string {
	dec := json.NewDecoder(strings.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return ""
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return ""
		}
		if key == "content" {
			tail := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw[dec.InputOffset():]), ":"))
			if !strings.HasPrefix(tail, `"`) {
				return ""
			}
			var report string
			if dec.Decode(&report) == nil {
				return engine.InspectionText(report)
			}
			// A chunk can end in the middle of an escape such as \u4e00.
			for n := 0; n <= 5 && n < len(tail); n++ {
				if json.Unmarshal([]byte(tail[:len(tail)-n]+`"`), &report) == nil {
					return engine.InspectionText(report)
				}
			}
			return ""
		}
		var skipped json.RawMessage
		if dec.Decode(&skipped) != nil {
			return ""
		}
	}
	return ""
}
