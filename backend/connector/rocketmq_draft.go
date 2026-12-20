package connector

import (
	"context"

	rmq "opsseek/backend/tool/rocketmq"
)

type RocketMQDraftInput = rmq.ConnectionInput

func TestRocketMQDraft(ctx context.Context, input RocketMQDraftInput) error {
	_, err := rmq.Health(ctx, input)
	return err
}
