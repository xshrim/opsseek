package connector

import (
	"context"
	"encoding/base64"

	kclient "opsseek/backend/mcpserver/kubernetes/client"
	kt "opsseek/backend/tool/kubernetes"
)

type KubernetesDraftInput struct {
	Kubeconfig    string `json:"kubeconfig,omitempty"`
	Server        string `json:"server,omitempty"`
	CA            string `json:"ca,omitempty"`
	Token         string `json:"token,omitempty"`
	ClientCert    string `json:"client_cert,omitempty"`
	ClientKey     string `json:"client_key,omitempty"`
	Context       string `json:"context,omitempty"`
	SkipTLSVerify bool   `json:"skip_tls_verify,omitempty"`
}

func TestKubernetesDraft(ctx context.Context, input KubernetesDraftInput) error {
	connection := kclient.ConnectionInput{Server: input.Server, CA: input.CA, Token: input.Token, ClientCert: input.ClientCert, ClientKey: input.ClientKey, Context: input.Context, SkipTLSVerify: input.SkipTLSVerify}
	if input.Kubeconfig != "" {
		connection.Kubeconfig = base64.StdEncoding.EncodeToString([]byte(input.Kubeconfig))
	}
	_, err := kt.ClusterInfo(ctx, connection)
	return err
}
