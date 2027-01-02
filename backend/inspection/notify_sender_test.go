package inspection

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWebhookRetryPolicy(t *testing.T) {
	now := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		status int
		after  string
		want   time.Duration
	}{
		{429, "45", 45 * time.Second}, {503, now.Add(time.Minute).Format(http.TimeFormat), time.Minute},
		{500, "invalid", 2 * time.Second}, {408, "1", 2 * time.Second}, {400, "90", 0}, {401, "", 0},
		{429, "999999999999999999999999", 24 * time.Hour}, {425, "-1", 2 * time.Second},
	} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.Header.Get("Idempotency-Key") != "delivery" {
				t.Error("expected a POST with the delivery key")
			}
			w.Header().Set("Retry-After", tc.after)
			w.WriteHeader(tc.status)
		}))
		sender := NotifySender{Client: srv.Client(), Now: func() time.Time { return now }}
		err := sender.Send(t.Context(), "webhook", map[string]string{"url": srv.URL, "__delivery_id": "delivery"}, "test", "message")
		srv.Close()
		var response *WebhookError
		if !errors.As(err, &response) || response.Status != tc.status || notificationRetryDelay(2, err) != tc.want {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
	if notificationRetryDelay(2, errors.New("offline")) != 2*time.Second {
		t.Fatal("network delay")
	}
}

func TestWebhookSendsSignedHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Idempotency-Key") != "delivery" {
			t.Error("expected a POST with the delivery key")
		}
		body, err := io.ReadAll(r.Body)
		stamp := r.Header.Get("X-OpsSeek-Timestamp")
		if err != nil || len(body) == 0 || stamp == "" || r.Header.Get("X-OpsSeek-Signature") != signWebhook(stamp, body, []byte("test")) {
			t.Error("expected a signed webhook")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	sender := NotifySender{Client: srv.Client()}
	config := map[string]string{"url": srv.URL, "signing_secret": "test", "__delivery_id": "delivery"}
	if err := sender.Send(t.Context(), "webhook", config, "test", "message"); err != nil {
		t.Fatal(err)
	}
}

func TestWebhookTagsAndLegacyJSON(t *testing.T) {
	bodies := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		bodies <- string(body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	sender := NotifySender{Client: srv.Client()}
	config := map[string]string{"url": srv.URL, "__body_format": "plain"}
	send := func(message string) string {
		t.Helper()
		if err := sender.Send(t.Context(), "webhook", config, "title", message); err != nil {
			t.Fatal(err)
		}
		return <-bodies
	}
	raw := `{"event":"ok"}`
	if got := send(raw); got != raw {
		t.Fatal(got)
	}
	if got := send("text"); strings.Contains(got, `"tags"`) {
		t.Fatal(got)
	}
	config["__tags"] = `{"env":"prod"}`
	for _, recipient := range []string{"", "oncall"} {
		config["__recipient"] = recipient
		for _, message := range []string{"text", raw} {
			var payload struct {
				Tags       map[string]string
				Message    string
				Recipients []string
			}
			if err := json.Unmarshal([]byte(send(message)), &payload); err != nil || payload.Tags["env"] != "prod" || payload.Message != message || strings.Join(payload.Recipients, ",") != recipient {
				t.Fatal(payload, err)
			}
		}
	}
}
