package connector

import (
	"context"

	ot "opsseek/backend/tool/oracle"
)

type OracleDraftInput = ot.ConnectionInput

func TestOracleDraft(ctx context.Context, in OracleDraftInput) error {
	_, err := ot.Health(ctx, in)
	return err
}
