package process

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"opsseek/backend/engine"
	"opsseek/backend/inspection"
)

func appendDistinct(ids, more []string) []string {
	for _, id := range more {
		ids = appendUnique(ids, id)
	}
	return ids
}

// Batch reports describe disjoint targets. Identical text does not imply
// identical observations. Only server identities can be deduplicated.
func batchSource(run inspection.Run, batch inspection.ExecutionResult, index int) int {
	if len(batch.TargetStates) > 0 {
		for i, t := range run.TargetStates {
			if t.ResourceID == batch.TargetStates[0].ResourceID {
				return i + 1
			}
		}
	}
	return index + 1
}

func mergeInspectionBatches(run inspection.Run, batches []inspection.ExecutionResult) inspection.ExecutionResult {
	if len(batches) == 1 {
		return batches[0]
	}
	var out inspection.ExecutionResult
	var reports []string
	for i, b := range batches {
		out.ResultLevel = inspection.MaxResultLevel(out.ResultLevel, b.ResultLevel)
		out.Partial = out.Partial || b.Partial || b.ResultLevel == "" || b.ReportMarkdown == ""
		out.TargetStates = append(out.TargetStates, b.TargetStates...)
		out.TotalTokens += b.TotalTokens
		out.ToolCallCount += b.ToolCallCount
		out.ExecutionIDs = appendDistinct(out.ExecutionIDs, b.ExecutionIDs)
		out.EvidenceIDs = appendDistinct(out.EvidenceIDs, b.EvidenceIDs)
		out.VerifiedEvidenceIDs = appendDistinct(out.VerifiedEvidenceIDs, b.VerifiedEvidenceIDs)
		out.Sources = appendDistinct(out.Sources, b.Sources)
		out.Unchecked = append(out.Unchecked, b.Unchecked...)
		out.Facts = append(out.Facts, b.Facts...)
		source := batchSource(run, b, i)
		for j, event := range b.Events {
			event.Title = fmt.Sprintf("批次 %d.%d · %s", source, j+1, event.Title)
			if title := []rune(event.Title); len(title) > 500 {
				event.Title = string(title[:500])
			}
			out.Events = append(out.Events, event)
		}
		if b.ReportMarkdown != "" {
			reports = append(reports, b.ReportMarkdown)
		}
	}
	out.ReportMarkdown = strings.Join(reports, "\n\n---\n\n")
	return out
}

func (r inspectionRunner) aggregate(ctx context.Context, run inspection.Run, req engine.Request, batches []inspection.ExecutionResult, err error) (inspection.ExecutionResult, error) {
	out := mergeInspectionBatches(run, batches)
	if err == nil && (len(batches) == 0 || out.Partial || out.ResultLevel == "" || out.ReportMarkdown == "") {
		err = errors.New("incomplete inspection batches")
	}
	if err == nil && len(batches) > 1 {
		err = r.synthesize(ctx, run, req, batches, &out)
	}
	if err != nil {
		out.Partial = true
		out.NotificationRequested = false
		out.ResultLevel = inspection.MaxResultLevel(out.ResultLevel, inspection.ResultWarning)
	}
	return out, err
}

func (r inspectionRunner) synthesize(ctx context.Context, run inspection.Run, req engine.Request, batches []inspection.ExecutionResult, out *inspection.ExecutionResult) error {
	if r.evidence == nil {
		return errors.New("inspection evidence store unavailable")
	}
	var refs []engine.EvidenceReference
	seen := map[string]bool{}
	for _, b := range batches {
		if len(b.ExecutionIDs) != 1 {
			return errors.New("missing inspection batch execution")
		}
		origins := map[string]string{}
		for _, target := range b.TargetStates {
			for _, id := range target.EvidenceIDs {
				origins[id] = target.ExecutionID
			}
		}
		for _, id := range b.VerifiedEvidenceIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			execution := origins[id]
			if execution == "" {
				execution = b.ExecutionIDs[0]
			}
			refs = append(refs, engine.EvidenceReference{ID: id, ExecutionID: execution})
		}
	}
	items, err := r.evidence.InspectionEvidence(ctx, req.ScopeID, refs)
	if err != nil {
		return err
	}
	if len(items) == 0 || len(items) != len(refs) {
		return errors.New("incomplete inspection evidence")
	}
	parts := make([]map[string]any, 0, len(batches))
	for i, b := range batches {
		source := batchSource(run, b, i)
		targets := make([]string, 0, len(b.TargetStates))
		for j := range b.TargetStates {
			targets = append(targets, fmt.Sprintf("batch_%d_target_%d", source, j+1))
		}
		parts = append(parts, map[string]any{"batch": source, "targets": targets, "level": b.ResultLevel, "facts": b.Facts, "events": b.Events, "unchecked": b.Unchecked, "report": b.ReportMarkdown})
	}
	data, err := json.Marshal(map[string]any{"target_count": len(out.TargetStates), "batches": parts})
	if err != nil {
		return err
	}
	req.ExecutionID = engine.AttemptExecutionID("inspection", run.ID, run.Attempt, "aggregate", 1)
	req.RestrictTools = true
	req.EvidenceReferences = items
	req.Messages = []engine.Message{{Role: "user", Content: string(data)}}
	req.Instruction = inspectionSummarize + req.Instruction
	summary, err := r.executeInspectionBatch(ctx, req)
	out.ExecutionIDs = appendDistinct(out.ExecutionIDs, summary.ExecutionIDs)
	out.TotalTokens += summary.TotalTokens
	out.ToolCallCount += summary.ToolCallCount
	if err != nil {
		return err
	}
	// The summary only reports new events. Validate the retained findings
	// before replacing the batch reports or accepting a notification.
	if err := validateInspectionLevel(summary.ResultLevel, out.Events, out.Unchecked); err != nil {
		return err
	}
	out.ResultLevel = summary.ResultLevel
	out.NotificationRequested = summary.NotificationRequested
	out.NotificationLevel = summary.NotificationLevel
	out.NotificationContent = summary.NotificationContent
	out.NotificationReason = summary.NotificationReason
	out.Events = append(out.Events, summary.Events...)
	out.Unchecked = appendDistinct(out.Unchecked, summary.Unchecked)
	out.Facts = append(out.Facts, summary.Facts...)
	out.ReportMarkdown = summary.ReportMarkdown
	return nil
}
