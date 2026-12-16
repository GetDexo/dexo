package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerServesAssetsWithSecurityHeaders(t *testing.T) {
	h := Handler()
	for _, path := range []string{"/ui/", "/ui/app.js", "/ui/batch.js", "/ui/style.css"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		if r.Code != http.StatusOK || r.Body.Len() == 0 {
			t.Fatalf("%s: status %d, body %d", path, r.Code, r.Body.Len())
		}
		if !strings.Contains(r.Header().Get("Content-Security-Policy"), "connect-src 'self'") {
			t.Fatalf("%s: missing CSP", path)
		}
		if r.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: missing no-store", path)
		}
	}
	for _, path := range []string{"/ui/nope", "/v1/jobs"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		if r.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d", path, r.Code)
		}
	}
}

func TestHandlerRejectsWrites(t *testing.T) {
	r := httptest.NewRecorder()
	Handler().ServeHTTP(r, httptest.NewRequest(http.MethodPost, "/ui/", nil))
	if r.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status %d", r.Code)
	}
}
