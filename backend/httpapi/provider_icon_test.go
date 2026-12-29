package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProviderRequestsRejectCustomIcon(t *testing.T) {
	for method, body := range map[string]any{http.MethodPost: &createProviderRequest{}, http.MethodPatch: &updateProviderRequest{}} {
		req := httptest.NewRequest(method, "/providers", strings.NewReader(`{"config":{"provider_type":"openai","icon":"lucide:Bot"}}`))
		response := httptest.NewRecorder()
		if decodeRequest(response, req, body) || response.Code != http.StatusBadRequest {
			t.Fatalf("%s accepted custom icon: %d", method, response.Code)
		}
	}
}
