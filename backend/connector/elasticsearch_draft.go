package connector

import (
	"context"

	es "opsseek/backend/tool/elasticsearch"
)

type ElasticsearchDraftInput struct {
	URL            string `json:"url"`
	Username       string `json:"username,omitempty"`
	Password       string `json:"password,omitempty"`
	TLSCA          string `json:"tls_ca,omitempty"`
	TLSCert        string `json:"tls_cert,omitempty"`
	TLSKey         string `json:"tls_key,omitempty"`
	TLSInsecure    bool   `json:"tls_insecure,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

func TestElasticsearchDraft(ctx context.Context, in ElasticsearchDraftInput) error {
	c, e := es.New(es.ConnectionInput{
		URL: in.URL, Username: in.Username, Password: in.Password,
		TLSCA: in.TLSCA, TLSCert: in.TLSCert, TLSKey: in.TLSKey,
		TLSInsecure: in.TLSInsecure, TimeoutSeconds: in.TimeoutSeconds,
	})
	if e == nil {
		_, e = c.Health(ctx)
	}
	return e
}

type elasticsearchAdapter struct{ input ElasticsearchDraftInput }

func newElasticsearchAdapter(target Target) (Adapter, error) {
	s := secretFields(target.Secret)
	c := target.Resource.Config
	return elasticsearchAdapter{ElasticsearchDraftInput{URL: configString(c, "url"), Username: s["username"], Password: s["password"], TLSCA: s["tls_ca"], TLSCert: s["tls_cert"], TLSKey: s["tls_key"], TLSInsecure: configBool(c, "tls_insecure"), TimeoutSeconds: intValue(c, "timeout_seconds")}}, nil
}
func (elasticsearchAdapter) Kind() string               { return "Elasticsearch" }
func (elasticsearchAdapter) Capabilities() []Capability { return nil }
func (a elasticsearchAdapter) Test(ctx context.Context) error {
	return TestElasticsearchDraft(ctx, a.input)
}
