package connector

import (
	"context"

	natstool "opsseek/backend/tool/nats"
)

type NATSDraftInput = natstool.ConnectionInput

func TestNATSDraft(ctx context.Context, in NATSDraftInput) error {
	_, err := natstool.Health(ctx, in)
	return err
}
