package connector

import (
	"context"

	mt "opsseek/backend/tool/mysql"
)

type MySQLDraftInput = mt.ConnectionInput

func TestMySQLDraft(ctx context.Context, in MySQLDraftInput) error {
	_, err := mt.Health(ctx, in)
	return err
}
