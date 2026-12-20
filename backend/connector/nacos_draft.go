package connector

import (
	"context"

	nt "opsseek/backend/tool/nacos"
)

type NacosDraftInput struct {
	Host           string `json:"host"`
	Port           int    `json:"port"`
	Scheme         string `json:"scheme"`
	ContextPath    string `json:"context_path"`
	Username       string `json:"username"`
	Password       string `json:"password"`
	AccessToken    string `json:"access_token"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

func TestNacosDraft(ctx context.Context, in NacosDraftInput) error {
	_, err := nt.Health(ctx, nt.ConnectionInput{Host: in.Host, Port: in.Port, Scheme: in.Scheme, ContextPath: in.ContextPath, Username: in.Username, Password: in.Password, AccessToken: in.AccessToken, TimeoutSeconds: in.TimeoutSeconds})
	return err
}
