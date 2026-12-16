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

func TestFTPJobAPIAndCredentialBoundary(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "file.bin")
	if _, err := m.AddFTP("ftp://user:secret@example.com/file.bin", output); err == nil {
		t.Fatal("credential-bearing URL entered persistent queue")
	}
	request := func(rawURL string, parts int) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"type": "ftp", "url": rawURL, "output": output, "parts": parts})
		req := httptest.NewRequest("POST", "/v1/jobs", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret")
		res := httptest.NewRecorder()
		Handler(m, "secret").ServeHTTP(res, req)
		return res
	}
	if res := request("ftp://user:secret@example.com/file.bin", 1); res.Code != http.StatusBadRequest {
		t.Fatalf("credential URL status %d", res.Code)
	}
	if res := request("ftp://example.com/file.bin", 4); res.Code != http.StatusBadRequest {
		t.Fatalf("multi-part FTP status %d", res.Code)
	}
	res := request("ftp://example.com/file.bin", 1)
	if res.Code != http.StatusCreated {
		t.Fatalf("FTP enqueue status %d: %s", res.Code, res.Body)
	}
	var job Job
	if err := json.Unmarshal(res.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.Type != "ftp" || job.State != Queued || job.Parts != 1 {
		t.Fatalf("unexpected FTP job: %+v", job)
	}
	if _, err := m.Action(job.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Action(job.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	partial := partialPath(job)
	if err := os.WriteFile(partial, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partial+".json", []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Action(job.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(partial); !os.IsNotExist(err) {
		t.Fatalf("FTP partial survived cancel: %v", err)
	}
	if _, err := os.Stat(partial + ".json"); !os.IsNotExist(err) {
		t.Fatalf("FTP metadata survived cancel: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "state", "jobs.json"))
	if err != nil || strings.Contains(string(data), "secret") {
		t.Fatalf("persistent queue includes credentials or cannot be read: %v", err)
	}
}
