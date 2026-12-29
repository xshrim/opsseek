package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"opsseek/backend/authorization"
	"opsseek/backend/health"
	"opsseek/backend/identity"
	"opsseek/backend/resource"
)

type listGrantStub struct {
	stubAuthorizationService
	calls int
}

func (s *listGrantStub) ResourceFilter(_ context.Context, subject authorization.Subject, p authorization.Permission) (authorization.ResourceFilter, error) {
	s.calls++
	var filter authorization.ResourceFilter
	if subject.UserID == "operator" {
		switch p {
		case authorization.ResourceUse:
			filter.ScopeIDs = []string{"project"}
		case authorization.ResourceUpdate:
			filter.ResourceIDs = []string{"editable"}
		}
	}
	return filter, nil
}

func TestResourceListPermissionsBySubjectAndResource(t *testing.T) {
	grants := &listGrantStub{}
	h := resourceHandler{auth: grants}
	items := []resource.Resource{
		{ID: "shared", ScopeID: "team"},
		{ID: "ordinary", ScopeID: "project"},
		{ID: "editable", ScopeID: "project"},
		{ID: "other", ScopeID: "project"},
	}
	for _, user := range []string{"operator", "viewer"} {
		grants.calls = 0
		rows, err := h.resourceListPermissions(t.Context(), authorization.Subject{UserID: user}, items)
		if err != nil || len(rows) != len(items) || grants.calls != 3 {
			t.Fatalf("rows=%d calls=%d err=%v", len(rows), grants.calls, err)
		}
		for _, row := range rows {
			want := []authorization.Permission{authorization.ResourceRead}
			if user == "operator" && row.ScopeID == "project" {
				want = append(want, authorization.ResourceUse)
				if row.ID == "editable" {
					want = append(want, authorization.ResourceUpdate)
				}
			}
			if !slices.Equal(row.Permissions, want) {
				t.Errorf("%s on %s: got %v, want %v", user, row.ID, row.Permissions, want)
			}
		}
	}
}

type stubResourceService struct {
	deletedIDs     []string
	lastPagination resource.Pagination
	lastKind       string
	lastLabels     map[string]string
}

func (stubResourceService) Create(context.Context, resource.CreateInput) (resource.Resource, error) {
	return resource.Resource{ID: handlerTestUUID, ScopeID: handlerTestUUID, Kind: "Redis", Name: "shared"}, nil
}
func (s *stubResourceService) List(_ context.Context, pagination resource.Pagination, kind string, labels map[string]string) (resource.Page[resource.Resource], error) {
	s.lastPagination = pagination
	s.lastKind = kind
	s.lastLabels = labels
	return resource.Page[resource.Resource]{Items: []resource.Resource{}}, nil
}
func (stubResourceService) Get(context.Context, string) (resource.Resource, error) {
	return resource.Resource{ID: handlerTestUUID}, nil
}
func (stubResourceService) ListApplicationReferences(context.Context, string) ([]resource.ApplicationReference, error) {
	return []resource.ApplicationReference{}, nil
}
func (stubResourceService) Update(context.Context, string, resource.UpdateInput) (resource.Resource, error) {
	return resource.Resource{ID: handlerTestUUID}, nil
}
func (stubResourceService) Delete(context.Context, string) error { return nil }
func (s *stubResourceService) DeleteMany(_ context.Context, ids []string) error {
	s.deletedIDs = append([]string(nil), ids...)
	return nil
}
func (stubResourceService) ListSchemas(context.Context) ([]resource.Schema, error) {
	return []resource.Schema{}, nil
}
func (stubResourceService) CreateRelation(context.Context, string, resource.CreateRelationInput) (resource.Relation, error) {
	return resource.Relation{ID: handlerTestUUID}, nil
}
func (stubResourceService) ListRelations(context.Context, string) ([]resource.Relation, error) {
	return []resource.Relation{}, nil
}
func (stubResourceService) UpdateRelation(context.Context, string, string, string, string) error {
	return nil
}
func (stubResourceService) DeleteRelation(context.Context, string, string) error { return nil }
func (stubResourceService) Topology(context.Context, string, int, int) ([]resource.TopologyNode, error) {
	return []resource.TopologyNode{}, nil
}
func (stubResourceService) SetDefault(context.Context, string, string, string) (resource.Default, error) {
	return resource.Default{}, nil
}
func (stubResourceService) ResolveDefault(context.Context, string, string) (resource.Resource, error) {
	return resource.Resource{}, nil
}

func TestCredentialRoutesAreRemoved(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := NewRouter(logger, health.NewService("test-api", time.Second, nil), testBuild, Options{
		BasePath: "/test",
		Identity: &stubIdentityService{user: identity.User{ID: handlerTestUUID, Status: identity.StatusActive}},
	}, nil, nil)
	request := httptest.NewRequest(http.MethodPost, "/test/api/v1/credentials", strings.NewReader(`{"scope_id":"11111111-1111-4111-8111-111111111111","name":"redis","secret":"do-not-return"}`))
	request.AddCookie(&http.Cookie{Name: accessCookieName, Value: "access-token"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("POST credentials status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestDeleteResourcesPassesAllIDs(t *testing.T) {
	service := &stubResourceService{}
	handler := resourceHandler{resources: service}
	request := httptest.NewRequest(http.MethodDelete, "/api/v1/resources", strings.NewReader(`{"ids":["11111111-1111-4111-8111-111111111111","22222222-2222-4222-8222-222222222222"]}`))
	response := httptest.NewRecorder()

	handler.deleteResources(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("DELETE /resources status = %d, body = %s", response.Code, response.Body.String())
	}
	if len(service.deletedIDs) != 2 || service.deletedIDs[0] != handlerTestUUID {
		t.Fatalf("DeleteMany() ids = %#v", service.deletedIDs)
	}
}

func TestListResourcesDefaultsToFirstPageAndSupportsFieldSearch(t *testing.T) {
	service := &stubResourceService{}
	handler := resourceHandler{resources: service}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/resources?page=2&page_size=25&q=cache&kind=Redis&form=Direct&scope_id=scope-1&search_label=team%3Dplatform&search_name=cache&label_env=prod", nil)
	response := httptest.NewRecorder()
	handler.listResources(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("list status = %d, body = %s", response.Code, response.Body.String())
	}
	if service.lastPagination.Page != 2 || service.lastPagination.PageSize != 25 {
		t.Fatalf("pagination = %+v", service.lastPagination)
	}
	if service.lastPagination.Query != "cache" || service.lastPagination.Form != "Direct" || service.lastKind != "Redis" {
		t.Fatalf("list query = %+v kind=%q", service.lastPagination, service.lastKind)
	}
	if service.lastPagination.Search["label"] != "team=platform" || service.lastPagination.Search["name"] != "cache" {
		t.Fatalf("field search = %#v", service.lastPagination.Search)
	}
	if service.lastPagination.ScopeIDs[0] != "scope-1" || service.lastLabels["env"] != "prod" {
		t.Fatalf("scope/label filters = %#v %#v", service.lastPagination.ScopeIDs, service.lastLabels)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/v1/resources?q=cache", nil)
	response = httptest.NewRecorder()
	handler.listResources(response, request)
	if response.Code != http.StatusOK || service.lastPagination.Page != 1 || service.lastPagination.PageSize != 50 {
		t.Fatalf("default page: %+v", service.lastPagination)
	}
	response = httptest.NewRecorder()
	handler.listContextResources(response, httptest.NewRequest(http.MethodGet, "/api/v1/resources/context", nil))
	if response.Code != http.StatusOK || service.lastPagination.Page != 0 || service.lastPagination.PageSize != 0 {
		t.Fatalf("unpaged list status=%d pagination=%+v", response.Code, service.lastPagination)
	}
}

func TestListResourcesRequiresPaginationParametersTogether(t *testing.T) {
	handler := resourceHandler{resources: &stubResourceService{}}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/resources?page=2", nil)
	response := httptest.NewRecorder()
	handler.listResources(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("list status = %d, want %d: %s", response.Code, http.StatusBadRequest, response.Body.String())
	}
}
