package connector

import (
	"context"
	mt "opsseek/backend/tool/mongodb"
	"time"
)

type MongoDBDraftInput struct{ mt.ConnectionInput }
type MongoDBDraftCheck struct {
	Status    string `json:"status"`
	Message   string `json:"message"`
	LatencyMS int64  `json:"latency_ms"`
}

func TestMongoDBDraft(ctx context.Context, in MongoDBDraftInput) error {
	_, err := mt.Health(ctx, in.ConnectionInput)
	return err
}

func (s *Service) TestMongoDBDraft(ctx context.Context, in MongoDBDraftInput) (MongoDBDraftCheck, error) {
	started := time.Now()
	out := MongoDBDraftCheck{Status: "failed"}
	_, err := mt.Health(ctx, in.ConnectionInput)
	out.LatencyMS = time.Since(started).Milliseconds()
	if err != nil {
		out.Message = publicMessage(err)
		return out, nil
	}
	out.Status = "succeeded"
	out.Message = "MongoDB 连接测试通过"
	return out, nil
}
