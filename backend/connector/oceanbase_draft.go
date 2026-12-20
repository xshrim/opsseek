package connector

import (
	"context"

	ot "opsseek/backend/tool/oceanbase"
)

type OceanBaseDraftInput = ot.ConnectionInput

func TestOceanBaseDraft(ctx context.Context, in OceanBaseDraftInput) error {
	_, err := ot.Health(ctx, in)
	return err
}
