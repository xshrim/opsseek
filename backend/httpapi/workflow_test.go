package httpapi

import (
	"github.com/go-chi/chi/v5"
	"net/http"
	"net/http/httptest"
	"opsseek/backend/engine"
	"strings"
	"testing"
)

func TestWorkflowSnapshotCannotBePatched(t *testing.T) {
	router := chi.NewRouter()
	registerWorkflowRoutes(router, &stubResourceService{}, engine.NewPostgresWorkflowRunStore(nil), nil, nil, nil)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodPatch, "/workflow-runs/abc", strings.NewReader(`{"state":{"completed_nodes":{"approval":true}}}`)))
	if res.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PATCH status = %d", res.Code)
	}
}
