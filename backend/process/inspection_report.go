package process

import (
	"encoding/json"
	"errors"
	"strings"

	"opsseek/backend/inspection"
)

const inspectionSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": [
    "level",
    "notify",
    "reason",
    "report_markdown",
    "unchecked"
  ],
  "properties": {
    "level": {
      "type": "string",
      "enum": [
        "normal",
        "notice",
        "warning",
        "critical"
      ]
    },
    "notify": {
      "type": "boolean"
    },
    "reason": {
      "type": "string",
      "minLength": 1
    },
    "report_markdown": {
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
		item = strings.TrimSpace(item)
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
		Level string `json:"level"`

		Notify *bool `json:"notify"`

		Reason   string `json:"reason"`
		Markdown string `json:"report_markdown"`

		Unchecked []string `json:"unchecked"`
	}
	var out inspection.ExecutionResult
	invalid := errors.New("巡检报告格式或等级无效")
	if !uniqueFields(json.NewDecoder(strings.NewReader(raw))) || json.Unmarshal([]byte(raw), &data) != nil || data.Notify == nil || strings.TrimSpace(data.Reason) == "" || strings.TrimSpace(data.Markdown) == "" || data.Unchecked == nil {
		return out, invalid
	}
	if data.Level == "" || inspection.MaxResultLevel("", data.Level) != data.Level {
		return out, invalid
	}
	out.Unchecked = cleanUnchecked(data.Unchecked)
	out.ReportMarkdown = strings.TrimSpace(data.Markdown)
	out.NotificationRequested = *data.Notify
	out.NotificationReason = data.Reason
	out.ResultLevel = data.Level
	return out, nil
}
