package nats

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

	gnats "github.com/nats-io/nats.go"
)

type ConnectionInput struct {
	TLSCA          string `json:"tls_ca,omitempty"`
	TLSCert        string `json:"tls_cert,omitempty"`
	TLSKey         string `json:"tls_key,omitempty"`
	URL            string `json:"url,omitempty"`
	MonitoringURL  string `json:"monitoring_url,omitempty"`
	Username       string `json:"username,omitempty"`
	Password       string `json:"password,omitempty"`
	Token          string `json:"token,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	TLSInsecure    bool   `json:"tls_insecure,omitempty"`
}

type ToolInfo struct{ Name, Description string }

var tools = []ToolInfo{
	{"nats_health", "检查 NATS 服务连通性、服务器身份和 JetStream 可用性。"},
	{"nats_server_info", "读取 NATS 当前连接服务器、集群与发现节点信息。"},
	{"nats_connections", "通过可选监控端点读取 NATS 客户端连接摘要。"},
	{"nats_jetstream_status", "读取当前账户的 JetStream 存储、消息和消费者摘要。"},
	{"nats_streams", "列出有界数量的 JetStream Stream。"},
	{"nats_stream_info", "读取指定 JetStream Stream 的配置和状态。"},
	{"nats_consumers", "列出指定 JetStream Stream 的有界 Consumer。"},
	{"nats_consumer_info", "读取指定 JetStream Consumer 的进度和积压状态。"},
}

func ListTools() []ToolInfo { return append([]ToolInfo(nil), tools...) }

func InputSchema(extra map[string]any) map[string]any {
	properties := map[string]any{
		"url":             map[string]any{"type": "string", "description": "NATS 服务地址，使用 nats:// 或 tls://。"},
		"monitoring_url":  map[string]any{"type": "string", "format": "uri", "description": "可选 NATS HTTP 监控端点，例如 http://nats:8222。"},
		"username":        map[string]any{"type": "string", "description": "可选 NATS 用户名。"},
		"password":        map[string]any{"type": "string", "description": "可选 NATS 密码。"},
		"token":           map[string]any{"type": "string", "description": "可选 NATS 认证 Token；配置后优先于用户名和密码。"},
		"timeout_seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 300, "description": "连接和监控请求超时时间，单位秒。"},
		"tls_insecure":    map[string]any{"type": "boolean", "description": "仅在验证自签名 TLS 证书有明确需要时设为 true。"},
	}
	for _, key := range []string{"tls_ca", "tls_cert", "tls_key"} {
		properties[key] = map[string]any{"type": "string"}
	}
	for key, value := range extra {
		properties[key] = value
	}
	return map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
}

func timeout(in ConnectionInput) time.Duration {
	if in.TimeoutSeconds > 0 {
		return time.Duration(in.TimeoutSeconds) * time.Second
	}
	return 10 * time.Second
}

func connect(in ConnectionInput) (*gnats.Conn, error) {
	raw := strings.TrimSpace(in.URL)
	if raw == "" {
		return nil, errors.New("url is required")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "nats" && parsed.Scheme != "tls") {
		return nil, errors.New("url must be an absolute nats:// or tls:// URL")
	}
	options := []gnats.Option{gnats.Timeout(timeout(in)), gnats.Name("opsseek-nats-resource")}
	if strings.TrimSpace(in.Token) != "" {
		options = append(options, gnats.Token(strings.TrimSpace(in.Token)))
	} else if strings.TrimSpace(in.Username) != "" {
		options = append(options, gnats.UserInfo(strings.TrimSpace(in.Username), in.Password))
	}
	tlsEnabled := in.TLSInsecure || strings.TrimSpace(in.TLSCA) != "" || strings.TrimSpace(in.TLSCert) != "" || strings.TrimSpace(in.TLSKey) != ""
	if tlsEnabled {
		tlsConfig, err := natsTLSConfig(in)
		if err != nil {
			return nil, err
		}
		options = append(options, gnats.Secure(tlsConfig))
	}
	return gnats.Connect(raw, options...)
}

func natsTLSConfig(in ConnectionInput) (*tls.Config, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: in.TLSInsecure}
	if strings.TrimSpace(in.TLSCA) != "" {
		ca, err := natsTLSMaterial([]byte(in.TLSCA))
		if err != nil {
			return nil, fmt.Errorf("decode NATS CA certificate: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			return nil, errors.New("NATS CA certificate is not valid PEM")
		}
		config.RootCAs = pool
	}
	certText, keyText := strings.TrimSpace(in.TLSCert), strings.TrimSpace(in.TLSKey)
	if certText == "" && keyText == "" {
		return config, nil
	}
	if certText == "" || keyText == "" {
		return nil, errors.New("NATS client certificate and key must be provided together")
	}
	cert, err := natsTLSMaterial([]byte(certText))
	if err != nil {
		return nil, fmt.Errorf("decode NATS client certificate: %w", err)
	}
	key, err := natsTLSMaterial([]byte(keyText))
	if err != nil {
		return nil, fmt.Errorf("decode NATS client key: %w", err)
	}
	clientCert, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return nil, fmt.Errorf("parse NATS client certificate: %w", err)
	}
	config.Certificates = []tls.Certificate{clientCert}
	return config, nil
}

func natsTLSMaterial(raw []byte) ([]byte, error) {
	value := bytes.TrimSpace(raw)
	if bytes.Contains(value, []byte("-----BEGIN")) {
		return value, nil
	}
	return base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(value)), ""))
}

func withJetStream(ctx context.Context, in ConnectionInput, fn func(*gnats.Conn, gnats.JetStreamContext) (any, error)) (any, error) {
	nc, err := connect(in)
	if err != nil {
		return nil, err
	}
	defer nc.Close()
	js, err := nc.JetStream(gnats.Context(ctx))
	if err != nil {
		return nil, err
	}
	return fn(nc, js)
}

func Health(ctx context.Context, in ConnectionInput) (map[string]any, error) {
	nc, err := connect(in)
	if err != nil {
		return nil, err
	}
	defer nc.Close()
	result := map[string]any{
		"status": "ok", "server_id": nc.ConnectedServerId(), "connected_url": nc.ConnectedUrl(),
	}
	js, err := nc.JetStream(gnats.Context(ctx))
	if err != nil {
		result["jetstream"] = map[string]any{"available": false, "reason": err.Error()}
		return result, nil
	}
	info, err := js.AccountInfo(gnats.Context(ctx))
	if err != nil {
		result["jetstream"] = map[string]any{"available": false, "reason": err.Error()}
		return result, nil
	}
	result["jetstream"] = map[string]any{"available": true, "streams": info.Streams, "consumers": info.Consumers, "memory_bytes": info.Memory, "storage_bytes": info.Store}
	return result, nil
}

func ServerInfo(_ context.Context, in ConnectionInput) (map[string]any, error) {
	nc, err := connect(in)
	if err != nil {
		return nil, err
	}
	defer nc.Close()
	return map[string]any{
		"server_id": nc.ConnectedServerId(), "connected_url": nc.ConnectedUrl(), "discovered_servers": nc.DiscoveredServers(), "known_servers": nc.Servers(), "stats": nc.Stats(),
	}, nil
}

func JetStreamStatus(ctx context.Context, in ConnectionInput) (any, error) {
	return withJetStream(ctx, in, func(_ *gnats.Conn, js gnats.JetStreamContext) (any, error) { return js.AccountInfo(gnats.Context(ctx)) })
}

func Streams(ctx context.Context, in ConnectionInput, limit int) ([]string, error) {
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	value, err := withJetStream(ctx, in, func(_ *gnats.Conn, js gnats.JetStreamContext) (any, error) {
		items := make([]string, 0, limit)
		for name := range js.StreamNames(gnats.Context(ctx)) {
			items = append(items, name)
			if len(items) >= limit {
				break
			}
		}
		return items, nil
	})
	if err != nil {
		return nil, err
	}
	return value.([]string), nil
}

func StreamInfo(ctx context.Context, in ConnectionInput, stream string) (any, error) {
	stream = strings.TrimSpace(stream)
	if stream == "" {
		return nil, errors.New("stream is required")
	}
	return withJetStream(ctx, in, func(_ *gnats.Conn, js gnats.JetStreamContext) (any, error) {
		return js.StreamInfo(stream, gnats.Context(ctx))
	})
}

func Consumers(ctx context.Context, in ConnectionInput, stream string, limit int) ([]string, error) {
	stream = strings.TrimSpace(stream)
	if stream == "" {
		return nil, errors.New("stream is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	value, err := withJetStream(ctx, in, func(_ *gnats.Conn, js gnats.JetStreamContext) (any, error) {
		items := make([]string, 0, limit)
		for name := range js.ConsumerNames(stream, gnats.Context(ctx)) {
			items = append(items, name)
			if len(items) >= limit {
				break
			}
		}
		return items, nil
	})
	if err != nil {
		return nil, err
	}
	return value.([]string), nil
}

func ConsumerInfo(ctx context.Context, in ConnectionInput, stream, consumer string) (any, error) {
	stream, consumer = strings.TrimSpace(stream), strings.TrimSpace(consumer)
	if stream == "" || consumer == "" {
		return nil, errors.New("stream and consumer are required")
	}
	return withJetStream(ctx, in, func(_ *gnats.Conn, js gnats.JetStreamContext) (any, error) {
		return js.ConsumerInfo(stream, consumer, gnats.Context(ctx))
	})
}

func Connections(ctx context.Context, in ConnectionInput) (any, error) {
	base := strings.TrimRight(normalizeHTTPURL(in.MonitoringURL), "/")
	if base == "" {
		return nil, errors.New("monitoring_url is required for nats_connections")
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, errors.New("monitoring_url must be an absolute HTTP or HTTPS URL")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/connz?limit=100", nil)
	if err != nil {
		return nil, err
	}
	tlsConfig, err := natsTLSConfig(in)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: timeout(in), Transport: &http.Transport{TLSClientConfig: tlsConfig}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("NATS monitoring endpoint returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var output any
	if err := json.Unmarshal(body, &output); err != nil {
		return nil, err
	}
	return output, nil
}

func normalizeHTTPURL(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || strings.Contains(trimmed, "://") {
		return trimmed
	}
	return "http://" + trimmed
}
