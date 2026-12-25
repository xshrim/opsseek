package connector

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

type httpExecutor struct {
	client           *http.Client
	baseURL          string
	secret           map[string]string
	maxResponseBytes int64
}

func newHTTPExecutor(target Target, client *http.Client, maxResponseBytes int64, fallbackTimeout ...time.Duration) (*httpExecutor, error) {
	baseURL := configString(target.Resource.Config, "url")
	baseURL = normalizeHTTPURL(baseURL)
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return nil, connectorError(CategoryConfiguration, "parse connector URL", false, errors.New("url must be an http or https URL without embedded credentials"))
	}
	if client == nil {
		client = &http.Client{CheckRedirect: sameHostRedirect}
	}
	fallback := 8 * time.Second
	if len(fallbackTimeout) > 0 && fallbackTimeout[0] > 0 {
		fallback = fallbackTimeout[0]
	}
	timeout := resourceTimeout(target.Resource, fallback)
	configuredClient := *client
	configuredClient.Timeout = timeout
	secret := map[string]string{}
	if len(target.Secret) > 0 && (json.Unmarshal(target.Secret, &secret) != nil || secret == nil) {
		return nil, connectorError(CategoryConfiguration, "decode HTTP credential", false, errors.New("invalid HTTP credential"))
	}
	tlsConfig, err := httpTLSConfig(target.Resource.Config, secret)
	if err != nil {
		return nil, err
	}
	transport, ok := client.Transport.(*http.Transport)
	if client.Transport == nil {
		transport, ok = http.DefaultTransport.(*http.Transport)
	}
	if ok {
		cloned := transport.Clone()
		cloned.TLSHandshakeTimeout = timeout
		cloned.ResponseHeaderTimeout = timeout
		if tlsConfig != nil {
			cloned.TLSClientConfig = tlsConfig
		}
		configuredClient.Transport = cloned
	}
	return &httpExecutor{
		client: &configuredClient, baseURL: strings.TrimRight(parsed.String(), "/"),
		secret: secret, maxResponseBytes: maxResponseBytes,
	}, nil
}

func normalizeHTTPURL(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || strings.Contains(trimmed, "://") {
		return trimmed
	}
	return "http://" + trimmed
}

func httpTLSConfig(config map[string]any, secret map[string]string) (*tls.Config, error) {
	caText := strings.TrimSpace(secret["tls_ca"])
	certText := strings.TrimSpace(secret["tls_cert"])
	keyText := strings.TrimSpace(secret["tls_key"])
	insecure, _ := config["tls_insecure"].(bool)
	if caText == "" && certText == "" && keyText == "" && !insecure {
		return nil, nil
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecure}
	if caText != "" {
		ca, err := httpTLSMaterial(caText)
		if err != nil {
			return nil, connectorError(CategoryConfiguration, "decode TLS CA certificate", false, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			return nil, connectorError(CategoryConfiguration, "parse TLS CA certificate", false, errors.New("CA certificate is not valid PEM"))
		}
		tlsConfig.RootCAs = pool
	}
	if certText == "" && keyText == "" {
		return tlsConfig, nil
	}
	if certText == "" || keyText == "" {
		return nil, connectorError(CategoryConfiguration, "parse TLS client certificate", false, errors.New("client certificate and key must be provided together"))
	}
	cert, err := httpTLSMaterial(certText)
	if err != nil {
		return nil, connectorError(CategoryConfiguration, "decode TLS client certificate", false, err)
	}
	key, err := httpTLSMaterial(keyText)
	if err != nil {
		return nil, connectorError(CategoryConfiguration, "decode TLS client key", false, err)
	}
	clientCert, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return nil, connectorError(CategoryConfiguration, "parse TLS client certificate", false, err)
	}
	tlsConfig.Certificates = []tls.Certificate{clientCert}
	return tlsConfig, nil
}

func httpTLSMaterial(value string) ([]byte, error) {
	trimmed := strings.TrimSpace(value)
	if strings.Contains(trimmed, "-----BEGIN") {
		return []byte(trimmed), nil
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(trimmed), ""))
	if err != nil {
		return nil, err
	}
	return decoded, nil
}

func (e *httpExecutor) get(ctx context.Context, operation, path string, values url.Values) (json.RawMessage, error) {
	return e.request(ctx, operation, path, values, nil)
}
func (e *httpExecutor) request(ctx context.Context, operation, path string, values url.Values, payload []byte) (json.RawMessage, error) {
	endpoint := e.baseURL + "/" + strings.TrimLeft(path, "/")
	if len(values) > 0 {
		endpoint += "?" + values.Encode()
	}
	method := http.MethodGet
	if payload != nil {
		method = http.MethodPost
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, connectorError(CategoryConfiguration, operation, false, err)
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "opsseek-connector/1")
	e.authorize(request)
	response, err := e.client.Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, connectorError(CategoryTimeout, operation, true, context.DeadlineExceeded)
		}
		return nil, connectorError(CategoryUpstream, operation, true, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return nil, statusError(operation, response.StatusCode, safeHTTPErrorDetail(body))
	}
	body, err := readLimited(response.Body, e.maxResponseBytes)
	if err != nil {
		return nil, connectorError(CategoryResponseTooLarge, operation, false, err)
	}
	return json.RawMessage(bytes.Clone(body)), nil
}

func safeHTTPErrorDetail(body []byte) string {
	detail := strings.TrimSpace(string(body))
	if detail == "" {
		return ""
	}
	var envelope struct {
		Message          string          `json:"message"`
		Error            json.RawMessage `json:"error"`
		ErrorDescription string          `json:"error_description"`
		Detail           string          `json:"detail"`
		Title            string          `json:"title"`
	}
	if json.Unmarshal(body, &envelope) == nil {
		for _, value := range []string{envelope.Message, envelope.ErrorDescription, envelope.Detail, envelope.Title} {
			if strings.TrimSpace(value) != "" {
				return safeErrorDetail(errors.New(value))
			}
		}
		var errorText string
		if json.Unmarshal(envelope.Error, &errorText) == nil && strings.TrimSpace(errorText) != "" {
			return safeErrorDetail(errors.New(errorText))
		}
		var nested struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(envelope.Error, &nested) == nil && strings.TrimSpace(nested.Message) != "" {
			return safeErrorDetail(errors.New(nested.Message))
		}
		var value string
		if json.Unmarshal(body, &value) == nil && strings.TrimSpace(value) != "" {
			return safeErrorDetail(errors.New(value))
		}
		return ""
	}
	return safeErrorDetail(errors.New(detail))
}

func (e *httpExecutor) authorize(request *http.Request) {
	if token := strings.TrimSpace(e.secret["token"]); token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	} else {
		username := e.secret["username"]
		password := e.secret["password"]
		if username != "" || password != "" {
			request.SetBasicAuth(username, password)
		}
	}
	if tenant := strings.TrimSpace(e.secret["tenant_id"]); tenant != "" {
		request.Header.Set("X-Scope-OrgID", tenant)
	}
}

func readLimited(reader io.Reader, maximum int64) ([]byte, error) {
	if maximum <= 0 {
		return nil, ErrResponseTooLarge
	}
	body, err := io.ReadAll(io.LimitReader(reader, maximum+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maximum {
		return nil, ErrResponseTooLarge
	}
	return body, nil
}

func secretFields(secret []byte) map[string]string {
	fields := make(map[string]string)
	if len(secret) == 0 {
		return fields
	}
	if json.Unmarshal(secret, &fields) == nil {
		return fields
	}
	return map[string]string{}
}

func configString(config map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := config[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func sameHostRedirect(request *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	if len(via) > 0 && !strings.EqualFold(request.URL.Host, via[0].URL.Host) {
		return errors.New("cross-host redirect is not allowed")
	}
	return nil
}

func validateEnvelope(operation string, body json.RawMessage) (string, int, error) {
	var envelope struct {
		Status    string `json:"status"`
		ErrorType string `json:"errorType"`
		Error     string `json:"error"`
		Data      struct {
			ResultType string            `json:"resultType"`
			Result     []json.RawMessage `json:"result"`
			Alerts     []json.RawMessage `json:"alerts"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return "", 0, connectorError(CategoryUpstream, operation, false, fmt.Errorf("decode JSON response: %w", err))
	}
	if envelope.Status != "success" {
		return "", 0, connectorError(CategoryUpstream, operation, false, fmt.Errorf("upstream query failed with type %q", envelope.ErrorType))
	}
	count := len(envelope.Data.Result)
	if len(envelope.Data.Alerts) > 0 {
		count = len(envelope.Data.Alerts)
	}
	return envelope.Data.ResultType, count, nil
}
