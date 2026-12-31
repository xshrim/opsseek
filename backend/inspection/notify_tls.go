package inspection

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func newNotificationTLSClient(cfg *tls.Config) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = cfg
	return &http.Client{Transport: tr, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// These notify adapters construct their own client. Use their HTTP protocols
// directly for custom TLS so that credentials never affect another channel.
func sendTLSNotification(ctx context.Context, client *http.Client, kind string, c map[string]string, subject, message string) error {
	method := http.MethodPost
	var endpoint string
	var payload any
	headers := http.Header{"Content-Type": {"application/json"}}
	switch kind {
	case "bark":
		endpoint = strings.TrimRight(c["server_url"], "/") + "/push"
		payload = map[string]string{"device_key": c["device_key"], "title": subject, "body": message, "sound": "alarm.caf"}
	case "lark":
		endpoint = c["webhook_url"]
		content := map[string]any{"title": subject, "content": [][]map[string]string{{{"tag": "text", "text": message}}}}
		payload = map[string]any{"msg_type": "post", "content": map[string]any{"post": map[string]any{"zh_cn": content}}}
	case "matrix":
		method = http.MethodPut
		txn := c["__delivery_id"]
		if txn == "" {
			txn = rand.Text()
		}
		endpoint = strings.TrimRight(c["home_server"], "/") + "/_matrix/client/v3/rooms/" + url.PathEscape(c["room_id"]) + "/send/m.room.message/" + url.PathEscape(txn)
		headers.Set("Authorization", "Bearer "+c["access_token"])
		payload = map[string]string{"msgtype": "m.text", "body": message}
	case "rocketchat":
		endpoint = strings.TrimRight(c["server_url"], "/") + "/api/v1/chat.postMessage"
		headers.Set("X-Auth-Token", c["token"])
		headers.Set("X-User-Id", c["user_id"])
		payload = map[string]string{"channel": c["channel"], "text": subject + "\n" + message}
	default:
		return errors.New("unsupported TLS notification provider")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid notification service URL")
	}
	req.Header = headers
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("notification HTTPS request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &WebhookError{Status: resp.StatusCode, RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())}
	}
	var result struct {
		Code       *int   `json:"code"`
		StatusCode *int   `json:"StatusCode"`
		Success    bool   `json:"success"`
		EventID    string `json:"event_id"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return errors.New("invalid notification response")
	}
	switch kind {
	case "bark":
		if result.Code != nil && *result.Code == 200 {
			return nil
		}
	case "lark":
		if result.Code != nil && *result.Code == 0 || result.Code == nil && result.StatusCode != nil && *result.StatusCode == 0 {
			return nil
		}
	case "matrix":
		if result.EventID != "" {
			return nil
		}
	case "rocketchat":
		if result.Success {
			return nil
		}
	}
	return errors.New("notification rejected by provider")
}
