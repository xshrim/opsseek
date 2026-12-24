package connector

import (
	"context"

	nt "opsseek/backend/tool/nacos"
)

type NacosDraftInput struct {
	Host           string `json:"host"`
	Port           int    `json:"port"`
	Username       string `json:"username"`
	Password       string `json:"password"`
	AccessToken    string `json:"access_token"`
	TLSCA          string `json:"tls_ca"`
	TLSCert        string `json:"tls_cert"`
	TLSKey         string `json:"tls_key"`
	TLSInsecure    bool   `json:"tls_insecure"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

func TestNacosDraft(ctx context.Context, in NacosDraftInput) error {
	_, err := nt.Health(ctx, nt.ConnectionInput{Host: in.Host, Port: in.Port, Username: in.Username, Password: in.Password, AccessToken: in.AccessToken, TLSCA: in.TLSCA, TLSCert: in.TLSCert, TLSKey: in.TLSKey, TLSInsecure: in.TLSInsecure, TimeoutSeconds: in.TimeoutSeconds})
	return err
}
