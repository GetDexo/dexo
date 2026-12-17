package manager

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The Safari app and extension use this small authenticated request to check
// their connection before accepting a token or showing the download controls.
func TestSafariSettingsPingRequiresToken(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(Handler(m, "safari-token"))
	defer server.Close()
	for _, tc := range []struct {
		name  string
		token string
		want  int
	}{
		{"valid", "Bearer safari-token", http.StatusOK},
		{"invalid", "Bearer old-token", http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request, err := http.NewRequest(http.MethodHead, server.URL+"/v1/settings", nil)
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Authorization", tc.token)
			response, err := server.Client().Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != tc.want {
				t.Fatalf("HEAD /v1/settings status = %d, want %d", response.StatusCode, tc.want)
			}
			body, err := io.ReadAll(response.Body)
			if err != nil || len(body) != 0 {
				t.Fatalf("HEAD response body = %q, error = %v", body, err)
			}
		})
	}
}
