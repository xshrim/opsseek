package connector

import (
	"context"

	rmq "opsseek/backend/tool/rabbitmq"
)

type RabbitMQDraftInput = rmq.ConnectionInput

func TestRabbitMQDraft(ctx context.Context, in RabbitMQDraftInput) error {
	_, err := rmq.Health(ctx, in)
	return err
}
