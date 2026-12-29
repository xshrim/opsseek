package inspection

import (
	"errors"
	"net/http"
	"net/http/httptest"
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
			if r.Header.Get("Idempotency-Key") != "delivery" {
				t.Error("missing delivery key")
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
