package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/connector"
)

func TestConnectionDraftRoutes(t *testing.T) {
	router := chi.NewRouter()
	var authorized authorization.Permission
	registerConnectorRoutes(router, &connector.Service{}, nil, func(permission authorization.Permission) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				authorized = permission
				next.ServeHTTP(w, r)
			})
		}
	})
	post := func(path string) *httptest.ResponseRecorder {
		authorized = ""
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"unexpected":true}`)))
		return w
	}
	for _, kind := range strings.Fields("docker kubernetes host postgresql redis tongrds nacos mysql mongodb oracle oceanbase rabbitmq nats kafka rocketmq elasticsearch minio") {
		w := post("/connection-tests/draft?kind=" + kind)
		if authorized != authorization.ResourceUpdate || w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid_json") {
			t.Errorf("%s permission=%s status=%d body=%s", kind, authorized, w.Code, w.Body.String())
		}
	}
	for _, query := range []string{"", "?kind=unknown", "?kind=redis&kind=mysql"} {
		w := post("/connection-tests/draft" + query)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid_request") {
			t.Errorf("%s status=%d body=%s", query, w.Code, w.Body.String())
		}
	}
	if w := post("/redis/connection-tests"); w.Code != http.StatusNotFound {
		t.Errorf("obsolete route returned %d", w.Code)
	}
}

type draftProbeStub struct {
	connector.Service
	calls int
}

func (s *draftProbeStub) TestResourceDraft(_ context.Context, _ connector.ResourceDraft) error {
	s.calls++
	return nil
}

func TestDraftProbePermissions(t *testing.T) {
	for _, tc := range []struct {
		body    string
		allowed authorization.Permission
		success bool
	}{
		{`{"kind":"Repository","form":"Git"}`, authorization.ResourceCreate, true},
		{`{"kind":"Repository","form":"Git","resource_id":"repo"}`, authorization.ResourceCreate, false},
		{`{"kind":"KnowledgeBase","form":"Direct","resource_id":"kb"}`, authorization.ResourceUpdate, true},
		{`{"kind":"KnowledgeBase","form":"Agent","resource_id":"kb"}`, authorization.ResourceUpdate, false},
	} {
		router := chi.NewRouter()
		service := &draftProbeStub{}
		registerConnectorRoutes(router, service, nil, func(permission authorization.Permission) func(http.Handler) http.Handler {
			return func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if permission != tc.allowed {
						w.WriteHeader(http.StatusForbidden)
						return
					}
					next.ServeHTTP(w, r)
				})
			}
		})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/connection-tests/resource-draft", strings.NewReader(tc.body)))
		if tc.success && (w.Code != http.StatusOK || service.calls != 1) || !tc.success && (w.Code != http.StatusForbidden || service.calls != 0) {
			t.Errorf("%s: status %d, probes %d", tc.body, w.Code, service.calls)
		}
	}
}

func TestDraftUsesTypedInputAndHidesCredentials(t *testing.T) {
	var calls int
	h := draftTest(func(ctx context.Context, input connector.RedisDraftInput) error {
		calls++
		if input.Host != "localhost" || input.Password != "private-value" {
			t.Fatal("incorrect input")
		}
		if calls == 1 {
			return errors.New("remote rejected password private-value")
		}
		return nil
	})
	for _, body := range []string{"null", `{"port":"wrong"}`, `{"host":"localhost"}{}`} {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
		if w.Code != 400 || calls != 0 {
			t.Fatalf("invalid request %q reached connector", body)
		}
	}
	for _, want := range []string{"failed", "succeeded"} {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"host":"localhost","password":"private-value"}`)))
		var result connector.DraftCheck
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Status != want || result.Message == "" || strings.Contains(w.Body.String(), "private-value") {
			t.Fatalf("invalid or unsafe %s result", want)
		}
	}
}
