package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/inspection"
)

type notificationRetryStub struct {
	inspectionService
	calls  int
	events []audit.Event
}

func (s *notificationRetryStub) Record(_ context.Context, event audit.Event) error {
	s.events = append(s.events, event)
	return nil
}

func (s *notificationRetryStub) RetryNotification(ctx context.Context, scope, id string, attempt int) error {
	s.calls++
	retry, _ := authorization.ScopeFilterFromContext(ctx)
	read, _ := authorization.CapabilityFilterFromContext(ctx, authorization.NotificationDeliveryRead)
	if retry.Permission != authorization.NotificationRetry || !retry.Allows(scope) || !read.Allows(scope) || id != "delivery" || attempt != 3 {
		return authorization.ErrForbidden
	}
	return nil
}

func (s *notificationRetryStub) RedispatchNotification(ctx context.Context, scope, id string) error {
	primary, _ := authorization.ScopeFilterFromContext(ctx)
	read, _ := authorization.CapabilityFilterFromContext(ctx, authorization.NotificationDeliveryRead)
	retry, _ := authorization.CapabilityFilterFromContext(ctx, authorization.NotificationRetry)
	if primary.Permission != authorization.InspectionManage || !primary.Allows(scope) || !read.Allows(scope) || !retry.Allows(scope) || id != "run" {
		return authorization.ErrForbidden
	}
	return nil
}

type eventGrants struct{ selectiveUseAuthorization }

func (g eventGrants) ResourceFilter(ctx context.Context, s authorization.Subject, p authorization.Permission) (authorization.ResourceFilter, error) {
	f, err := g.ScopeFilter(ctx, s, p)
	return authorization.ResourceFilter(f), err
}

func TestNotificationAccessAndRetryAudit(t *testing.T) {
	grants := eventGrants{selectiveUseAuthorization{allowed: map[authorization.Permission]bool{authorization.NotificationDeliveryRead: true}}}
	svc := &notificationRetryStub{}
	router := chi.NewRouter()
	registerInspectionRoutes(router, svc, svc, authorizationHandler{service: grants}.requirePermission, grants)
	send := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req.WithContext(context.WithValue(t.Context(), authenticatedUserContextKey{}, testDiagnosisHTTPUser)))
		return resp
	}
	response := send("GET", "/notification-access", "")
	var scopes map[authorization.Permission][]string
	if err := json.Unmarshal(response.Body.Bytes(), &scopes); err != nil || len(scopes) != 7 || len(scopes[authorization.NotificationDeliveryRead]) != 1 || len(scopes[authorization.NotificationRetry]) != 0 {
		t.Fatalf("access response %s", response.Body.String())
	}
	retry := func() int {
		return send("POST", "/notification-deliveries/delivery/retry", `{"scope_id":"scope-1","attempt":3}`).Code
	}
	if status := retry(); status != http.StatusForbidden || svc.calls != 0 {
		t.Fatalf("unexpected retry %d", status)
	}
	grants.allowed[authorization.NotificationRetry] = true
	if status := retry(); status != http.StatusAccepted || svc.calls != 1 || len(svc.events) != 1 {
		t.Fatalf("retry %d calls=%d events=%d", status, svc.calls, len(svc.events))
	}
	event := svc.events[0]
	if event.ActorUserID != testDiagnosisHTTPUser.ID || event.ScopeID != "scope-1" || event.TargetID != "delivery" || event.Action != "notification.delivery.retry" {
		t.Fatal(event)
	}
	dispatch := func() int { return send("POST", "/inspection-events/run/redispatch", `{"scope_id":"scope-1"}`).Code }
	if dispatch() != http.StatusForbidden {
		t.Fatal("missing inspection permission")
	}
	grants.allowed[authorization.InspectionManage] = true
	if dispatch() != http.StatusAccepted || len(svc.events) != 2 || svc.events[1].Action != "notification.dispatch.retry" || svc.events[1].TargetID != "run" {
		t.Fatal("missing dispatch audit")
	}
}

func (s *notificationRetryStub) TestChannelDraft(ctx context.Context, draft inspection.NotificationChannelDraft) error {
	scope, kind, config := draft.ScopeID, draft.Kind, draft.Config
	test, _ := authorization.ScopeFilterFromContext(ctx)
	manage, _ := authorization.CapabilityFilterFromContext(ctx, authorization.NotificationChannelManage)
	if test.Permission != authorization.NotificationTest || !test.Allows(scope) || !manage.Allows(scope) || kind != "webhook" || config["url"] != "https://example.invalid/secret" {
		return authorization.ErrForbidden
	}
	s.calls++
	return nil
}

func TestNotificationDraftRouteAndAudit(t *testing.T) {
	grants := selectiveUseAuthorization{allowed: map[authorization.Permission]bool{authorization.NotificationChannelManage: true}}
	svc := &notificationRetryStub{}
	router := chi.NewRouter()
	registerInspectionRoutes(router, svc, svc, authorizationHandler{service: grants}.requirePermission, grants)
	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/notification-channels/test", strings.NewReader(`{"scope_id":"scope-1","kind":"webhook","config":{"url":"https://example.invalid/secret"}}`))
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req.WithContext(context.WithValue(t.Context(), authenticatedUserContextKey{}, testDiagnosisHTTPUser)))
		return resp
	}
	if request().Code != http.StatusForbidden || svc.calls != 0 || len(svc.events) != 0 {
		t.Fatal("channel management alone must not authorize draft tests")
	}
	grants.allowed[authorization.NotificationTest] = true
	response := request()
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"sent"`) || svc.calls != 1 || len(svc.events) != 1 {
		t.Fatal(response.Body.String(), svc.calls, svc.events)
	}
	event := svc.events[0]
	if event.Action != "notification.channel.test_draft" || event.TargetID != "webhook" || event.ScopeID != "scope-1" || len(event.Details) != 0 {
		t.Fatal(event)
	}
}

type notificationRuleStub struct {
	notificationRetryStub
	rule inspection.NotificationRule
}

func (s *notificationRuleStub) CreateNotificationRule(_ context.Context, rule inspection.NotificationRule) (inspection.NotificationRule, error) {
	rule.ID = "rule"
	s.rule = rule
	return rule, nil
}

func (s *notificationRuleStub) UpdateNotificationRule(_ context.Context, id string, patch inspection.NotificationRulePatch) (inspection.NotificationRule, error) {
	if patch.ValidFrom != nil {
		s.rule.ValidFrom = *patch.ValidFrom
	}
	if patch.ValidUntil != nil {
		s.rule.ValidUntil = *patch.ValidUntil
	}
	return s.rule, nil
}

func TestNotificationRuleValidityRequests(t *testing.T) {
	grants := selectiveUseAuthorization{allowed: map[authorization.Permission]bool{
		authorization.NotificationRuleManage: true, authorization.NotificationChannelUse: true,
	}}
	svc := &notificationRuleStub{}
	router := chi.NewRouter()
	registerInspectionRoutes(router, svc, svc, authorizationHandler{service: grants}.requirePermission, grants)
	for _, tc := range []struct {
		method, path, body string
		code               int
		from, until        string
	}{
		{"POST", "/inspection-notification-rules", `{"scope_id":"scope-1","valid_from":"2099-12-01"}`, http.StatusCreated, "2099-12-01", ""},
		{"POST", "/inspection-notification-rules", `{"scope_id":"scope-1","valid_from":"2099-12-01","valid_until":"2099-12-31"}`, http.StatusCreated, "2099-12-01", "2099-12-31"},
		{"PATCH", "/inspection-notification-rules/rule", `{"scope_id":"scope-1","name":"updated"}`, http.StatusOK, "2099-12-01", "2099-12-31"},
		{"PATCH", "/inspection-notification-rules/rule", `{"scope_id":"scope-1","valid_until":""}`, http.StatusOK, "2099-12-01", ""},
		{"PATCH", "/inspection-notification-rules/rule", `{"scope_id":"scope-1","valid_from":"","valid_until":""}`, http.StatusOK, "", ""},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req.WithContext(context.WithValue(t.Context(), authenticatedUserContextKey{}, testDiagnosisHTTPUser)))
		var got inspection.NotificationRule
		if resp.Code != tc.code || json.Unmarshal(resp.Body.Bytes(), &got) != nil || got.ValidFrom != tc.from || got.ValidUntil != tc.until {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, resp.Code, resp.Body.String())
		}
	}
}
