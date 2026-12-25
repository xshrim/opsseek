package elasticsearch

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type ConnectionInput struct {
	URL            string `json:"url"`
	Username       string `json:"username,omitempty"`
	Password       string `json:"password,omitempty"`
	TLSCA          string `json:"tls_ca,omitempty"`
	TLSCert        string `json:"tls_cert,omitempty"`
	TLSKey         string `json:"tls_key,omitempty"`
	TLSInsecure    bool   `json:"tls_insecure,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}
type ToolInfo struct{ Name, Description string }

var tools = []ToolInfo{{"elasticsearch_health", "读取 Elasticsearch 集群健康状态。"}, {"elasticsearch_cluster_info", "读取 Elasticsearch 集群元数据。"}, {"elasticsearch_nodes", "列出 Elasticsearch 节点及其角色。"}, {"elasticsearch_indices", "列出用户索引及存储/文档指标。"}, {"elasticsearch_shards", "读取分片分配汇总。"}, {"elasticsearch_settings", "读取选定的集群设置。"}, {"elasticsearch_index_mapping", "读取指定索引的映射。"}, {"elasticsearch_query", "执行有界只读 Elasticsearch Query DSL 搜索并返回文档。"}}

func ListTools() []ToolInfo { return append([]ToolInfo(nil), tools...) }
func InputSchema(extra map[string]any) map[string]any {
	p := map[string]any{"url": map[string]any{"type": "string"}, "username": map[string]any{"type": "string"}, "password": map[string]any{"type": "string"}, "tls_insecure": map[string]any{"type": "boolean"}, "timeout_seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 300}}
	for _, key := range []string{"tls_ca", "tls_cert", "tls_key"} {
		p[key] = map[string]any{"type": "string"}
	}
	for k, v := range extra {
		p[k] = v
	}
	return map[string]any{"type": "object", "properties": p, "additionalProperties": false}
}

type Client struct {
	base               string
	http               *http.Client
	auth               bool
	username, password string
}

type QueryInput struct {
	Index  string         `json:"index"`
	Query  map[string]any `json:"query"`
	Source []string       `json:"source,omitempty"`
	Sort   []any          `json:"sort,omitempty"`
	Limit  int            `json:"limit,omitempty"`
}

type QueryOutput struct {
	Index     string           `json:"index"`
	TookMS    int              `json:"took_ms"`
	Total     any              `json:"total,omitempty"`
	Documents []map[string]any `json:"documents"`
	Truncated bool             `json:"truncated"`
}

func New(in ConnectionInput) (*Client, error) {
	base := strings.TrimRight(normalizeHTTPURL(in.URL), "/")
	if base == "" {
		return nil, errors.New("url is required")
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, errors.New("url must be an HTTP or HTTPS endpoint")
	}
	timeout := 10 * time.Second
	if in.TimeoutSeconds > 0 {
		timeout = time.Duration(in.TimeoutSeconds) * time.Second
	}
	tr := &http.Transport{}
	if strings.HasPrefix(strings.ToLower(base), "https://") {
		tlsConfig, tlsErr := elasticsearchTLSConfig(in)
		if tlsErr != nil {
			return nil, tlsErr
		}
		tr.TLSClientConfig = tlsConfig
	}
	return &Client{base: base, http: &http.Client{Timeout: timeout, Transport: tr}, auth: in.Username != "", username: in.Username, password: in.Password}, nil
}

func normalizeHTTPURL(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || strings.Contains(trimmed, "://") {
		return trimmed
	}
	return "http://" + trimmed
}

func elasticsearchTLSConfig(in ConnectionInput) (*tls.Config, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: in.TLSInsecure}
	if strings.TrimSpace(in.TLSCA) != "" {
		ca, err := tlsMaterial([]byte(in.TLSCA))
		if err != nil {
			return nil, fmt.Errorf("decode Elasticsearch CA certificate: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			return nil, errors.New("Elasticsearch CA certificate is not valid PEM")
		}
		config.RootCAs = pool
	}
	if strings.TrimSpace(in.TLSCert) == "" && strings.TrimSpace(in.TLSKey) == "" {
		return config, nil
	}
	if strings.TrimSpace(in.TLSCert) == "" || strings.TrimSpace(in.TLSKey) == "" {
		return nil, errors.New("Elasticsearch client certificate and key must be provided together")
	}
	cert, err := tlsMaterial([]byte(in.TLSCert))
	if err != nil {
		return nil, fmt.Errorf("decode Elasticsearch client certificate: %w", err)
	}
	key, err := tlsMaterial([]byte(in.TLSKey))
	if err != nil {
		return nil, fmt.Errorf("decode Elasticsearch client key: %w", err)
	}
	clientCert, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return nil, fmt.Errorf("parse Elasticsearch client certificate: %w", err)
	}
	config.Certificates = []tls.Certificate{clientCert}
	return config, nil
}

func tlsMaterial(raw []byte) ([]byte, error) {
	value := bytes.TrimSpace(raw)
	if bytes.Contains(value, []byte("-----BEGIN")) {
		return value, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(value)), ""))
	if err != nil {
		return nil, err
	}
	return decoded, nil
}
func (c *Client) get(ctx context.Context, path string) (any, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if e != nil {
		return nil, e
	}
	if c.auth {
		req.SetBasicAuth(c.username, c.password)
	}
	resp, e := c.http.Do(req)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	var out any
	dec := json.NewDecoder(io.LimitReader(resp.Body, 8<<20))
	if e = dec.Decode(&out); e != nil {
		return nil, e
	}
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("Elasticsearch API %s returned %s", path, resp.Status)
	}
	return out, nil
}

func (c *Client) post(ctx context.Context, path string, body any) (any, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.auth {
		req.SetBasicAuth(c.username, c.password)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out any
	dec := json.NewDecoder(io.LimitReader(resp.Body, 8<<20))
	if err = dec.Decode(&out); err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("Elasticsearch API %s returned %s", path, resp.Status)
	}
	return out, nil
}
func (c *Client) Health(x context.Context) (any, error)      { return c.get(x, "/_cluster/health") }
func (c *Client) ClusterInfo(x context.Context) (any, error) { return c.get(x, "/") }
func (c *Client) Nodes(x context.Context) (any, error) {
	return c.get(x, "/_nodes/stats/jvm,process,os,fs,indices,transport")
}
func (c *Client) Indices(x context.Context) (any, error) {
	return c.get(x, "/_cat/indices?format=json&expand_wildcards=open")
}
func (c *Client) Shards(x context.Context) (any, error) {
	return c.get(x, "/_cluster/health?level=indices")
}
func (c *Client) Settings(x context.Context) (any, error) {
	return c.get(x, "/_cluster/settings?include_defaults=true&flat_settings=true")
}
func (c *Client) IndexMapping(x context.Context, index string) (any, error) {
	if strings.TrimSpace(index) == "" {
		return nil, errors.New("index is required")
	}
	return c.get(x, "/"+url.PathEscape(index)+"/_mapping")
}

func (c *Client) Query(ctx context.Context, input QueryInput) (QueryOutput, error) {
	if err := ValidateQueryArguments(map[string]any{"query": input.Query, "sort": input.Sort}); err != nil {
		return QueryOutput{}, err
	}
	index, err := elasticsearchIndex(input.Index)
	if err != nil {
		return QueryOutput{}, err
	}
	if len(input.Query) == 0 {
		return QueryOutput{}, errors.New("query is required")
	}
	if containsBlockedQueryFeature(input.Query) {
		return QueryOutput{}, errors.New("query must not use scripts or runtime mappings")
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	body := map[string]any{"query": input.Query, "size": limit + 1, "track_total_hits": false}
	if len(input.Source) > 0 {
		body["_source"] = input.Source
	}
	if len(input.Sort) > 0 {
		body["sort"] = input.Sort
	}
	raw, err := c.post(ctx, "/"+url.PathEscape(index)+"/_search", body)
	if err != nil {
		return QueryOutput{}, err
	}
	root, ok := raw.(map[string]any)
	if !ok {
		return QueryOutput{}, errors.New("Elasticsearch search returned an invalid response")
	}
	out := QueryOutput{Index: index, Documents: make([]map[string]any, 0, limit)}
	if took, ok := root["took"].(float64); ok {
		out.TookMS = int(took)
	}
	hits, ok := root["hits"].(map[string]any)
	if !ok {
		return out, nil
	}
	out.Total = hits["total"]
	items, _ := hits["hits"].([]any)
	usedBytes := 0
	for _, item := range items {
		document, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if len(out.Documents) >= limit {
			out.Truncated = true
			break
		}
		size, err := json.Marshal(document)
		if err != nil {
			return out, err
		}
		if usedBytes+len(size) > 256*1024 {
			out.Truncated = true
			break
		}
		usedBytes += len(size)
		out.Documents = append(out.Documents, document)
	}
	return out, nil
}

func elasticsearchIndex(value string) (string, error) {
	index := strings.TrimSpace(value)
	if index == "" {
		return "", errors.New("index is required")
	}
	if strings.ContainsAny(index, "*/,\\") || len(index) > 255 {
		return "", errors.New("index must be one concrete index name")
	}
	return index, nil
}

func containsBlockedQueryFeature(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if key == "script" || key == "script_fields" || key == "runtime_mappings" {
				return true
			}
			if containsBlockedQueryFeature(child) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if containsBlockedQueryFeature(child) {
				return true
			}
		}
	}
	return false
}

func ValidateQueryArguments(value any) error {
	if containsBlockedQueryFeature(value) {
		return errors.New("query must not use scripts or runtime mappings")
	}
	return nil
}
