package manager

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func postCategoryJob(m *Manager, body map[string]any) *httptest.ResponseRecorder {
	data, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/v1/jobs", bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer secret")
	response := httptest.NewRecorder()
	Handler(m, "secret").ServeHTTP(response, req)
	return response
}

func TestCategoryPersistsForEveryJobType(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return metalinkResponse(200, `<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="app.bin"><size>3</size><url>https://mirror.example/app</url></file></metalink>`), nil
	})}
	cases := []struct {
		kind   string
		url    string
		output string
	}{
		{"file", "https://example.com/file", filepath.Join(dir, "file.bin")},
		{"ftp", "ftp://example.com/file", filepath.Join(dir, "ftp.bin")},
		{"sftp", "sftp://user@example.com/file", filepath.Join(dir, "sftp.bin")},
		{"site", "https://example.com/watch", dir},
		{"metalink", "https://example.com/file.meta4", dir},
		{"torrent", testMagnet, dir},
	}
	var ids []string
	for _, tc := range cases {
		body := map[string]any{"type": tc.kind, "url": tc.url, "category": "Work 2026"}
		if tc.kind == "site" || tc.kind == "metalink" || tc.kind == "torrent" {
			body["dir"] = tc.output
		} else {
			body["output"] = tc.output
		}
		response := postCategoryJob(m, body)
		if response.Code != http.StatusCreated {
			t.Fatalf("%s: status %d: %s", tc.kind, response.Code, response.Body.String())
		}
		var job Job
		if err := json.Unmarshal(response.Body.Bytes(), &job); err != nil {
			t.Fatal(err)
		}
		if job.Category != "Work 2026" || job.Type != tc.kind {
			t.Fatalf("%s: %+v", tc.kind, job)
		}
		ids = append(ids, job.ID)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range ids {
		job, err := reopened.Get(id)
		if err != nil || job.Category != "Work 2026" || job.Type != cases[i].kind {
			t.Fatalf("persisted %s: %+v, %v", cases[i].kind, job, err)
		}
	}
}

func TestCategoryValidationRejectsUnsafeLabelsBeforeEnqueue(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{" Work", "Work ", "a/b", "a\nb", "a<script>", strings.Repeat("a", 49)} {
		response := postCategoryJob(m, map[string]any{"type": "file", "url": "https://example.com/file", "output": filepath.Join(dir, "file.bin"), "category": label})
		if response.Code != http.StatusBadRequest {
			t.Errorf("%q: status %d", label, response.Code)
		}
	}
	if len(m.List(true)) != 0 {
		t.Fatal("invalid category entered queue")
	}
	if _, err := m.AddFileWithProxy("https://example.com/file", filepath.Join(dir, "file.bin"), 1, "", 0, "", "a/b"); err == nil {
		t.Fatal("direct manager call accepted invalid category")
	}
	response := postCategoryJob(m, map[string]any{"type": "file", "url": "https://example.com/file", "output": filepath.Join(dir, "file.bin")})
	if response.Code != http.StatusCreated {
		t.Fatalf("uncategorized status %d: %s", response.Code, response.Body.String())
	}
	var job Job
	if err := json.Unmarshal(response.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.Category != "" {
		t.Fatalf("unexpected category: %q", job.Category)
	}
}
