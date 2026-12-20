package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/authorization"
	enginepkg "opsseek/backend/engine"
	"opsseek/backend/pagination"
)

type fakeExecutionAccess struct {
	allowed bool
	err     error
}

func (f fakeExecutionAccess) EnsureExecution(context.Context, enginepkg.Request) error { return nil }
func (f fakeExecutionAccess) CanAccessExecution(context.Context, string, authorization.ScopeFilter) (bool, error) {
	return f.allowed, f.err
}
func TestAllowExecutionAccessRequiresScopeAndHonorsStore(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/ai-executions/run/events", nil).WithContext(
		authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{ScopeIDs: []string{"scope-1"}}),
	)
	for _, test := range []struct {
		name       string
		access     enginepkg.ExecutionAccessStore
		wantStatus int
		wantAllow  bool
	}{
		{name: "allowed", access: fakeExecutionAccess{allowed: true}, wantStatus: http.StatusOK, wantAllow: true},
		{name: "denied", access: fakeExecutionAccess{}, wantStatus: http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			allowed := allowExecutionAccess(response, request, test.access, "run")
			if allowed != test.wantAllow || (test.wantAllow && response.Code != http.StatusOK) || (!test.wantAllow && response.Code != test.wantStatus) {
				t.Fatalf("allowed=%v status=%d", allowed, response.Code)
			}
		})
	}
}

func TestAllowExecutionAccessRejectsMissingScopeFilter(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/ai-executions/run/events", nil)
	response := httptest.NewRecorder()
	if allowExecutionAccess(response, request, fakeExecutionAccess{allowed: true}, "run") {
		t.Fatal("access granted without scope filter")
	}
	if response.Code != http.StatusForbidden {
		t.Fatalf("status=%d", response.Code)
	}
}

func TestTerminalAIEventClosesStreamAfterFinalLifecycleEvent(t *testing.T) {
	for _, eventType := range []string{"execution.completed", "execution.failed", "execution.cancelled"} {
		if !terminalAIEvent(enginepkg.Event{Type: eventType}) {
			t.Errorf("terminalAIEvent(%q) = false", eventType)
		}
	}
	if terminalAIEvent(enginepkg.Event{Type: "tool.completed"}) {
		t.Fatal("tool.completed must not close the execution stream")
	}
}

func TestEngineErrorResponseRedactsUpstreamCredentials(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		code string
	}{
		{name: "runtime", err: errors.New("upstream returned authorization: Bearer super-secret-token"), code: "ai_runtime_error"},
		{name: "json", err: errors.New(`upstream payload: {"api_key":"super-secret-json-key"}`), code: "ai_runtime_error"},
		{name: "invalid", err: errors.New("request is invalid: api_key=super-secret-key"), code: "invalid_request"},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/ai-executions", nil)
			response := httptest.NewRecorder()
			writeEngineError(response, request, test.err)
			if response.Code != http.StatusBadGateway && test.code == "ai_runtime_error" {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if test.code == "invalid_request" && response.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			body := response.Body.String()
			if strings.Contains(body, "super-secret") {
				t.Fatalf("credential leaked in response: %s", body)
			}
			if !strings.Contains(body, `"code":"`+errorMessageCodes[test.code]+`"`) {
				t.Fatalf("error code missing from response: %s", body)
			}
		})
	}
}

func TestEngineErrorResponseUsesTerminalContextMessages(t *testing.T) {
	for _, test := range []struct {
		name   string
		err    error
		status int
		text   string
	}{
		{name: "timeout", err: context.DeadlineExceeded, status: http.StatusGatewayTimeout, text: "AI execution timed out"},
		{name: "cancelled", err: context.Canceled, status: http.StatusRequestTimeout, text: "AI execution was cancelled"},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/ai-executions", nil)
			response := httptest.NewRecorder()
			writeEngineError(response, request, test.err)
			if response.Code != test.status || !strings.Contains(response.Body.String(), test.text) {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
}

type inspectionEvidenceStore struct{ enginepkg.EvidenceStore }

func (inspectionEvidenceStore) CanReadInspectionEvidence(_ context.Context, _ string, filter authorization.ScopeFilter) (bool, error) {
	return filter.Allows("scope-1"), nil
}

func (inspectionEvidenceStore) ListExecutionEvidence(ctx context.Context, executionID, _ string, _ *pagination.Position, _ int) ([]enginepkg.StoredEvidence, error) {
	filter, ok := authorization.ResourceReadFilterFromContext(ctx)
	if !ok || !filter.Allows("scope-2", "source") {
		return nil, authorization.ErrForbidden
	}
	return []enginepkg.StoredEvidence{{ID: "evidence-1", ExecutionID: executionID}}, nil
}

func TestInspectionEvidenceUsesInspectionScopeAndSourcePermissions(t *testing.T) {
	router := chi.NewRouter()
	registerEngineEvidenceRoutes(router, inspectionEvidenceStore{}, func(permission authorization.Permission) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := authorization.WithResourceFilter(r.Context(), authorization.ResourceFilter{
					Permission: permission, ScopeIDs: []string{r.Header.Get("X-Test-Scope")},
				})
				ctx = authorization.WithResourceReadFilter(ctx, authorization.ResourceFilter{
					ResourceIDs: []string{r.Header.Get("X-Test-Resource")},
				})
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		}
	})
	for _, test := range []struct {
		scope, resource string
		status          int
	}{
		{"scope-1", "source", http.StatusOK},
		{"scope-2", "source", http.StatusForbidden},
		{"scope-1", "other", http.StatusForbidden},
	} {
		request := httptest.NewRequest(http.MethodGet, "/ai-executions/run/evidence?id=evidence-1", nil)
		request.Header.Set("X-Test-Scope", test.scope)
		request.Header.Set("X-Test-Resource", test.resource)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != test.status {
			t.Fatalf("scope=%q resource=%q status=%d body=%s", test.scope, test.resource, response.Code, response.Body.String())
		}
	}
}

func TestEngineAdmissionErrorsUseConflictAndUnavailableResponses(t *testing.T) {
	for _, test := range []struct {
		name      string
		err       error
		status    int
		errorType string
	}{
		{name: "duplicate", err: enginepkg.ErrAlreadyRunning, status: http.StatusConflict, errorType: "conflict"},
		{name: "queue full", err: enginepkg.ErrExecutionQueueFull, status: http.StatusServiceUnavailable, errorType: "execution_queue_full"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			writeEngineError(response, httptest.NewRequest(http.MethodPost, "/ai-executions", nil), test.err)
			body := response.Body.String()
			if response.Code != test.status || !strings.Contains(body, `"type":"`+test.errorType+`"`) || !strings.Contains(body, `"code":"`+errorMessageCodes[test.errorType]+`"`) {
				t.Fatalf("status=%d body=%s", response.Code, body)
			}
		})
	}
}
