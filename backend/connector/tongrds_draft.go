package connector

import (
	"context"

	tt "opsseek/backend/tool/tongrds"
)

type TongRDSDraftInput = tt.ConnectionInput

func TestTongRDSDraft(ctx context.Context, in TongRDSDraftInput) error {
	_, err := tt.Health(ctx, in)
	return err
}
