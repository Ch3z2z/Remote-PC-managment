package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSectionURLsServeTheDashboard(t *testing.T) {
	handler := Handler()
	for _, path := range []string{"/", "/agents", "/groups", "/jobs", "/templates", "/alerts", "/users", "/audit", "/applications", "/files"} {
		t.Run(path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `id="shell"`) {
				t.Fatalf("GET %s did not serve the dashboard (HTTP %d)", path, response.Code)
			}
		})
	}
}

func TestSectionURLCanonicalization(t *testing.T) {
	handler := Handler()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/jobs/?range=week", nil))
	if response.Code != http.StatusPermanentRedirect || response.Header().Get("Location") != "/jobs?range=week" {
		t.Fatalf("unexpected redirect: %d %q", response.Code, response.Header().Get("Location"))
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/missing", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("unhandled API path returned HTTP %d", response.Code)
	}
}

func TestRemovedMaintenanceURL(t *testing.T) {
	response := httptest.NewRecorder()
	Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/maintenance", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("removed maintenance URL returned %d", response.Code)
	}
}
