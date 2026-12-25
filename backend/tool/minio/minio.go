package minio

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	client "github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type ConnectionInput struct {
	Endpoint       string `json:"endpoint,omitempty"`
	AccessKey      string `json:"access_key,omitempty"`
	SecretKey      string `json:"secret_key,omitempty"`
	SessionToken   string `json:"session_token,omitempty"`
	Region         string `json:"region,omitempty"`
	TLSCA          string `json:"tls_ca,omitempty"`
	TLSCert        string `json:"tls_cert,omitempty"`
	TLSKey         string `json:"tls_key,omitempty"`
	TLSInsecure    bool   `json:"tls_insecure,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}
type ToolInfo struct{ Name, Description string }
type BucketInfo struct {
	Name         string    `json:"name"`
	CreationDate time.Time `json:"creation_date"`
}
type ObjectInfo struct {
	Key          string    `json:"key"`
	Size         int64     `json:"size"`
	LastModified time.Time `json:"last_modified"`
	ETag         string    `json:"etag,omitempty"`
	ContentType  string    `json:"content_type,omitempty"`
	VersionID    string    `json:"version_id,omitempty"`
}

var tools = []ToolInfo{
	{"minio_health", "检查 MinIO 的连接状态并返回有界的存储桶汇总。"},
	{"minio_buckets", "列出当前凭据可见的 MinIO 存储桶。"},
	{"minio_bucket_objects", "列出 MinIO 存储桶中的有界对象集合。"},
	{"minio_object_stat", "读取一个 MinIO 对象的元数据。"},
	{"minio_bucket_versioning", "读取指定存储桶的版本控制配置。"},
	{"minio_bucket_lifecycle", "读取指定存储桶的生命周期配置。"},
}

func ListTools() []ToolInfo { return append([]ToolInfo(nil), tools...) }
func InputSchema(extra map[string]any) map[string]any {
	p := map[string]any{"endpoint": map[string]any{"type": "string", "minLength": 1}, "access_key": map[string]any{"type": "string"}, "secret_key": map[string]any{"type": "string"}, "session_token": map[string]any{"type": "string"}, "region": map[string]any{"type": "string"}, "tls_insecure": map[string]any{"type": "boolean"}, "timeout_seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 300}}
	var required []string
	for _, key := range []string{"tls_ca", "tls_cert", "tls_key"} {
		p[key] = map[string]any{"type": "string"}
	}
	for k, v := range extra {
		if k == "__required" {
			if values, ok := v.([]string); ok {
				required = append(required, values...)
			}
			continue
		}
		p[k] = v
	}
	schema := map[string]any{"type": "object", "properties": p, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}
func open(ctx context.Context, in ConnectionInput) (*client.Client, error) {
	endpoint := strings.TrimSpace(in.Endpoint)
	if endpoint == "" {
		return nil, errors.New("endpoint is required")
	}
	if strings.HasPrefix(strings.ToLower(endpoint), "https://") {

		endpoint = endpoint[len("https://"):]
	} else if strings.HasPrefix(strings.ToLower(endpoint), "http://") {
		endpoint = endpoint[len("http://"):]
	}
	if strings.Contains(endpoint, "/") {
		return nil, errors.New("endpoint must not include a path")
	}
	if in.TimeoutSeconds <= 0 {
		in.TimeoutSeconds = 10
	}
	transport, err := minioTLSRoundTripper(in)
	if err != nil {
		return nil, err
	}
	c, err := client.New(endpoint, &client.Options{Creds: credentials.NewStaticV4(in.AccessKey, in.SecretKey, in.SessionToken), Secure: strings.HasPrefix(strings.ToLower(strings.TrimSpace(in.Endpoint)), "https://"), Region: in.Region, Transport: transport})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(in.TimeoutSeconds)*time.Second)
	defer cancel()
	if _, err = c.ListBuckets(ctx); err != nil {
		return nil, err
	}
	return c, nil
}

func minioTLSRoundTripper(in ConnectionInput) (http.RoundTripper, error) {
	if strings.TrimSpace(in.TLSCA) == "" && strings.TrimSpace(in.TLSCert) == "" && strings.TrimSpace(in.TLSKey) == "" && !in.TLSInsecure {
		return nil, nil
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: in.TLSInsecure} //nolint:gosec -- explicitly configured by the resource owner.
	if strings.TrimSpace(in.TLSCA) != "" {
		ca, err := tlsMaterial([]byte(in.TLSCA))
		if err != nil {
			return nil, fmt.Errorf("decode MinIO CA certificate: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			return nil, errors.New("MinIO CA certificate is not valid PEM")
		}
		config.RootCAs = pool
	}
	if strings.TrimSpace(in.TLSCert) == "" && strings.TrimSpace(in.TLSKey) == "" {
		transport, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			transport = &http.Transport{}
		} else {
			transport = transport.Clone()
		}
		transport.TLSClientConfig = config
		return transport, nil
	}
	if strings.TrimSpace(in.TLSCert) == "" || strings.TrimSpace(in.TLSKey) == "" {
		return nil, errors.New("MinIO client certificate and key must be provided together")
	}
	cert, err := tlsMaterial([]byte(in.TLSCert))
	if err != nil {
		return nil, fmt.Errorf("decode MinIO client certificate: %w", err)
	}
	key, err := tlsMaterial([]byte(in.TLSKey))
	if err != nil {
		return nil, fmt.Errorf("decode MinIO client key: %w", err)
	}
	clientCert, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return nil, fmt.Errorf("parse MinIO client certificate: %w", err)
	}
	config.Certificates = []tls.Certificate{clientCert}
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		transport = &http.Transport{}
	} else {
		transport = transport.Clone()
	}
	transport.TLSClientConfig = config
	return transport, nil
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
func withClient[T any](ctx context.Context, in ConnectionInput, fn func(context.Context, *client.Client) (T, error)) (T, error) {
	var zero T
	c, err := open(ctx, in)
	if err != nil {
		return zero, err
	}
	timeout := in.TimeoutSeconds
	if timeout <= 0 {
		timeout = 10
	}
	operationCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	return fn(operationCtx, c)
}
func buckets(ctx context.Context, in ConnectionInput) ([]BucketInfo, error) {
	return withClient(ctx, in, func(ctx context.Context, c *client.Client) ([]BucketInfo, error) {
		items, err := c.ListBuckets(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]BucketInfo, 0, len(items))
		for _, b := range items {
			out = append(out, BucketInfo{Name: b.Name, CreationDate: b.CreationDate})
		}
		return out, nil
	})
}
func Health(ctx context.Context, in ConnectionInput) (map[string]any, error) {
	started := time.Now()
	bs, err := buckets(ctx, in)
	if err != nil {
		return nil, err
	}
	return map[string]any{"status": "ok", "bucket_count": len(bs), "latency_ms": time.Since(started).Milliseconds()}, nil
}
func Buckets(ctx context.Context, in ConnectionInput) ([]BucketInfo, error) { return buckets(ctx, in) }
func BucketObjects(ctx context.Context, in ConnectionInput, bucket, prefix string, limit int) ([]ObjectInfo, error) {
	if strings.TrimSpace(bucket) == "" {
		return nil, errors.New("bucket is required")
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	return withClient(ctx, in, func(ctx context.Context, c *client.Client) ([]ObjectInfo, error) {
		ch := c.ListObjects(ctx, bucket, client.ListObjectsOptions{Prefix: prefix, Recursive: true})
		out := make([]ObjectInfo, 0, limit)
		for item := range ch {
			if item.Err != nil {
				return nil, item.Err
			}
			out = append(out, ObjectInfo{Key: item.Key, Size: item.Size, LastModified: item.LastModified, ETag: item.ETag, ContentType: item.ContentType, VersionID: item.VersionID})
			if len(out) >= limit {
				break
			}
		}
		return out, nil
	})
}
func ObjectStat(ctx context.Context, in ConnectionInput, bucket, object string) (ObjectInfo, error) {
	if strings.TrimSpace(bucket) == "" || strings.TrimSpace(object) == "" {
		return ObjectInfo{}, errors.New("bucket and object are required")
	}
	return withClient(ctx, in, func(ctx context.Context, c *client.Client) (ObjectInfo, error) {
		v, e := c.StatObject(ctx, bucket, object, client.StatObjectOptions{})
		if e != nil {
			return ObjectInfo{}, e
		}
		return ObjectInfo{Key: object, Size: v.Size, LastModified: v.LastModified, ETag: v.ETag, ContentType: v.ContentType, VersionID: v.VersionID}, nil
	})
}
func BucketVersioning(ctx context.Context, in ConnectionInput, bucket string) (any, error) {
	if strings.TrimSpace(bucket) == "" {
		return nil, errors.New("bucket is required")
	}
	return withClient(ctx, in, func(ctx context.Context, c *client.Client) (any, error) { return c.GetBucketVersioning(ctx, bucket) })
}
func BucketLifecycle(ctx context.Context, in ConnectionInput, bucket string) (any, error) {
	if strings.TrimSpace(bucket) == "" {
		return nil, errors.New("bucket is required")
	}
	return withClient(ctx, in, func(ctx context.Context, c *client.Client) (any, error) { return c.GetBucketLifecycle(ctx, bucket) })
}
func Error(op string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", op, err)
}
