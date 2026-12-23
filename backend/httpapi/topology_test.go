package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/identity"
)

type placementAuthorization struct{ stubAuthorizationService }

func (placementAuthorization) ResourceFilter(_ context.Context, _ authorization.Subject, permission authorization.Permission) (authorization.ResourceFilter, error) {
	filter := authorization.ResourceFilter{Permission: permission}
	if permission == authorization.ResourceRead {
		filter.ResourceIDs = []string{"team-db"}
	}
	return filter, nil
}

func TestTopologyPermissionsStayIndependent(t *testing.T) {
	auth := placementAuthorization{stubAuthorizationService{filter: authorization.ScopeFilter{ScopeIDs: []string{"project"}}}}
	handler := authorizationHandler{service: &auth}.requireApplicationPermission(authorization.ProjectManage)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope, _ := authorization.ScopeFilterFromContext(r.Context())
		read, hasRead := authorization.ResourceReadFilterFromContext(r.Context())
		use, hasUse := authorization.ResourceUseFilterFromContext(r.Context())
		if !scope.Allows("project") || scope.Allows("team") || !hasRead || !read.Allows("team", "team-db") || !hasUse || use.Allows("team", "team-db") {
			t.Errorf("project=%+v read=%+v use=%+v", scope, read, use)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodPost, "/projects/orders/topology/resources", nil)
	ctx := context.WithValue(req.Context(), authenticatedUserContextKey{}, identity.User{ID: "admin"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req.WithContext(ctx))
	if response.Code != http.StatusNoContent {
		t.Fatal(response.Code)
	}
}

type placementStore struct {
	application.Store
	input application.TopologyResourceInput
}

func (s *placementStore) AddTopologyResource(_ context.Context, _ string, input application.TopologyResourceInput) error {
	s.input = input
	return nil
}

func TestTopologyPositionRequests(t *testing.T) {
	store := &placementStore{}
	router := chi.NewRouter()
	registerApplicationRoutes(router, application.NewService(store), "/", nil)
	const base = "/projects/orders/topology/"
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "resources", `{"resource_id":"db","position":{"x":1.5,"y":2}}`, 400},
		{"POST", "resources", `{"resource_id":"db","position":{"x":3}}`, 400},
		{"POST", "resources", `{"resource_id":"db","position":{"x":3,"y":null}}`, 400},
		{"POST", "resources", `{"resource_id":"db","position":{"x":3,"y":10001}}`, 400},
		{"PUT", "nodes/orders-api/position", `{"x":0,"y":0.01}`, 400},
		{"POST", "resources", `{"resource_id":"db"}`, 204},
		{"POST", "resources", `{"resource_id":"db","position":{"x":0,"y":10000}}`, 204},
	} {
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, httptest.NewRequest(tc.method, base+tc.path, strings.NewReader(tc.body)))
		if resp.Code != tc.status || (tc.status == 400 && !strings.Contains(resp.Body.String(), application.ErrTopologyPosition.Error())) {
			t.Errorf("%s: %d %s", tc.body, resp.Code, resp.Body.String())
		}
	}
	if store.input.Position == nil || store.input.Position.X != 0 || store.input.Position.Y != 10000 {
		t.Fatalf("position: %+v", store.input.Position)
	}
}
