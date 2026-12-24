package nacos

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
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type ConnectionInput struct {
	Host           string `json:"host,omitempty"`
	Port           int    `json:"port,omitempty"`
	Username       string `json:"username,omitempty"`
	Password       string `json:"password,omitempty"`
	AccessToken    string `json:"access_token,omitempty"`
	TLSCA          string `json:"tls_ca,omitempty"`
	TLSCert        string `json:"tls_cert,omitempty"`
	TLSKey         string `json:"tls_key,omitempty"`
	TLSInsecure    bool   `json:"tls_insecure,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}
type ServicesInput struct {
	NamespaceID string `json:"namespace_id,omitempty"`
	GroupName   string `json:"group_name,omitempty"`
	Page        int    `json:"page,omitempty"`
	PageSize    int    `json:"page_size,omitempty"`
}
type ServiceInstancesInput struct {
	ServiceName string `json:"service_name"`
	GroupName   string `json:"group_name,omitempty"`
	NamespaceID string `json:"namespace_id,omitempty"`
	HealthyOnly bool   `json:"healthy_only,omitempty"`
}
type ConfigsInput struct {
	NamespaceID string `json:"namespace_id,omitempty"`
	GroupName   string `json:"group_name,omitempty"`
	Search      string `json:"search,omitempty"`
	Page        int    `json:"page,omitempty"`
	PageSize    int    `json:"page_size,omitempty"`
}
type ConfigDetailInput struct {
	DataID      string `json:"data_id"`
	GroupName   string `json:"group_name,omitempty"`
	NamespaceID string `json:"namespace_id,omitempty"`
}
type JSONOutput struct {
	Data any `json:"data"`
}
type ToolInfo struct{ Name, Description string }

var tools = []ToolInfo{{"nacos_health", "检查 Nacos 服务状态和可用性。"}, {"nacos_server_state", "读取 Nacos 服务状态和指标。"}, {"nacos_namespaces", "列出 Nacos 命名空间。"}, {"nacos_services", "列出已注册的 Nacos 服务。"}, {"nacos_service_instances", "列出指定 Nacos 服务的实例。"}, {"nacos_configs", "列出 Nacos 配置元数据。"}, {"nacos_config_detail", "读取一项 Nacos 配置值。"}}

func ListTools() []ToolInfo { return append([]ToolInfo(nil), tools...) }
func InputSchema(extra map[string]any) map[string]any {
	p := map[string]any{"host": map[string]any{"type": "string"}, "port": map[string]any{"type": "integer", "minimum": 1, "maximum": 65535}, "username": map[string]any{"type": "string"}, "password": map[string]any{"type": "string"}, "access_token": map[string]any{"type": "string"}, "tls_insecure": map[string]any{"type": "boolean"}, "timeout_seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 300}}
	for k, v := range extra {
		p[k] = v
	}
	return map[string]any{"type": "object", "properties": p, "additionalProperties": false}
}

type Client struct {
	base     string
	http     *http.Client
	username string
	password string
	token    string
}

func New(ctx context.Context, in ConnectionInput) (*Client, error) {
	base, err := serviceEndpoint(in)
	if err != nil {
		return nil, err
	}
	timeout := 10 * time.Second
	if in.TimeoutSeconds > 0 {
		timeout = time.Duration(in.TimeoutSeconds) * time.Second
	}
	transport := &http.Transport{}
	if strings.HasPrefix(base, "https://") {
		tlsConfig, tlsErr := nacosTLSConfig(in)
		if tlsErr != nil {
			return nil, tlsErr
		}
		transport.TLSClientConfig = tlsConfig
	}
	c := &Client{base: base, http: &http.Client{Timeout: timeout, Transport: transport}, username: in.Username, password: in.Password, token: in.AccessToken}
	if c.token == "" && in.Username != "" && in.Password != "" {
		if err := c.login(ctx); err != nil {
			return nil, err
		}
	}
	return c, nil
}
func serviceEndpoint(in ConnectionInput) (string, error) {
	raw := normalizeHTTPURL(in.Host)
	if raw == "" {
		return "", errors.New("service address is required")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", errors.New("service address must be an HTTP or HTTPS endpoint")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("service address must not include credentials or query parameters")
	}
	if parsed.Port() == "" {
		port := in.Port
		if port <= 0 {
			port = 8848
		}
		parsed.Host = net.JoinHostPort(parsed.Hostname(), strconv.Itoa(port))
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	if parsed.Path == "" {
		parsed.Path = "/nacos"
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func normalizeHTTPURL(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || strings.Contains(trimmed, "://") {
		return trimmed
	}
	return "http://" + trimmed
}

func nacosTLSConfig(in ConnectionInput) (*tls.Config, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: in.TLSInsecure}
	if strings.TrimSpace(in.TLSCA) != "" {
		ca, err := nacosTLSMaterial([]byte(in.TLSCA))
		if err != nil {
			return nil, fmt.Errorf("decode Nacos CA certificate: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			return nil, errors.New("Nacos CA certificate is not valid PEM")
		}
		config.RootCAs = pool
	}
	if strings.TrimSpace(in.TLSCert) == "" && strings.TrimSpace(in.TLSKey) == "" {
		return config, nil
	}
	if strings.TrimSpace(in.TLSCert) == "" || strings.TrimSpace(in.TLSKey) == "" {
		return nil, errors.New("Nacos client certificate and key must be provided together")
	}
	cert, err := nacosTLSMaterial([]byte(in.TLSCert))
	if err != nil {
		return nil, fmt.Errorf("decode Nacos client certificate: %w", err)
	}
	key, err := nacosTLSMaterial([]byte(in.TLSKey))
	if err != nil {
		return nil, fmt.Errorf("decode Nacos client key: %w", err)
	}
	clientCert, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return nil, fmt.Errorf("parse Nacos client certificate: %w", err)
	}
	config.Certificates = []tls.Certificate{clientCert}
	return config, nil
}

func nacosTLSMaterial(raw []byte) ([]byte, error) {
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
func (c *Client) login(ctx context.Context) error {
	v := url.Values{"username": {c.username}, "password": {c.password}}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/auth/login", strings.NewReader(v.Encode()))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, e := c.http.Do(req)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("Nacos login failed: %s", strings.TrimSpace(string(b)))
	}
	var out struct {
		AccessToken string `json:"accessToken"`
	}
	if json.Unmarshal(b, &out) != nil || out.AccessToken == "" {
		return errors.New("Nacos login response did not contain accessToken")
	}
	c.token = out.AccessToken
	return nil
}
func (c *Client) get(ctx context.Context, path string, q url.Values) (any, error) {
	if q == nil {
		q = url.Values{}
	}
	if c.token != "" {
		q.Set("accessToken", c.token)
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path+"?"+q.Encode(), nil)
	if e != nil {
		return nil, e
	}
	resp, e := c.http.Do(req)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if e != nil {
		return nil, e
	}
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("Nacos API %s returned %s: %s", path, resp.Status, string(b))
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}
func (c *Client) Health(ctx context.Context) (any, error) {
	return c.get(ctx, "/v1/ns/operator/metrics", nil)
}
func (c *Client) Namespaces(ctx context.Context) (any, error) {
	return c.get(ctx, "/v1/console/namespaces", nil)
}
func (c *Client) Services(ctx context.Context, in ServicesInput) (any, error) {
	q := url.Values{"namespaceId": {in.NamespaceID}, "groupName": {in.GroupName}, "pageNo": {strconv.Itoa(page(in.Page))}, "pageSize": {strconv.Itoa(pageSize(in.PageSize))}}
	return c.get(ctx, "/v1/ns/service/list", q)
}
func (c *Client) ServiceInstances(ctx context.Context, in ServiceInstancesInput) (any, error) {
	if strings.TrimSpace(in.ServiceName) == "" {
		return nil, errors.New("service_name is required")
	}
	q := url.Values{"serviceName": {in.ServiceName}, "groupName": {in.GroupName}, "namespaceId": {in.NamespaceID}, "healthyOnly": {strconv.FormatBool(in.HealthyOnly)}}
	return c.get(ctx, "/v1/ns/instance/list", q)
}
func (c *Client) Configs(ctx context.Context, in ConfigsInput) (any, error) {
	q := url.Values{"tenant": {in.NamespaceID}, "group": {in.GroupName}, "search": {in.Search}, "pageNo": {strconv.Itoa(page(in.Page))}, "pageSize": {strconv.Itoa(pageSize(in.PageSize))}}
	return c.get(ctx, "/v1/cs/configs", q)
}
func (c *Client) ConfigDetail(ctx context.Context, in ConfigDetailInput) (any, error) {
	if strings.TrimSpace(in.DataID) == "" {
		return nil, errors.New("data_id is required")
	}
	q := url.Values{"dataId": {in.DataID}, "group": {in.GroupName}, "tenant": {in.NamespaceID}}
	return c.get(ctx, "/v1/cs/configs", q)
}
func page(v int) int {
	if v < 1 {
		return 1
	}
	if v > 1000 {
		return 1000
	}
	return v
}
func pageSize(v int) int {
	if v < 1 {
		return 100
	}
	if v > 100 {
		return 100
	}
	return v
}
func Health(ctx context.Context, in ConnectionInput) (JSONOutput, error) {
	c, e := New(ctx, in)
	if e != nil {
		return JSONOutput{}, e
	}
	v, e := c.Health(ctx)
	return JSONOutput{Data: v}, e
}
func Namespaces(ctx context.Context, in ConnectionInput) (JSONOutput, error) {
	c, e := New(ctx, in)
	if e != nil {
		return JSONOutput{}, e
	}
	v, e := c.Namespaces(ctx)
	return JSONOutput{Data: v}, e
}
func Services(ctx context.Context, in ConnectionInput, i ServicesInput) (JSONOutput, error) {
	c, e := New(ctx, in)
	if e != nil {
		return JSONOutput{}, e
	}
	v, e := c.Services(ctx, i)
	return JSONOutput{Data: v}, e
}
func ServiceInstances(ctx context.Context, in ConnectionInput, i ServiceInstancesInput) (JSONOutput, error) {
	c, e := New(ctx, in)
	if e != nil {
		return JSONOutput{}, e
	}
	v, e := c.ServiceInstances(ctx, i)
	return JSONOutput{Data: v}, e
}
func Configs(ctx context.Context, in ConnectionInput, i ConfigsInput) (JSONOutput, error) {
	c, e := New(ctx, in)
	if e != nil {
		return JSONOutput{}, e
	}
	v, e := c.Configs(ctx, i)
	return JSONOutput{Data: v}, e
}
func ConfigDetail(ctx context.Context, in ConnectionInput, i ConfigDetailInput) (JSONOutput, error) {
	c, e := New(ctx, in)
	if e != nil {
		return JSONOutput{}, e
	}
	v, e := c.ConfigDetail(ctx, i)
	return JSONOutput{Data: v}, e
}
