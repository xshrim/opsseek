package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/health"
	"opsseek/backend/identity"
	"opsseek/backend/pagination"
)

type stubAuthorizationService struct {
	filter authorization.ScopeFilter
}

type stubAuditQueryService struct{}

func (stubAuditQueryService) List(context.Context, []string, int, *pagination.Position) ([]audit.Event, error) {
	return []audit.Event{}, nil
}

func (s *stubAuthorizationService) ScopeFilter(context.Context, authorization.Subject, authorization.Permission) (authorization.ScopeFilter, error) {
	return s.filter, nil
}

func (s *stubAuthorizationService) ResourceFilter(context.Context, authorization.Subject, authorization.Permission) (authorization.ResourceFilter, error) {
	return authorization.ResourceFilter{SubjectID: s.filter.SubjectID, Permission: s.filter.Permission, ScopeIDs: s.filter.ScopeIDs}, nil
}

func newAuthorizedTestRouter(filter authorization.ScopeFilter) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	identityStub := &stubIdentityService{user: identity.User{ID: handlerTestUUID, Status: identity.StatusActive}}
	return NewRouter(logger, health.NewService("test-api", time.Second, nil), testBuild, Options{
		BasePath:      "/test",
		Identity:      identityStub,
		Authorization: &stubAuthorizationService{filter: filter},
	}, &stubOrganizationService{}, nil)
}

func TestAuthorizationMiddlewareRejectsEmptyScopeFilter(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/test/api/v1/teams/", nil)
	request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
	response := httptest.NewRecorder()

	newAuthorizedTestRouter(authorization.ScopeFilter{Permission: authorization.OrganizationRead}).ServeHTTP(response, request)

	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), `"code":"E0017"`) {
		t.Fatalf("authorization response = %d %s", response.Code, response.Body.String())
	}
}

type inspectionGrants struct{ stubAuthorizationService }

func (inspectionGrants) ResourceFilter(_ context.Context, subject authorization.Subject, p authorization.Permission) (authorization.ResourceFilter, error) {
	scopes := []string{"execute-only", "both"}
	if p == authorization.InspectionManage {
		scopes = []string{"manage-only", "both"}
	}
	return authorization.ResourceFilter{SubjectID: subject.UserID, Permission: p, ScopeIDs: scopes}, nil
}
func TestInspectionDebugRequiresBothGrantsInSameScope(t *testing.T) {
	h := authorizationHandler{service: &inspectionGrants{}}
	req := httptest.NewRequest("POST", "/inspection-tasks/debug", nil)
	req = req.WithContext(context.WithValue(req.Context(), authenticatedUserContextKey{}, identity.User{ID: "operator"}))
	w := httptest.NewRecorder()
	handler := h.requirePermission(authorization.InspectionManage)(h.requirePermission(authorization.InspectionExecute)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, ok := authorization.ScopeFilterFromContext(r.Context())
		if !ok || len(f.ScopeIDs) != 1 || !f.Allows("both") {
			t.Errorf("debug grants: %+v", f)
		}
		w.WriteHeader(http.StatusNoContent)
	})))
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("status %d", w.Code)
	}
}

func TestAuthenticatedRoutesFailClosedWithoutAuthorizationService(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := NewRouter(logger, health.NewService("test-api", time.Second, nil), testBuild, Options{
		BasePath: "/test",
		Identity: &stubIdentityService{user: identity.User{ID: handlerTestUUID, Status: identity.StatusActive}},
	}, &stubOrganizationService{}, nil)
	request := httptest.NewRequest(http.MethodGet, "/test/api/v1/teams/", nil)
	request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), `"code":"E0003"`) {
		t.Fatalf("authorization-misconfigured response = %d %s", response.Code, response.Body.String())
	}
}

func TestAuthorizationMiddlewarePassesScopeFilterToOrganization(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/test/api/v1/teams/", nil)
	request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
	response := httptest.NewRecorder()

	newAuthorizedTestRouter(authorization.ScopeFilter{Permission: authorization.OrganizationRead, ScopeIDs: []string{handlerTestUUID}}).ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("authorized organization response = %d %s", response.Code, response.Body.String())
	}
}

func TestAuditRouteRequiresAuthenticationBeforeAuthorization(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := NewRouter(logger, health.NewService("test-api", time.Second, nil), testBuild, Options{
		BasePath:      "/test",
		Identity:      &stubIdentityService{authenticateError: identity.ErrInvalidSession},
		Authorization: &stubAuthorizationService{filter: authorization.ScopeFilter{ScopeIDs: []string{handlerTestUUID}}},
		AuditLog:      stubAuditQueryService{},
	}, nil, nil)
	request := httptest.NewRequest(http.MethodGet, "/test/api/v1/audit-logs", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("audit route status = %d, body = %s", response.Code, response.Body.String())
	}
}
