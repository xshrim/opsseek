package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"

	"opsseek/backend/authorization"
)

const citationGuidance = "按需在关键数据、判断或知识内容后紧跟 [evidence:ID] 或 [knowledge:ID]，可放在句中，无需逐句或逐段引用。只引用本次执行中成功且完整的采集结果，不编造来源。信息不足时说明对判断的具体影响。"

var evidenceCitationPattern = regexp.MustCompile(`\[(evidence|knowledge):([A-Za-z0-9_-]+)\]`)

type delegatedEvidenceContextKey struct{}

// ShareDelegatedEvidence admits evidence from explicitly delegated business
// steps into the owning run. Model-provided tool payloads cannot grant access.
func ShareDelegatedEvidence(ctx context.Context, evidence []EvidenceReference) {
	if add, ok := ctx.Value(delegatedEvidenceContextKey{}).(func([]EvidenceReference)); ok {
		add(evidence)
	}
}

func evidenceReference(id string, observation ToolObservation) EvidenceReference {
	return EvidenceReference{
		ID: id, Target: observation.Target, ExecutionID: observation.ExecutionID, Type: observation.Type, Source: observation.ToolName,
		ResourceID: observation.ResourceID, KnowledgeBaseID: observation.KnowledgeBaseID,
		DocumentID: observation.DocumentID, DocumentTitle: observation.DocumentTitle, ChunkID: observation.ChunkID, SourceURI: observation.SourceURI,
		PositionStart: observation.PositionStart, PositionEnd: observation.PositionEnd, Score: observation.Score,
		ObservationID: observation.ObservationID, Status: observation.Status, CollectedAt: observation.CollectedAt,
		CallID: observation.CallID, CallSequence: observation.CallSequence, ErrorCode: observation.ErrorCode,
		Partial: observation.Result.Truncated, Summary: compactObservationText(observation.Result.Output),
	}
}

func acquisitionFailure(err error) (Status, string) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return StatusFailed, "timeout"
	case errors.Is(err, context.Canceled):
		return StatusCancelled, "cancelled"
	case errors.Is(err, ErrUnknownTarget):
		return StatusFailed, "invalid_target"
	case errors.Is(err, ErrTargetDisabled):
		return StatusFailed, "target_disabled"
	case errors.Is(err, ErrToolNotFound):
		return StatusFailed, "tool_not_found"
	case errors.Is(err, ErrToolInvalid):
		return StatusFailed, "tool_validation"
	case errors.Is(err, ErrToolDenied), errors.Is(err, authorization.ErrForbidden):
		return StatusFailed, "forbidden"
	default:
		return StatusFailed, "tool_execution"
	}
}

func saveToolEvidence(ctx context.Context, request Request, observation ToolObservation) (string, error) {
	if request.EvidenceSink == nil {
		if request.RequireEvidenceStorage {
			return "", errors.New("evidence storage is unavailable")
		}
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	id, err := request.EvidenceSink(ctx, observation)
	if err == nil && strings.TrimSpace(id) == "" {
		err = errors.New("evidence storage returned no ID")
	}
	return id, err
}

// Access depends on the observations supplied to the model, never on which
// ones it elected to cite.
func checkEvidenceAccess(ctx context.Context, request Request, result *Result) error {
	if request.EvidenceAccess != nil && len(result.Evidence) > 0 {
		permitted := request.EvidenceAccess(ctx, result.Evidence)
		for _, item := range result.Evidence {
			if !permitted[item.ID] {
				return authorization.ErrForbidden
			}
		}
	}
	return nil
}

func (r Request) supportsCitations() bool {
	return r.Purpose == PurposeInspection || r.Purpose == PurposeDiagnosis
}

func validateEvidenceOutput(ctx context.Context, request Request, result *Result) ([]string, error) {
	if err := checkEvidenceAccess(ctx, request, result); err != nil {
		return nil, err
	}
	if !request.supportsCitations() {
		return nil, nil
	}
	available := make(map[string]EvidenceReference, len(result.Evidence))
	for _, item := range result.Evidence {
		if item.Status != StatusSucceeded || item.Partial {
			result.EvidenceIncomplete = true
			continue
		}
		available[item.ID] = item
	}
	var ids []string
	seen := map[string]bool{}
	clean := func(value string) string {
		return filterConversationCitations(value, func(marker string) bool {
			match := evidenceCitationPattern.FindStringSubmatch(marker)
			if match == nil || match[0] != marker {
				return false
			}
			item, ok := available[match[2]]
			if !ok || match[1] == "knowledge" && item.KnowledgeBaseID == "" {
				return false
			}
			if !seen[item.ID] {
				seen[item.ID] = true
				ids = append(ids, item.ID)
			}
			return true
		})
	}
	if len(request.OutputSchema) > 0 || request.ResolvedExpert != nil && len(request.ResolvedExpert.OutputSchema) > 0 {
		result.Output = filterStructuredCitations(result.Output, clean)
	} else {
		result.Output = clean(result.Output)
	}
	return ids, nil
}

// Edit only string values. Re-encoding a map would hide duplicate report
// fields from the inspection validator and could change numeric precision.
func filterStructuredCitations(raw string, clean func(string) string) string {
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	var out strings.Builder
	last := 0
	var field string
	for {
		start := int(d.InputOffset())
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return raw
		}
		value, ok := token.(string)
		if !ok {
			continue
		}
		end := int(d.InputOffset())
		if strings.HasPrefix(strings.TrimSpace(raw[end:]), ":") {
			field = value
			continue
		}
		switch field {
		case "report_markdown", "reason", "notification_content", "facts", "statement", "unchecked", "inferences", "suggestions":
		default:
			continue
		}
		updated := clean(value)
		if updated == value {
			continue
		}
		start += strings.IndexByte(raw[start:end], '"')
		out.WriteString(raw[last:start])
		encoded, _ := json.Marshal(updated)
		out.Write(encoded)
		last = end
	}
	if last == 0 {
		return raw
	}
	out.WriteString(raw[last:])
	return out.String()
}
