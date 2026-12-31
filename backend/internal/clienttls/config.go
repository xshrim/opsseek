package clienttls

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

func Config(insecure bool, secret map[string]string) (*tls.Config, error) {
	caText := strings.TrimSpace(secret["tls_ca"])
	certText := strings.TrimSpace(secret["tls_cert"])
	keyText := strings.TrimSpace(secret["tls_key"])
	if caText == "" && certText == "" && keyText == "" && !insecure {
		return nil, nil
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecure}
	if caText != "" {
		ca, err := material(caText)
		if err != nil {
			return nil, fmt.Errorf("decode TLS CA certificate: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			return nil, fmt.Errorf("parse TLS CA certificate: %w", errors.New("CA certificate is not valid PEM"))
		}
		tlsConfig.RootCAs = pool
	}
	if certText == "" && keyText == "" {
		return tlsConfig, nil
	}
	if certText == "" || keyText == "" {
		return nil, fmt.Errorf("parse TLS client certificate: %w", errors.New("client certificate and key must be provided together"))
	}
	cert, err := material(certText)
	if err != nil {
		return nil, fmt.Errorf("decode TLS client certificate: %w", err)
	}
	key, err := material(keyText)
	if err != nil {
		return nil, fmt.Errorf("decode TLS client key: %w", err)
	}
	clientCert, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return nil, fmt.Errorf("parse TLS client certificate: %w", err)
	}
	tlsConfig.Certificates = []tls.Certificate{clientCert}
	return tlsConfig, nil
}

func material(value string) ([]byte, error) {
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
