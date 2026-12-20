package connector

import (
	"context"
	"time"
)

type DraftCheck struct {
	Status    string `json:"status"`
	Message   string `json:"message"`
	LatencyMS int64  `json:"latency_ms"`
}

// Never return the upstream response or error, which may include credentials.
func CheckDraft[T any](ctx context.Context, input T, test func(context.Context, T) error) DraftCheck {
	started := time.Now()
	err := test(ctx, input)
	result := DraftCheck{LatencyMS: time.Since(started).Milliseconds(), Status: "succeeded", Message: "连接测试通过"}
	if err != nil {
		result.Status = "failed"
		result.Message = publicMessage(err)
	}
	return result
}
