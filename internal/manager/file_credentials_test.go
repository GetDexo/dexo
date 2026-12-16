package manager

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHTTPPrimaryCredentialsRejectedBeforePersistence(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "file.bin")
	for _, raw := range []string{"https://alice:private-password@example.com/file", "https://alice@example.com/file", "https://example.com/file#private-password"} {
		if _, err := m.Add(raw, output, 1); err == nil {
			t.Errorf("accepted credential-bearing primary URL %q", raw)
		}
		body, _ := json.Marshal(map[string]any{"type": "file", "url": raw, "output": output, "parts": 1})
		req := httptest.NewRequest(http.MethodPost, "/v1/jobs", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer test-token")
		res := httptest.NewRecorder()
		Handler(m, "test-token").ServeHTTP(res, req)
		if res.Code != http.StatusBadRequest {
			t.Errorf("API accepted %q: %d %s", raw, res.Code, res.Body)
		}
	}
	if len(m.List(true)) != 0 {
		t.Fatal("invalid URL was queued")
	}
	data, err := os.ReadFile(filepath.Join(dir, "jobs.json"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "private-password") {
		t.Fatal("URL credential was persisted")
	}
}
