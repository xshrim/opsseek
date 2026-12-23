package process

import (
	"encoding/json"
	"errors"
	"slices"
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
    "events"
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
    "facts": {
      "type": "array",
      "items": {
        "type": "string",
        "minLength": 1,
        "maxLength": 500
      }
    },
    "unchecked": {
      "type": "array",
      "items": {
        "type": "string"
      }
    },
    "events": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": [
          "statement",
          "level"
        ],
        "properties": {
          "statement": {
            "type": "string",
            "minLength": 1,
            "maxLength": 500
          },
          "level": {
            "type": "string",
            "enum": [
              "info",
              "notice",
              "warning",
              "critical"
            ]
          }
        }
      }
    },
    "notification_level": {
      "type": "string",
      "enum": [
        "",
        "normal",
        "notice",
        "warning",
        "critical"
      ]
    },
    "notification_content": {
      "type": "string"
    }
  }
}`

type inspectionFinding struct {
	Statement string `json:"statement"`
	Level     string `json:"level"`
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
		Level               string              `json:"level"`
		Notify              *bool               `json:"notify"`
		NotificationLevel   string              `json:"notification_level"`
		NotificationContent string              `json:"notification_content"`
		Reason              string              `json:"reason"`
		Markdown            string              `json:"report_markdown"`
		Facts               []string            `json:"facts"`
		Events              []inspectionFinding `json:"events"`
		Unchecked           []string            `json:"unchecked"`
	}
	var out inspection.ExecutionResult
	invalid := errors.New("巡检报告格式或等级无效")
	if !uniqueFields(json.NewDecoder(strings.NewReader(raw))) || json.Unmarshal([]byte(raw), &data) != nil || data.Notify == nil || strings.TrimSpace(data.Reason) == "" || strings.TrimSpace(data.Markdown) == "" || data.Events == nil {
		return out, invalid
	}
	levels := []string{"normal", "notice", "warning", "critical"}
	if !slices.Contains(levels, data.Level) || data.Level == "normal" && len(data.Unchecked) > 0 {
		return out, invalid
	}
	if data.NotificationLevel != "" && !slices.Contains(levels, data.NotificationLevel) {
		return out, invalid
	}
	if *data.Notify {
		out.NotificationLevel = data.NotificationLevel
		if out.NotificationLevel == "" {
			out.NotificationLevel = data.Level
		}
		out.NotificationContent = strings.TrimSpace(data.NotificationContent)
	}
	for _, fact := range data.Facts {
		if text := strings.TrimSpace(fact); text != "" {
			out.Facts = append(out.Facts, text)
		}
	}
	for _, e := range data.Events {
		if strings.TrimSpace(e.Statement) == "" || e.Level != "info" && (!slices.Contains(levels[1:], e.Level) || inspection.MaxResultLevel(e.Level, data.Level) != data.Level) {
			return inspection.ExecutionResult{}, invalid
		}
		out.Events = append(out.Events, inspection.EventInput{Level: e.Level, Title: strings.TrimSpace(e.Statement)})
	}
	out.Unchecked = data.Unchecked
	out.ReportMarkdown = strings.TrimSpace(data.Markdown)
	out.NotificationRequested = *data.Notify
	out.NotificationReason = data.Reason
	out.ResultLevel = data.Level
	return out, nil
}
