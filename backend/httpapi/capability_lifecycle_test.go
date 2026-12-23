package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/capability"
	"opsseek/backend/expert"
)

type lifecycleAPIStub struct {
	expertService
	calls int
}

func (s *lifecycleAPIStub) References(context.Context, string, string, string) ([]capability.Reference, error) {
	s.calls++
	return []capability.Reference{}, nil
}
func (s *lifecycleAPIStub) Delete(context.Context, string, string, string) error {
	s.calls++
	return nil
}
func (s *lifecycleAPIStub) UpdateVersion(context.Context, string, string, map[string]any) (expert.ExpertVersion, error) {
	s.calls++
	return expert.ExpertVersion{}, nil
}
func (s *lifecycleAPIStub) UpdateGroupVersion(context.Context, string, string, map[string]any, []expert.ExpertGroupMember) (expert.ExpertGroupVersion, error) {
	s.calls++
	return expert.ExpertGroupVersion{}, nil
}

func TestCapabilityLifecycleRoutesRequireManagement(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		for _, route := range []struct {
			method, path string
			permission   authorization.Permission
		}{{"GET", "/experts/id/references", authorization.ExpertManage}, {"DELETE", "/experts/id", authorization.ExpertManage}, {"DELETE", "/experts/id/versions/v1", authorization.ExpertManage}, {"PATCH", "/experts/id/versions/v1", authorization.ExpertManage}, {"GET", "/expert-groups/id/references", authorization.ExpertGroupManage}, {"DELETE", "/expert-groups/id", authorization.ExpertGroupManage}, {"DELETE", "/expert-groups/id/versions/v1", authorization.ExpertGroupManage}, {"PATCH", "/expert-groups/id/versions/v1", authorization.ExpertGroupManage}} {
			stub := &lifecycleAPIStub{}
			router := chi.NewRouter()
			guard := func(p authorization.Permission) func(http.Handler) http.Handler {
				return func(next http.Handler) http.Handler {
					return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						if p != route.permission {
							t.Fatal("wrong permission")
						}
						if !allowed {
							w.WriteHeader(403)
							return
						}
						next.ServeHTTP(w, r)
					})
				}
			}
			(aiHandler{experts: stub}).registerLifecycleRoutes(router, guard)
			r := httptest.NewRequest(route.method, route.path, strings.NewReader(`{"config":{"instruction":"测试"}}`))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if !allowed && (w.Code != 403 || stub.calls != 0) {
				t.Fatalf("unguarded %s %s: %d", route.method, route.path, w.Code)
			}
			if allowed && (w.Code >= 300 || stub.calls != 1) {
				t.Fatalf("route %s %s: %d %s", route.method, route.path, w.Code, w.Body)
			}
		}
	}
}

func TestReferencedCapabilityReturnsConflict(t *testing.T) {
	w := httptest.NewRecorder()
	writeAIError(w, httptest.NewRequest("DELETE", "/", nil), &capability.ReferencedError{})
	if w.Code != 409 || !strings.Contains(w.Body.String(), "capability_referenced") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
