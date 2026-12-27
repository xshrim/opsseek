package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/diagnosis"
	"opsseek/backend/identity"
	"opsseek/backend/pagination"
)

var testDiagnosisHTTPUser = identity.User{ID: "user-1"}

func TestDiagnosisStartPassesActorAndPayload(t *testing.T) {
	service := &stubDiagnosisService{}
	handler := diagnosisHandler{service: service}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/diagnosis-sessions", strings.NewReader(`{"scope_id":"scope-1","question":"why","target_resource_ids":["resource-1"],"skill_id":"skill-1","scope_shared":true}`))
	request = request.WithContext(context.WithValue(request.Context(), authenticatedUserContextKey{}, testDiagnosisHTTPUser))
	response := httptest.NewRecorder()

	handler.start(response, request)

	if response.Code != http.StatusCreated || service.start.ActorUserID != testDiagnosisHTTPUser.ID || service.start.ScopeID != "scope-1" || service.start.SkillID != "skill-1" || len(service.start.TargetResourceIDs) != 1 || !service.start.ScopeShared {
		t.Fatalf("status=%d input=%#v body=%s", response.Code, service.start, response.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil || payload["id"] != "session-1" || payload["scope_id"] != "scope-1" {
		t.Fatalf("diagnosis session JSON payload = %#v, err=%v", payload, err)
	}
}

func TestDiagnosisEventsRejectsRunFilters(t *testing.T) {
	handler := diagnosisHandler{service: &stubDiagnosisService{}}
	for _, query := range []string{"run_id=other", "attempt=1", "run_id=other&attempt=2"} {
		request := routeRequest(http.MethodGet, "/api/v1/diagnosis-sessions/session-1/events?"+query, "session-1")
		response := httptest.NewRecorder()
		handler.events(response, request)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("query=%s status=%d", query, response.Code)
		}
	}
}

func TestDiagnosisRejectsVersionOverrides(t *testing.T) {
	for _, field := range []string{"skill_version_id", "expert_version_id", "expert_group_version_id"} {
		service := &stubDiagnosisService{}
		handler := diagnosisHandler{service: service}
		for _, action := range []http.HandlerFunc{handler.start, handler.ask} {
			request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"`+field+`":"old"}`))
			response := httptest.NewRecorder()
			action(response, request)
			if response.Code != http.StatusBadRequest || service.askCalls != 0 || service.start.ScopeID != "" {
				t.Fatalf("accepted %s: %d", field, response.Code)
			}
		}
	}
}

type selectiveUseAuthorization struct {
	allowed map[authorization.Permission]bool
}

func (s selectiveUseAuthorization) ScopeFilter(_ context.Context, _ authorization.Subject, permission authorization.Permission) (authorization.ScopeFilter, error) {
	if s.allowed[permission] {
		return authorization.ScopeFilter{Permission: permission, ScopeIDs: []string{"scope-1"}}, nil
	}
	return authorization.ScopeFilter{Permission: permission}, nil
}

func (s selectiveUseAuthorization) ResourceFilter(_ context.Context, _ authorization.Subject, permission authorization.Permission) (authorization.ResourceFilter, error) {
	return authorization.ResourceFilter{Permission: permission}, nil
}

func TestDiagnosisRejectsExplicitSelectionWithoutUsePermission(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
	}{
		{name: "skill", body: `{"scope_id":"scope-1","question":"why","skill_id":"skill-1"}`},
		{name: "expert", body: `{"scope_id":"scope-1","question":"why","expert_id":"expert-1"}`},
		{name: "expert group", body: `{"scope_id":"scope-1","question":"why","expert_group_id":"group-1"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := &stubDiagnosisService{}
			handler := diagnosisHandler{service: service, authorization: selectiveUseAuthorization{allowed: map[authorization.Permission]bool{}}}
			request := httptest.NewRequest(http.MethodPost, "/api/v1/diagnosis-sessions", strings.NewReader(test.body))
			request = request.WithContext(context.WithValue(request.Context(), authenticatedUserContextKey{}, testDiagnosisHTTPUser))
			response := httptest.NewRecorder()

			handler.start(response, request)

			if response.Code != http.StatusForbidden || service.start.Question != "" {
				t.Fatalf("response=%d input=%+v body=%s", response.Code, service.start, response.Body.String())
			}
		})
	}
}

func TestDiagnosisFollowUpRejectsExplicitSkillWithoutUsePermission(t *testing.T) {
	service := &stubDiagnosisService{snapshot: diagnosis.Snapshot{Session: diagnosis.Session{ScopeID: "scope-1"}}}
	handler := diagnosisHandler{service: service, authorization: selectiveUseAuthorization{allowed: map[authorization.Permission]bool{}}}
	request := routeRequest(http.MethodPost, "/api/v1/diagnosis-sessions/session-1/messages", "session-1")
	request.Body = io.NopCloser(strings.NewReader(`{"content":"continue","skill_id":"skill-1"}`))
	request = request.WithContext(context.WithValue(request.Context(), authenticatedUserContextKey{}, testDiagnosisHTTPUser))
	response := httptest.NewRecorder()

	handler.ask(response, request)

	if response.Code != http.StatusForbidden || service.askCalls != 0 {
		t.Fatalf("response=%d askCalls=%d body=%s", response.Code, service.askCalls, response.Body.String())
	}
}

func TestDiagnosisEventsRejectsInvalidCursor(t *testing.T) {
	handler := diagnosisHandler{service: &stubDiagnosisService{}}
	request := routeRequest(http.MethodGet, "/api/v1/diagnosis-sessions/session-1/events?after=-1", "session-1")
	response := httptest.NewRecorder()

	handler.events(response, request)

	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Last-Event-ID") {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestDiagnosisEventsStreamsOnlyEventsAfterLastEventID(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	service := &stubDiagnosisService{cancel: cancel, events: []diagnosis.Event{{ID: 4, SessionID: "session-1", Type: "phase.changed", Payload: json.RawMessage(`{"phase":"collecting"}`), CreatedAt: time.Now()}}}
	handler := diagnosisHandler{service: service}
	request := routeRequest(http.MethodGet, "/api/v1/diagnosis-sessions/session-1/events", "session-1").WithContext(ctx)
	request.Header.Set("Last-Event-ID", "3")
	response := httptest.NewRecorder()

	handler.events(response, request)

	if response.Header().Get("Content-Type") != "text/event-stream" || !strings.Contains(response.Body.String(), "id: 4\nevent: phase.changed") {
		t.Fatalf("headers=%v body=%q", response.Header(), response.Body.String())
	}
	if service.after != 3 {
		t.Fatalf("after=%d, want Last-Event-ID cursor 3", service.after)
	}
}

func routeRequest(method, path, sessionID string) *http.Request {
	request := httptest.NewRequest(method, path, nil)
	route := chi.NewRouteContext()
	route.URLParams.Add("sessionID", sessionID)
	return request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, route))
}

type stubDiagnosisService struct {
	diagnosisService
	start    diagnosis.StartInput
	snapshot diagnosis.Snapshot
	events   []diagnosis.Event
	after    int64
	cancel   context.CancelFunc
	askCalls int
}

func (*stubDiagnosisService) SubscribeEvents(context.Context, string) (<-chan struct{}, func()) {
	return nil, func() {}
}
func (s *stubDiagnosisService) Start(_ context.Context, input diagnosis.StartInput) (diagnosis.Session, error) {
	s.start = input
	return diagnosis.Session{ID: "session-1", ScopeID: input.ScopeID, Status: diagnosis.StatusQueued}, nil
}
func (s *stubDiagnosisService) Get(context.Context, string, int) (diagnosis.Snapshot, error) {
	return s.snapshot, nil
}
func (*stubDiagnosisService) List(context.Context, string, int, *pagination.Position) ([]diagnosis.Session, error) {
	return nil, nil
}
func (*stubDiagnosisService) AddTarget(context.Context, string, string) (diagnosis.Target, error) {
	return diagnosis.Target{}, nil
}
func (s *stubDiagnosisService) AskMessage(context.Context, string, diagnosis.AppendMessageInput) (diagnosis.Message, error) {
	s.askCalls++
	return diagnosis.Message{}, nil
}
func (s *stubDiagnosisService) EventsAfter(_ context.Context, _ string, after int64, limit int) ([]diagnosis.Event, error) {
	s.after = after
	if limit == 200 && s.cancel != nil {
		s.cancel()
		return s.events, nil
	}
	return s.events, nil
}

func (*stubDiagnosisService) EvidenceDetail(context.Context, string, string) (diagnosis.Evidence, error) {
	return diagnosis.Evidence{}, diagnosis.ErrNotFound
}
