// Package mcp provides a deliberately narrow wrapper over the official MCP Go
// SDK. It never implements JSON-RPC or calls a server without a resource,
// scope, tool whitelist and bounded transport.
package mcp

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	gomcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const defaultMaxResponseBytes int64 = 4 << 20
const maxResponseBytesLimit int64 = 16 << 20

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}
type Snapshot struct {
	ID               string    `json:"id,omitempty"`
	ServerResourceID string    `json:"server_resource_id,omitempty"`
	ScopeID          string    `json:"scope_id,omitempty"`
	ProtocolVersion  string    `json:"protocol_version"`
	ServerName       string    `json:"server_name"`
	ServerVersion    string    `json:"server_version"`
	Hash             string    `json:"content_hash"`
	Tools            []Tool    `json:"tools"`
	Status           string    `json:"status,omitempty"`
	ErrorMessage     string    `json:"error_message,omitempty"`
	CreatedAt        time.Time `json:"created_at,omitempty"`
	LatencyMS        int64     `json:"latency_ms,omitempty"`
	Untrusted        bool      `json:"untrusted"`
}

// Config is deliberately resource-owned. It describes only the transport and
// explicit tools available from one MCP resource; resource secrets are
// never copied into MCP snapshots.
type Config struct {
	Transport        string            `json:"transport"`
	URL              string            `json:"url"`
	ToolAllowlist    []string          `json:"tool_allowlist"`
	TimeoutSeconds   int               `json:"timeout_seconds"`
	MaxResponseBytes int64             `json:"max_response_bytes"`
	RequestHeaders   map[string]string `json:"request_headers,omitempty"`
}

// Discover uses the official SDK's initialization and tools/list calls.
func Discover(ctx context.Context, endpoint string, timeout time.Duration) (Snapshot, error) {
	return discoverWithSecurity(ctx, endpoint, timeout, false, "streamable_http", nil)
}

func DiscoverWithSecurity(ctx context.Context, endpoint string, timeout time.Duration, enhancedSecurity bool, headers ...map[string]string) (Snapshot, error) {
	return discoverWithSecurity(ctx, endpoint, timeout, enhancedSecurity, "streamable_http", firstHeaders(headers))
}

func discoverWithSecurity(ctx context.Context, endpoint string, timeout time.Duration, enhancedSecurity bool, transport string, headers map[string]string) (Snapshot, error) {
	return discoverWithSecurityTLS(ctx, endpoint, timeout, enhancedSecurity, transport, headers, nil)
}

func discoverWithSecurityTLS(ctx context.Context, endpoint string, timeout time.Duration, enhancedSecurity bool, transport string, headers map[string]string, tlsConfig *tls.Config) (Snapshot, error) {
	u, err := endpointURL(endpoint, enhancedSecurity)
	if err != nil {
		return Snapshot{}, err
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := gomcp.NewClient(&gomcp.Implementation{Name: "opsseek", Version: "t14"}, nil)
	session, err := client.Connect(ctx, clientTransport(transport, u.String(), httpClient(timeout, enhancedSecurity, headers, tlsConfig)), nil)
	if err != nil {
		return Snapshot{}, fmt.Errorf("connect MCP server: %w", err)
	}
	defer session.Close()
	result, err := session.ListTools(ctx, nil)
	if err != nil {
		return Snapshot{}, fmt.Errorf("list MCP tools: %w", err)
	}
	tools := make([]Tool, 0, len(result.Tools))
	for _, tool := range result.Tools {
		raw, _ := json.Marshal(tool.InputSchema)
		tools = append(tools, Tool{Name: tool.Name, Description: tool.Description, InputSchema: raw})
	}
	raw, _ := json.Marshal(tools)
	sum := sha256.Sum256(raw)
	init := session.InitializeResult()
	return Snapshot{ProtocolVersion: init.ProtocolVersion, ServerName: init.ServerInfo.Name, ServerVersion: init.ServerInfo.Version, Hash: hex.EncodeToString(sum[:]), Tools: tools, Untrusted: true}, nil
}

// Call invokes only a previously discovered, explicit whitelist entry and
// returns a response bounded before persistence or presentation to a model.
func Call(ctx context.Context, endpoint, name string, allowed map[string]bool, arguments map[string]any, timeout time.Duration) (json.RawMessage, error) {
	return CallBoundedWithSecurity(ctx, endpoint, name, allowed, arguments, timeout, defaultMaxResponseBytes, false)
}

func CallBounded(ctx context.Context, endpoint, name string, allowed map[string]bool, arguments map[string]any, timeout time.Duration, limit int64) (json.RawMessage, error) {
	return CallBoundedWithSecurity(ctx, endpoint, name, allowed, arguments, timeout, limit, false)
}

func CallBoundedWithSecurity(ctx context.Context, endpoint, name string, allowed map[string]bool, arguments map[string]any, timeout time.Duration, limit int64, enhancedSecurity bool, headers ...map[string]string) (json.RawMessage, error) {
	name = strings.TrimSpace(name)
	if name == "" || !allowed[name] {
		return nil, errors.New("MCP tool is not allowlisted")
	}
	normalized, err := endpointURL(endpoint, enhancedSecurity)
	if err != nil {
		return nil, err
	}
	discovered, err := discoverWithSecurity(ctx, normalized.String(), timeout, enhancedSecurity, "streamable_http", firstHeaders(headers))
	if err != nil {
		return nil, err
	}
	found := false
	for _, tool := range discovered.Tools {
		if tool.Name == name {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("MCP tool %q is not available on the server", name)
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := gomcp.NewClient(&gomcp.Implementation{Name: "opsseek", Version: "t14"}, nil)
	session, err := client.Connect(ctx, clientTransport("streamable_http", normalized.String(), httpClient(timeout, enhancedSecurity, firstHeaders(headers))), nil)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	result, err := session.CallTool(ctx, &gomcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		return nil, err
	}
	if err := toolCallError(result); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	raw = normalizeToolResult(raw)
	if limit <= 0 || limit > maxResponseBytesLimit {
		limit = defaultMaxResponseBytes
	}
	if int64(len(raw)) > limit {
		return nil, errors.New("MCP response exceeds configured size limit")
	}
	return raw, nil
}

func toolCallError(result *gomcp.CallToolResult) error {
	if result != nil && result.IsError {
		return errors.New("MCP tool reported failure")
	}
	return nil
}

// normalizeToolResult removes the protocol envelope when a tool provides
// structuredContent. The SDK also carries the same payload as JSON text in
// content[].text; returning the envelope directly makes that text appear as a
// doubly encoded string to downstream callers (for example, lots of \" and
// \\ sequences in docker_containers output).
func normalizeToolResult(raw json.RawMessage) json.RawMessage {
	var envelope struct {
		StructuredContent json.RawMessage `json:"structuredContent"`
		Content           []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return raw
	}
	if len(envelope.StructuredContent) > 0 && string(envelope.StructuredContent) != "null" && json.Valid(envelope.StructuredContent) {
		return json.RawMessage(append([]byte(nil), envelope.StructuredContent...))
	}
	if len(envelope.Content) == 1 && envelope.Content[0].Type == "text" {
		text := strings.TrimSpace(envelope.Content[0].Text)
		if json.Valid([]byte(text)) {
			return json.RawMessage([]byte(text))
		}
	}
	return raw
}

func endpointURL(value string, enhancedSecurity bool) (*url.URL, error) {
	raw := strings.TrimSpace(value)
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("MCP endpoint must be an absolute HTTP(S) URL without user info")
	}
	if enhancedSecurity {
		if u.Scheme != "https" {
			return nil, errors.New("MCP endpoint must use HTTPS when enhanced security is enabled")
		}
		host := u.Hostname()
		if host == "" || host == "localhost" {
			return nil, errors.New("MCP endpoint host is not permitted by enhanced security")
		}
		if addr, err := netip.ParseAddr(host); err == nil && !isPublicAddress(addr) {
			return nil, errors.New("MCP endpoint address is not permitted by enhanced security")
		}
	}
	return u, nil
}

func clientTransport(transport, endpoint string, client *http.Client) gomcp.Transport {
	if transport == "sse" {
		return &gomcp.SSEClientTransport{Endpoint: endpoint, HTTPClient: client}
	}
	return &gomcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: 0}
}

func firstHeaders(headers []map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	return headers[0]
}

func httpClient(timeout time.Duration, enhancedSecurity bool, headers map[string]string, tlsConfigs ...*tls.Config) *http.Client {
	var client *http.Client
	if enhancedSecurity {
		client = restrictedClient(timeout)
	} else {
		client = &http.Client{Timeout: timeout}
	}
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	if len(tlsConfigs) > 0 && tlsConfigs[0] != nil {
		if transport, ok := base.(*http.Transport); ok {
			clone := transport.Clone()
			clone.TLSClientConfig = tlsConfigs[0]
			base = clone
		}
	}
	if len(headers) > 0 {
		base = headerTransport{base: base, headers: headers}
	}
	client.Transport = base
	return client
}

func tlsConfigFromValues(ca, cert, key string, skipVerify bool) (*tls.Config, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: skipVerify} //nolint:gosec -- explicitly configured by the resource owner.
	if strings.TrimSpace(ca) != "" {
		material, err := tlsMaterial(ca)
		if err != nil {
			return nil, fmt.Errorf("read MCP CA material: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(material) {
			return nil, errors.New("MCP CA material does not contain a valid certificate")
		}
		config.RootCAs = pool
	}
	if strings.TrimSpace(cert) != "" || strings.TrimSpace(key) != "" {
		if strings.TrimSpace(cert) == "" || strings.TrimSpace(key) == "" {
			return nil, errors.New("MCP client certificate and key are required together")
		}
		certPEM, err := tlsMaterial(cert)
		if err != nil {
			return nil, fmt.Errorf("read MCP client certificate: %w", err)
		}
		keyPEM, err := tlsMaterial(key)
		if err != nil {
			return nil, fmt.Errorf("read MCP client key: %w", err)
		}
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return nil, fmt.Errorf("load MCP client certificate: %w", err)
		}
		config.Certificates = []tls.Certificate{pair}
	}
	return config, nil
}

func tlsMaterial(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	compact := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, value)
	if decoded, err := base64.StdEncoding.DecodeString(compact); err == nil {
		return decoded, nil
	}
	if strings.Contains(value, "-----BEGIN") {
		return []byte(value), nil
	}
	return nil, errors.New("value is neither Base64 nor PEM")
}

type headerTransport struct {
	base    http.RoundTripper
	headers map[string]string
}

func (t headerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	for key, value := range t.headers {
		clone.Header.Set(key, value)
	}
	return t.base.RoundTrip(clone)
}

func restrictedClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: timeout}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, errors.New("MCP endpoint has no resolved address")
		}
		for _, ip := range ips {
			if !isPublicAddress(ip) {
				return nil, errors.New("MCP endpoint resolves to a non-public address")
			}
		}
		return dialer.DialContext(ctx, network, address)
	}
	return &http.Client{Timeout: timeout, Transport: transport}
}

func isPublicAddress(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsValid() && !addr.IsLoopback() && !addr.IsPrivate() && !addr.IsLinkLocalUnicast() && !addr.IsLinkLocalMulticast() && !addr.IsUnspecified() && !addr.IsMulticast()
}
