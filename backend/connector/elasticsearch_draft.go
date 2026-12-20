package connector

import (
	"context"

	es "opsseek/backend/tool/elasticsearch"
)

type ElasticsearchDraftInput struct {
	URL            string `json:"url"`
	Username       string `json:"username,omitempty"`
	Password       string `json:"password,omitempty"`
	TLSInsecure    bool   `json:"tls_insecure,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

func TestElasticsearchDraft(ctx context.Context, in ElasticsearchDraftInput) error {
	c, e := es.New(es.ConnectionInput{URL: in.URL, Username: in.Username, Password: in.Password, TLSInsecure: in.TLSInsecure, TimeoutSeconds: in.TimeoutSeconds})
	if e == nil {
		_, e = c.Health(ctx)
	}
	return e
}
