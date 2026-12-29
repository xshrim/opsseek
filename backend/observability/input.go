package observability

import (
	"context"
	"strings"
	"time"

	"opsseek/backend/authorization"
)

func inputStep(ctx context.Context, id string, at time.Time, payload map[string]any) TraceStep {
	source := payloadString(payload, "source")
	meta := map[string]any{"source": source, "origin": "automatic"}
	name := "自动输入 · 工作流"
	content := payload["content"]
	switch source {
	case "diagnosis":
		name = "人工输入"
		meta["origin"] = "manual"
		meta["turn"] = payload["turn"]
	case "inspection":
		name = "自动输入 · 巡检"
		meta["trigger"] = payload["trigger"]
	case "workflow":
		if filter, ok := authorization.ResourceFilterFromContext(ctx); ok && !filter.Allows(payloadString(payload, "scope_id"), payloadString(payload, "resource_id")) {
			content = nil
		}
	}
	return TraceStep{ID: id, Kind: "user_input", Name: name, Status: "succeeded", StartedAt: &at, CompletedAt: &at, Input: safeInput(content), Metadata: meta}
}

func safeInput(value any) any {
	switch v := value.(type) {
	case string:
		return safeContentContent(v)
	case map[string]any:
		for key, item := range v {
			if sensitiveValueKey(key) {
				v[key] = "[redacted]"
			} else {
				v[key] = safeInput(item)
			}
		}
	case []any:
		for i, item := range v {
			v[i] = safeInput(item)
		}
	}
	return value
}

func sensitiveValueKey(key string) bool {
	key = strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(key))
	for _, marker := range []string{"token", "password", "secret", "credential", "authorization", "apikey", "privatekey", "accesskey", "cookie"} {
		if strings.Contains(key, marker) {
			return true
		}
	}
	return key == "key"
}
