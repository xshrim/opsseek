package rabbitmq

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
	TLSCA          string `json:"tls_ca,omitempty"`
	TLSCert        string `json:"tls_cert,omitempty"`
	TLSKey         string `json:"tls_key,omitempty"`
	URL            string `json:"url,omitempty"`
	Username       string `json:"username,omitempty"`
	Password       string `json:"password,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	TLSInsecure    bool   `json:"tls_insecure,omitempty"`
}
type ToolInfo struct{ Name, Description string }

var tools = []ToolInfo{{"rabbitmq_health", "检查 RabbitMQ 管理 API 健康状态并读取概览。"}, {"rabbitmq_overview", "读取 RabbitMQ 集群概览和消息总量。"}, {"rabbitmq_nodes", "列出 RabbitMQ 节点及其资源用量。"}, {"rabbitmq_queues", "列出有界的 RabbitMQ 队列和消息速率。"}, {"rabbitmq_exchanges", "列出 RabbitMQ 交换机。"}, {"rabbitmq_connections", "列出 RabbitMQ 客户端连接。"}, {"rabbitmq_channels", "列出 RabbitMQ 通道和消费者数量。"}, {"rabbitmq_consumers", "列出 RabbitMQ 消费者。"}, {"rabbitmq_vhosts", "列出 RabbitMQ 虚拟主机。"}}

func ListTools() []ToolInfo { return append([]ToolInfo(nil), tools...) }
func InputSchema(extra map[string]any) map[string]any {
	p := map[string]any{"url": map[string]any{"type": "string", "format": "uri"}, "username": map[string]any{"type": "string"}, "password": map[string]any{"type": "string"}, "timeout_seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 300}, "tls_insecure": map[string]any{"type": "boolean"}}
	for _, key := range []string{"tls_ca", "tls_cert", "tls_key"} {
		p[key] = map[string]any{"type": "string"}
	}
	for k, v := range extra {
		p[k] = v
	}
	return map[string]any{"type": "object", "properties": p, "additionalProperties": false}
}
func endpoint(in ConnectionInput) (string, error) {
	raw := normalizeHTTPURL(in.URL)
	if raw == "" {
		return "", errors.New("url is required")
	}
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return "", errors.New("url must be an absolute HTTP or HTTPS URL")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(u.Path, "/api") {
		u.Path += "/api"
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func normalizeHTTPURL(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || strings.Contains(trimmed, "://") {
		return trimmed
	}
	return "http://" + trimmed
}
func client(in ConnectionInput) (*http.Client, error) {
	timeout := 10 * time.Second
	if in.TimeoutSeconds > 0 {
		timeout = time.Duration(in.TimeoutSeconds) * time.Second
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: in.TLSInsecure}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(in.URL)), "https://") {
		var err error
		tlsConfig, err = rabbitMQTLSConfig(in)
		if err != nil {
			return nil, err
		}
	}
	return &http.Client{Timeout: timeout, Transport: &http.Transport{TLSClientConfig: tlsConfig}}, nil
}

func rabbitMQTLSConfig(in ConnectionInput) (*tls.Config, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: in.TLSInsecure}
	if strings.TrimSpace(in.TLSCA) != "" {
		ca, err := rabbitMQTLSMaterial([]byte(in.TLSCA))
		if err != nil {
			return nil, fmt.Errorf("decode RabbitMQ CA certificate: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			return nil, errors.New("RabbitMQ CA certificate is not valid PEM")
		}
		config.RootCAs = pool
	}
	certText, keyText := strings.TrimSpace(in.TLSCert), strings.TrimSpace(in.TLSKey)
	if certText == "" && keyText == "" {
		return config, nil
	}
	if certText == "" || keyText == "" {
		return nil, errors.New("RabbitMQ client certificate and key must be provided together")
	}
	cert, err := rabbitMQTLSMaterial([]byte(certText))
	if err != nil {
		return nil, fmt.Errorf("decode RabbitMQ client certificate: %w", err)
	}
	key, err := rabbitMQTLSMaterial([]byte(keyText))
	if err != nil {
		return nil, fmt.Errorf("decode RabbitMQ client key: %w", err)
	}
	clientCert, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return nil, fmt.Errorf("parse RabbitMQ client certificate: %w", err)
	}
	config.Certificates = []tls.Certificate{clientCert}
	return config, nil
}

func rabbitMQTLSMaterial(raw []byte) ([]byte, error) {
	value := bytes.TrimSpace(raw)
	if bytes.Contains(value, []byte("-----BEGIN")) {
		return value, nil
	}
	return base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(value)), ""))
}
func get(ctx context.Context, in ConnectionInput, path string) (any, error) {
	base, e := endpoint(in)
	if e != nil {
		return nil, e
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, base+"/"+strings.TrimLeft(path, "/"), nil)
	if e != nil {
		return nil, e
	}
	if strings.TrimSpace(in.Username) != "" {
		req.SetBasicAuth(in.Username, in.Password)
	}
	httpClient, e := client(in)
	if e != nil {
		return nil, e
	}
	resp, e := httpClient.Do(req)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	body, e := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if e != nil {
		return nil, e
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("RabbitMQ Management API returned HTTP %d", resp.StatusCode)
	}
	var out any
	if e = json.Unmarshal(body, &out); e != nil {
		return nil, e
	}
	return out, nil
}
func Health(ctx context.Context, in ConnectionInput) (map[string]any, error) {
	v, e := get(ctx, in, "overview")
	if e != nil {
		return nil, e
	}
	return map[string]any{"status": "ok", "overview": v}, nil
}
func Overview(ctx context.Context, in ConnectionInput) (any, error) { return get(ctx, in, "overview") }
func Nodes(ctx context.Context, in ConnectionInput) (any, error)    { return get(ctx, in, "nodes") }
func Queues(ctx context.Context, in ConnectionInput) (any, error) {
	return get(ctx, in, "queues?disable_stats=true")
}
func Exchanges(ctx context.Context, in ConnectionInput) (any, error) {
	return get(ctx, in, "exchanges")
}
func Connections(ctx context.Context, in ConnectionInput) (any, error) {
	return get(ctx, in, "connections")
}
func Channels(ctx context.Context, in ConnectionInput) (any, error) { return get(ctx, in, "channels") }
func Consumers(ctx context.Context, in ConnectionInput) (any, error) {
	return get(ctx, in, "consumers")
}
func Vhosts(ctx context.Context, in ConnectionInput) (any, error) { return get(ctx, in, "vhosts") }
