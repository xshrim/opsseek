package connector

import (
	"context"

	mt "opsseek/backend/tool/minio"
)

type MinIODraftInput = mt.ConnectionInput

func TestMinIODraft(ctx context.Context, in MinIODraftInput) error {
	_, err := mt.Health(ctx, in)
	return err
}
