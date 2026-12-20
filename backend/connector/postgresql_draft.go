package connector

import (
	"context"

	pt "opsseek/backend/tool/postgresql"
)

type PostgreSQLDraftInput struct {
	Host           string `json:"host"`
	Port           int    `json:"port"`
	Database       string `json:"database"`
	Username       string `json:"username"`
	Password       string `json:"password"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

func TestPostgreSQLDraft(ctx context.Context, input PostgreSQLDraftInput) error {
	_, err := pt.Health(ctx, pt.ConnectionInput{Host: input.Host, Port: input.Port, Database: input.Database, Username: input.Username, Password: input.Password, TimeoutSeconds: input.TimeoutSeconds})
	return err
}
