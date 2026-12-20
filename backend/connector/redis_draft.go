package connector

import (
	"context"

	rt "opsseek/backend/tool/redis"
)

type RedisDraftInput struct {
	Host           string `json:"host"`
	Port           int    `json:"port"`
	Database       int    `json:"database"`
	Username       string `json:"username"`
	Password       string `json:"password"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

func TestRedisDraft(ctx context.Context, in RedisDraftInput) error {
	_, err := rt.Health(ctx, rt.ConnectionInput{Host: in.Host, Port: in.Port, Database: in.Database, Username: in.Username, Password: in.Password, TimeoutSeconds: in.TimeoutSeconds})
	return err
}
