package inspection

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"opsseek/backend/notification"
)

func TestNotificationTLSProviders(t *testing.T) {
	for kind, response := range map[string]string{"webhook": "ok", "msteams": "1", "bark": `{"code":200}`, "matrix": `{"event_id":"event"}`, "rocketchat": `{"success":true}`, "lark": `{"code":0}`} {
		t.Run(kind, func(t *testing.T) {
			received := make(chan bool, 1)
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				received <- len(r.TLS.PeerCertificates) > 0
				fmt.Fprint(w, response)
			}))
			server.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
			server.StartTLS()
			defer server.Close()
			cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
			key, err := x509.MarshalPKCS8PrivateKey(server.TLS.Certificates[0].PrivateKey)
			if err != nil {
				t.Fatal(err)
			}
			config := map[string]string{notification.TLSEndpoint(kind): server.URL, "tls_ca": base64.StdEncoding.EncodeToString(cert), "tls_cert": string(cert), "tls_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))}
			if kind == "msteams" {
				// Teams requires a Microsoft hostname. Keep its SDK validation
				// enabled and route the test client's connection to loopback.
				config["webhook_url"] = "https://outlook.office.com/webhook/test"
				cfg, err := notification.TLSConfig(kind, config)
				if err != nil {
					t.Fatal(err)
				}
				cfg.ServerName = "127.0.0.1"
				client := newNotificationTLSClient(cfg)
				defer client.CloseIdleConnections()
				transport := client.Transport.(*http.Transport)
				transport.Proxy = nil
				transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
				}
				service, err := (NotifySender{Client: client}).service(kind, config)
				if err != nil {
					t.Fatal(err)
				}
				if err := service.Send(t.Context(), "subject", "body"); err != nil {
					t.Fatal(err)
				}
			} else if err := (NotifySender{}).Send(t.Context(), kind, config, "subject", "body"); err != nil {
				t.Fatal(err)
			}
			if len(received) == 0 || !<-received {
				t.Fatal("no client certificate")
			}
			registry := notification.DefaultProviderRegistry()
			public := registry.PublicConfig(kind, config)
			if public["tls_key"] != "configured" || public["tls_ca"] != "configured" || public["tls_https"] != "true" {
				t.Fatal("unexpected public TLS state")
			}
			config["tls_key"] = "invalid"
			if _, err := notification.TLSConfig(kind, config); err == nil {
				t.Fatal("invalid private key accepted")
			}
		})
	}
}
