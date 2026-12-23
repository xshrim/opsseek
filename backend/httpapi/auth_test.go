package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/health"
	"opsseek/backend/identity"
)

type stubIdentityService struct {
	user               identity.User
	tokens             identity.SessionTokens
	loginError         error
	loginIdentifier    string
	refreshError       error
	authenticateError  error
	authenticatedToken string
	logoutAllUserID    string
	profileInput       identity.UpdateUserInput
	preferences        identity.Preferences
	changePasswordErr  error
	changeCurrent      string
	changeNew          string
	oneTimeChangeNew   string
}

func (s *stubIdentityService) BootstrapRequired(context.Context) (bool, error) { return true, nil }
func (s *stubIdentityService) BootstrapAdmin(_ context.Context, input identity.BootstrapInput) (identity.User, error) {
	s.loginIdentifier = input.ID
	return s.user, nil
}

func (s *stubIdentityService) AuthenticateBasic(_ context.Context, identifier, _ string, _ identity.SessionMetadata) (identity.User, error) {
	s.loginIdentifier = identifier
	return s.user, s.loginError
}

func (s *stubIdentityService) Login(_ context.Context, identifier, _ string, _ identity.SessionMetadata) (identity.User, identity.SessionTokens, error) {
	s.loginIdentifier = identifier
	return s.user, s.tokens, s.loginError
}

func (s *stubIdentityService) Refresh(context.Context, string, identity.SessionMetadata) (identity.User, identity.SessionTokens, error) {
	return s.user, s.tokens, s.refreshError
}

func (s *stubIdentityService) Authenticate(_ context.Context, token string) (identity.User, error) {
	s.authenticatedToken = token
	return s.user, s.authenticateError
}

func (s *stubIdentityService) Logout(context.Context, string, string) error {
	return nil
}

func (s *stubIdentityService) LogoutAll(_ context.Context, userID string) error {
	s.logoutAllUserID = userID
	return nil
}

func (s *stubIdentityService) ChangePassword(_ context.Context, _ string, currentPassword, newPassword string) error {
	s.changeCurrent = currentPassword
	s.changeNew = newPassword
	return s.changePasswordErr
}

func (s *stubIdentityService) ChangeOneTimePassword(_ context.Context, _ string, newPassword string) error {
	s.oneTimeChangeNew = newPassword
	return s.changePasswordErr
}

func (s *stubIdentityService) UpdateProfile(_ context.Context, userID string, input identity.UpdateUserInput) (identity.User, error) {
	s.profileInput = input
	s.user.ID = userID
	if input.Name != nil {
		s.user.Name = *input.Name
	}
	if input.Email != nil {
		s.user.Email = *input.Email
	}
	if input.Phone != nil {
		s.user.Phone = *input.Phone
	}
	return s.user, nil
}

func (s *stubIdentityService) Preferences(context.Context, string) (identity.Preferences, error) {
	if s.preferences.Theme == "" {
		s.preferences = identity.Preferences{Theme: "auto", SidebarMode: "fixed", PageSize: 20}
	}
	return s.preferences, nil
}

func (s *stubIdentityService) UpdatePreferences(_ context.Context, _ string, input identity.UpdatePreferencesInput) (identity.Preferences, error) {
	if input.Theme != nil {
		s.preferences.Theme = *input.Theme
	}
	if input.SidebarMode != nil {
		s.preferences.SidebarMode = *input.SidebarMode
	}
	if input.SidebarCollapsed != nil {
		s.preferences.SidebarCollapsed = *input.SidebarCollapsed
	}
	if input.PageSize != nil {
		s.preferences.PageSize = *input.PageSize
	}
	if input.AutoLoadMore != nil {
		s.preferences.AutoLoadMore = *input.AutoLoadMore
	}
	return s.preferences, nil
}

func (s *stubIdentityService) UpdateAvatar(context.Context, string, string, []byte) (identity.Preferences, error) {
	return s.Preferences(context.Background(), "")
}

func (s *stubIdentityService) Avatar(context.Context, string) ([]byte, string, time.Time, error) {
	return nil, "", time.Time{}, identity.ErrNotFound
}

func newAuthTestRouter(service identityService, secure bool) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewRouter(logger, health.NewService("test-api", time.Second, nil), testBuild, Options{
		BasePath:     "/test",
		Identity:     service,
		CookieSecure: secure,
	}, nil, nil)
}

type stubPlatformAdminService struct {
	allowed      bool
	platformRole bool
	err          error
}

func (s stubPlatformAdminService) IsPlatformAdmin(context.Context, string) (bool, error) {
	return s.allowed, s.err
}

func (s stubPlatformAdminService) HasPlatformRole(context.Context, string) (bool, error) {
	return s.platformRole || s.allowed, s.err
}

func newAuthContextTestRouter(service identityService, platformAdmin platformAdminService) http.Handler {
	router := chi.NewRouter()
	router.Route("/test/api/v1", func(router chi.Router) {
		registerAuthRoutes(router, service, "/test", false, platformAdmin)
	})
	return router
}

func TestLoginSetsSecureHTTPOnlyCookiesWithoutReturningTokens(t *testing.T) {
	now := time.Now()
	service := &stubIdentityService{
		user: identity.User{ID: handlerTestUUID, Email: "admin@example.com", Status: identity.StatusActive},
		tokens: identity.SessionTokens{
			AccessToken:      "access-secret",
			RefreshToken:     "refresh-secret",
			AccessExpiresAt:  now.Add(15 * time.Minute),
			RefreshExpiresAt: now.Add(24 * time.Hour),
		},
	}
	request := httptest.NewRequest(http.MethodPost, "/test/api/v1/auth/login", strings.NewReader(`{"identifier":"admin","password":"secret password"}`))
	response := httptest.NewRecorder()

	newAuthTestRouter(service, true).ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("login status = %d, body = %s", response.Code, response.Body.String())
	}
	if service.loginIdentifier != "admin" {
		t.Fatalf("login identifier = %q, want admin", service.loginIdentifier)
	}
	if strings.Contains(response.Body.String(), "access-secret") || strings.Contains(response.Body.String(), "refresh-secret") || strings.Contains(response.Body.String(), "secret password") {
		t.Fatalf("login response leaked a secret: %s", response.Body.String())
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatalf("login cookies = %d, want 2", len(cookies))
	}
	for _, cookie := range cookies {
		if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/test" || cookie.MaxAge <= 0 {
			t.Fatalf("login cookie = %#v", cookie)
		}
	}
}

func TestChangePasswordRequiresAuthenticationAndForwardsCredentials(t *testing.T) {
	service := &stubIdentityService{user: identity.User{ID: handlerTestUUID, Status: identity.StatusActive}}
	request := httptest.NewRequest(http.MethodPost, "/test/api/v1/auth/me/password", strings.NewReader(`{"current_password":"old password","new_password":"new strong password"}`))
	request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
	response := httptest.NewRecorder()

	newAuthTestRouter(service, false).ServeHTTP(response, request)

	if response.Code != http.StatusOK || service.changeCurrent != "old password" || service.changeNew != "new strong password" {
		t.Fatalf("change password response = %d current=%q new=%q", response.Code, service.changeCurrent, service.changeNew)
	}
}

func TestBasicAuthenticationUsesCredentialsWithoutSessionToken(t *testing.T) {
	service := &stubIdentityService{user: identity.User{ID: handlerTestUUID, Status: identity.StatusActive}}
	request := httptest.NewRequest(http.MethodGet, "/test/api/v1/auth/me", nil)
	request.SetBasicAuth("operator", "password")
	response := httptest.NewRecorder()

	newAuthTestRouter(service, false).ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("basic auth status = %d, body = %s", response.Code, response.Body.String())
	}
	if service.loginIdentifier != "operator" {
		t.Fatalf("basic auth identifier = %q, want operator", service.loginIdentifier)
	}
	if service.authenticatedToken != "" {
		t.Fatalf("basic auth unexpectedly used session token %q", service.authenticatedToken)
	}
}

func TestChangeOneTimePasswordDoesNotRequireCurrentPassword(t *testing.T) {
	service := &stubIdentityService{user: identity.User{ID: handlerTestUUID, Status: identity.StatusActive, MustChangePassword: true}}
	request := httptest.NewRequest(http.MethodPost, "/test/api/v1/auth/me/password", strings.NewReader(`{"new_password":"new strong password"}`))
	request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
	response := httptest.NewRecorder()

	newAuthTestRouter(service, false).ServeHTTP(response, request)

	if response.Code != http.StatusOK || service.oneTimeChangeNew != "new strong password" || service.changeCurrent != "" {
		t.Fatalf("change one-time password response = %d current=%q new=%q", response.Code, service.changeCurrent, service.oneTimeChangeNew)
	}
}

func TestAuthenticationMiddlewareRestrictsOneTimePasswordSessions(t *testing.T) {
	service := &stubIdentityService{user: identity.User{ID: handlerTestUUID, MustChangePassword: true}}
	router := newAuthTestRouter(service, false)
	request := httptest.NewRequest(http.MethodGet, "/test/api/v1/auth/me/preferences", nil)
	request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), `"code":"E0033"`) {
		t.Fatalf("restricted one-time session response = %d body=%s", response.Code, response.Body.String())
	}
}

func TestAuthenticationMiddlewareAcceptsCookieAndBearerToken(t *testing.T) {
	service := &stubIdentityService{user: identity.User{ID: handlerTestUUID, Email: "admin@example.com"}}
	router := newAuthTestRouter(service, false)

	cookieRequest := httptest.NewRequest(http.MethodGet, "/test/api/v1/auth/me", nil)
	cookieRequest.AddCookie(&http.Cookie{Name: accessCookieName, Value: "cookie-token"})
	cookieResponse := httptest.NewRecorder()
	router.ServeHTTP(cookieResponse, cookieRequest)
	if cookieResponse.Code != http.StatusOK || service.authenticatedToken != "cookie-token" {
		t.Fatalf("cookie authentication = %d token=%q", cookieResponse.Code, service.authenticatedToken)
	}

	bearerRequest := httptest.NewRequest(http.MethodGet, "/test/api/v1/auth/me", nil)
	bearerRequest.Header.Set("Authorization", "Bearer bearer-token")
	bearerResponse := httptest.NewRecorder()
	router.ServeHTTP(bearerResponse, bearerRequest)
	if bearerResponse.Code != http.StatusOK || service.authenticatedToken != "bearer-token" {
		t.Fatalf("bearer authentication = %d token=%q", bearerResponse.Code, service.authenticatedToken)
	}
}

func TestAuthenticationMiddlewareRejectsInvalidSession(t *testing.T) {
	service := &stubIdentityService{authenticateError: identity.ErrInvalidSession}
	request := httptest.NewRequest(http.MethodGet, "/test/api/v1/auth/me", nil)
	response := httptest.NewRecorder()

	newAuthTestRouter(service, false).ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), `"code":"E0025"`) {
		t.Fatalf("authentication response = %d %s", response.Code, response.Body.String())
	}
}

func TestSessionContextReportsPlatformAdministrator(t *testing.T) {
	service := &stubIdentityService{user: identity.User{ID: handlerTestUUID}}
	request := httptest.NewRequest(http.MethodGet, "/test/api/v1/auth/me/context", nil)
	request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
	response := httptest.NewRecorder()

	newAuthContextTestRouter(service, stubPlatformAdminService{allowed: true}).ServeHTTP(response, request)

	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"platform_admin":true`) || !strings.Contains(response.Body.String(), `"platform_role":true`) {
		t.Fatalf("session context response = %d %s", response.Code, response.Body.String())
	}
}

func TestSessionContextReportsPlatformOperatorRole(t *testing.T) {
	service := &stubIdentityService{user: identity.User{ID: handlerTestUUID}}
	request := httptest.NewRequest(http.MethodGet, "/test/api/v1/auth/me/context", nil)
	request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
	response := httptest.NewRecorder()

	newAuthContextTestRouter(service, stubPlatformAdminService{platformRole: true}).ServeHTTP(response, request)

	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"platform_admin":false`) || !strings.Contains(response.Body.String(), `"platform_role":true`) {
		t.Fatalf("session context response = %d %s", response.Code, response.Body.String())
	}
}

func TestRefreshRejectsReplayAndClearsCookies(t *testing.T) {
	service := &stubIdentityService{refreshError: identity.ErrInvalidSession}
	request := httptest.NewRequest(http.MethodPost, "/test/api/v1/auth/refresh", nil)
	request.AddCookie(&http.Cookie{Name: refreshCookieName, Value: "replayed-token"})
	response := httptest.NewRecorder()

	newAuthTestRouter(service, true).ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("refresh status = %d, body = %s", response.Code, response.Body.String())
	}
	for _, cookie := range response.Result().Cookies() {
		if cookie.MaxAge != -1 || !cookie.HttpOnly || !cookie.Secure {
			t.Fatalf("cleared cookie = %#v", cookie)
		}
	}
}

func TestLogoutAllUsesAuthenticatedUser(t *testing.T) {
	service := &stubIdentityService{user: identity.User{ID: handlerTestUUID}}
	request := httptest.NewRequest(http.MethodPost, "/test/api/v1/auth/logout-all", nil)
	request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
	response := httptest.NewRecorder()

	newAuthTestRouter(service, false).ServeHTTP(response, request)

	if response.Code != http.StatusNoContent || service.logoutAllUserID != handlerTestUUID {
		t.Fatalf("logout-all response = %d user=%q", response.Code, service.logoutAllUserID)
	}
}

func TestProfileUpdateUsesAuthenticatedUser(t *testing.T) {
	service := &stubIdentityService{user: identity.User{ID: handlerTestUUID, Name: "管理员"}}
	request := httptest.NewRequest(http.MethodPatch, "/test/api/v1/auth/me", strings.NewReader(`{"name":"值守管理员","email":"admin@example.com","phone":"13800138000"}`))
	request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
	response := httptest.NewRecorder()

	newAuthTestRouter(service, false).ServeHTTP(response, request)

	if response.Code != http.StatusOK || service.profileInput.Name == nil || *service.profileInput.Name != "值守管理员" || service.user.ID != handlerTestUUID {
		t.Fatalf("profile update response = %d input=%#v user=%#v", response.Code, service.profileInput, service.user)
	}
}

func TestPreferencesUpdateUsesAuthenticatedUser(t *testing.T) {
	service := &stubIdentityService{user: identity.User{ID: handlerTestUUID}}
	request := httptest.NewRequest(http.MethodPatch, "/test/api/v1/auth/me/preferences", strings.NewReader(`{"theme":"dark","sidebar_mode":"hover","sidebar_collapsed":true,"page_size":50,"auto_load_more":true}`))
	request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
	response := httptest.NewRecorder()

	newAuthTestRouter(service, false).ServeHTTP(response, request)

	if response.Code != http.StatusOK || service.preferences.Theme != "dark" || service.preferences.SidebarMode != "hover" || !service.preferences.SidebarCollapsed || service.preferences.PageSize != 50 || !service.preferences.AutoLoadMore {
		t.Fatalf("preferences response = %d preferences=%#v", response.Code, service.preferences)
	}
}

func TestBootstrapIsAvailableOverHTTP(t *testing.T) {
	statusRequest := httptest.NewRequest(http.MethodGet, "/test/api/v1/auth/bootstrap", nil)
	statusResponse := httptest.NewRecorder()
	service := &stubIdentityService{}
	newAuthTestRouter(service, false).ServeHTTP(statusResponse, statusRequest)
	if statusResponse.Code != http.StatusOK || !strings.Contains(statusResponse.Body.String(), `"required":true`) {
		t.Fatalf("bootstrap status = %d, body = %s", statusResponse.Code, statusResponse.Body.String())
	}
	request := httptest.NewRequest(http.MethodPost, "/test/api/v1/auth/bootstrap", strings.NewReader(`{}`))
	response := httptest.NewRecorder()

	newAuthTestRouter(service, false).ServeHTTP(response, request)

	if response.Code != http.StatusNoContent || service.loginIdentifier != "admin" {
		t.Fatalf("bootstrap status = %d, user = %q", response.Code, service.loginIdentifier)
	}
}

func TestOrganizationRoutesRequireIdentityWhenAuthenticationIsEnabled(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	identityStub := &stubIdentityService{authenticateError: identity.ErrInvalidSession}
	router := NewRouter(logger, health.NewService("test-api", time.Second, nil), testBuild, Options{
		BasePath: "/test",
		Identity: identityStub,
	}, &stubOrganizationService{}, nil)
	request := httptest.NewRequest(http.MethodGet, "/test/api/v1/platform", nil)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("organization route status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestLoginMapsInvalidCredentials(t *testing.T) {
	service := &stubIdentityService{loginError: identity.ErrInvalidCredentials}
	request := httptest.NewRequest(http.MethodPost, "/test/api/v1/auth/login", strings.NewReader(`{"email":"admin@example.com","password":"wrong"}`))
	response := httptest.NewRecorder()

	newAuthTestRouter(service, false).ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), `"code":"E0020"`) {
		t.Fatalf("login response = %d %s", response.Code, response.Body.String())
	}
}

func TestLoginMapsInternalErrorWithSafeDetails(t *testing.T) {
	service := &stubIdentityService{loginError: errors.New("database password leaked here")}
	request := httptest.NewRequest(http.MethodPost, "/test/api/v1/auth/login", strings.NewReader(`{"email":"admin@example.com","password":"secret"}`))
	response := httptest.NewRecorder()

	newAuthTestRouter(service, false).ServeHTTP(response, request)

	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "authentication operation failed") || strings.Contains(response.Body.String(), "database password") {
		t.Fatalf("login response = %d %s", response.Code, response.Body.String())
	}
}
