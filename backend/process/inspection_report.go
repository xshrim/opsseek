package process

import (
	"encoding/json"
	"errors"
	"io"
	"strings"

	"opsseek/backend/engine"
	"opsseek/backend/inspection"
)

const inspectionSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": [
    "level",
    "content",
    "evidence",
    "knowledge",
    "reason",
    "unchecked"
  ],
  "properties": {
    "level": {
      "type": "string",
      "enum": [
        "info",
        "notice",
        "warning",
        "critical"
      ]
    },
    "evidence": {"type":"string","description":"已核实的资源证据摘要"},
    "knowledge": {"type":"string","description":"实际采用的知识摘要，无则为空字符串"},
    "reason": {"type":"string","description":"事件分级依据"},
    "content": {
      "type": "string",
      "minLength": 1
    },
    "unchecked": {
      "type": "array",
      "items": {
        "type": "string"
      }
    }
  }
}`

func cleanUnchecked(items []string) []string {
	var cleaned []string
	for _, item := range items {
		item = strings.TrimSpace(engine.InspectionText(item))
		switch strings.ToLower(strings.TrimRight(item, "。.")) {
		case "", "-", "无", "无未核实项", "暂无", "没有", "none", "null", "n/a":
			continue
		}
		cleaned = appendUnique(cleaned, item)
	}
	return cleaned
}

// encoding/json otherwise silently accepts conflicting fields, using the last value.
func uniqueFields(d *json.Decoder) bool {
	tok, err := d.Token()
	if err != nil {
		return false
	}
	switch tok {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			key, e := d.Token()
			name, ok := key.(string)
			if e != nil || !ok || seen[name] {
				return false
			}
			seen[name] = true
			if !uniqueFields(d) {
				return false
			}
		}
	case json.Delim('['):
		for d.More() {
			if !uniqueFields(d) {
				return false
			}
		}
	default:
		return true
	}
	_, err = d.Token()
	return err == nil
}

func decodeInspectionReport(raw string) (inspection.ExecutionResult, error) {
	var data struct {
		Level     string   `json:"level"`
		Content   *string  `json:"content"`
		Evidence  *string  `json:"evidence"`
		Knowledge *string  `json:"knowledge"`
		Reason    *string  `json:"reason"`
		Unchecked []string `json:"unchecked"`
	}
	var out inspection.ExecutionResult
	invalid := errors.New("巡检报告格式或等级无效")
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !uniqueFields(json.NewDecoder(strings.NewReader(raw))) || decoder.Decode(&data) != nil || decoder.Decode(new(any)) != io.EOF || data.Unchecked == nil {
		return out, invalid
	}
	if !inspection.ValidResultLevel(data.Level) {
		return out, invalid
	}
	if data.Content == nil || data.Evidence == nil || data.Knowledge == nil || data.Reason == nil {
		return out, invalid
	}
	out.Content = engine.InspectionText(*data.Content)
	out.Evidence = strings.TrimSpace(engine.InspectionText(*data.Evidence))
	out.Knowledge = strings.TrimSpace(engine.InspectionText(*data.Knowledge))
	out.Reason = strings.TrimSpace(engine.InspectionText(*data.Reason))
	out.Unchecked = cleanUnchecked(data.Unchecked)
	if strings.TrimSpace(out.Content) == "" {
		return inspection.ExecutionResult{}, invalid
	}
	out.ResultLevel = data.Level
	return out, nil
}
