package inspection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
)

type DebugProgress struct {
	Status       string      `json:"status"`
	Report       string      `json:"report_markdown,omitempty"`
	ErrorCode    string      `json:"error_code,omitempty"`
	ErrorMessage string      `json:"error_message,omitempty"`
	Steps        []DebugStep `json:"steps"`
}

type DebugStep struct {
	Batch string `json:"batch,omitempty"`
	Type  string `json:"type"`
	Text  string `json:"text"`
	Tool  string `json:"tool,omitempty"`
}

func (s *Service) DebugProgress(ctx context.Context, scope, id, actor string) (DebugProgress, error) {
	if actor == "" || scope == "" || !allowsScope(ctx, scope) {
		return DebugProgress{}, authorization.ErrForbidden
	}
	reader, ok := s.store.(interface {
		DebugProgress(context.Context, string, string, string) (DebugProgress, error)
	})
	if !ok {
		return DebugProgress{}, ErrNotFound
	}
	return reader.DebugProgress(ctx, scope, id, actor)
}

func (s *store) DebugProgress(ctx context.Context, scope, id, actor string) (DebugProgress, error) {
	progress := DebugProgress{Steps: []DebugStep{}}
	filter, restricted := authorization.ResourceUseFilterFromContext(ctx)
	var count int
	var allowed bool
	err := s.pool.QueryRow(ctx, `SELECT r.status,r.report_markdown,r.error_code,r.error_message,
 count(t.resource_id),bool_and(COALESCE(res.scope_id=ANY($4::text[]) OR t.resource_id=ANY($5::text[]),t.resource_id IS NULL))
 AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(NULLIF(r.task_snapshot->'resolved_applications','null'::jsonb)) a
   WHERE NOT COALESCE(a->>'project_scope_id'=ANY($4::text[]),false))
 FROM inspection_runs r LEFT JOIN inspection_run_targets t ON t.run_id=r.id
 LEFT JOIN resources res ON res.id=t.resource_id
 WHERE r.id=$1 AND r.scope_id=$2 AND r.trigger='debug' AND r.task_snapshot->>'created_by'=$3
 GROUP BY r.id`, id, scope, actor, filter.ScopeIDs, filter.ResourceIDs).Scan(&progress.Status, &progress.Report, &progress.ErrorCode, &progress.ErrorMessage, &count, &allowed)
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
	// Debug has a single attempt. Execution IDs on the run are only finalized
	// after the worker finishes, so use the same deterministic IDs as the runner.
	batches := (count + engine.TargetBatchSize - 1) / engine.TargetBatchSize
	names := map[string]string{}
	ids := make([]string, 0, batches+1)
	for i := 1; i <= batches; i++ {
		key := engine.AttemptExecutionID("inspection", id, 1, fmt.Sprintf("batch-%d", i), 1)
		ids = append(ids, key)
		if batches > 1 {
			names[key] = fmt.Sprintf("第 %d 批", i)
		}
	}
	if batches > 1 {
		key := engine.AttemptExecutionID("inspection", id, 1, "aggregate", 1)
		ids = append(ids, key)
		names[key] = "汇总"
	}
	rows, err := s.pool.Query(ctx, `SELECT execution_id,type,COALESCE(payload->>'tool',''),
 CASE type WHEN 'model.started' THEN payload->>'model_name'
 WHEN 'assistant.progress' THEN payload->>'text'
 WHEN 'assistant.delta' THEN payload->>'text'
 ELSE payload->>'purpose' END
 FROM engine_execution_events WHERE execution_id=ANY($1::text[]) AND scope_id=$2 AND actor_id=$3
 AND (type IN ('model.started','tool.requested','tool.completed','tool.failed','knowledge.requested','knowledge.completed','knowledge.failed')
 OR (type='assistant.progress' AND payload->>'kind'='tool_decision')
 OR (type='assistant.delta' AND $4))
 ORDER BY occurred_at,execution_id,sequence`, ids, scope, actor, progress.Status == RunRunning)
	if err != nil {
		return DebugProgress{}, err
	}
	defer rows.Close()
	drafts := map[string]*strings.Builder{}
	for rows.Next() {
		var key, kind, tool string
		var content *string
		if err := rows.Scan(&key, &kind, &tool, &content); err != nil {
			return DebugProgress{}, err
		}
		text := ""
		if content != nil {
			text = *content
		}
		switch kind {
		case "model.started":
			drafts[key] = &strings.Builder{}
		case "assistant.delta":
			if b := drafts[key]; b != nil && b.Len() < 256<<10 {
				b.WriteString(text)
			}
			continue
		case "assistant.progress":
			if text == "" || text == "正在继续排查。" || strings.HasPrefix(strings.TrimSpace(text), "{") {
				continue
			}
		}
		progress.Steps = append(progress.Steps, DebugStep{Batch: names[key], Type: kind, Tool: tool, Text: engine.SafeDisplayText(text)})
	}
	if err := rows.Err(); err != nil {
		return DebugProgress{}, err
	}
	for _, key := range ids {
		if b := drafts[key]; b != nil {
			if report := reportPreview(b.String()); report != "" {
				progress.Steps = append(progress.Steps, DebugStep{Batch: names[key], Type: "report", Text: engine.SafeDisplayText(report)})
			}
		}
	}
	return progress, nil
}

// Decode only the top-level report string. Never send the raw structured
// response, nested fields, tool arguments or observations to the browser.
func reportPreview(raw string) string {
	dec := json.NewDecoder(strings.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return ""
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return ""
		}
		if key == "report_markdown" {
			tail := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw[dec.InputOffset():]), ":"))
			if !strings.HasPrefix(tail, `"`) {
				return ""
			}
			var report string
			if dec.Decode(&report) == nil {
				return report
			}
			// A chunk can end in the middle of an escape such as \u4e00.
			for n := 0; n <= 5 && n < len(tail); n++ {
				if json.Unmarshal([]byte(tail[:len(tail)-n]+`"`), &report) == nil {
					return report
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
