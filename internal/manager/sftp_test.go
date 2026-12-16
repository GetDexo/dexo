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

func TestSFTPQueueRejectsPasswordsAndCleansCanceledPartials(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "file.bin")
	if _, err := m.AddSFTP("sftp://user:secret@example.com/file.bin", output); err == nil {
		t.Fatal("password URL entered persistent queue")
	}
	request := func(rawURL string, parts int) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"type": "sftp", "url": rawURL, "output": output, "parts": parts})
		req := httptest.NewRequest("POST", "/v1/jobs", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret")
		res := httptest.NewRecorder()
		Handler(m, "secret").ServeHTTP(res, req)
		return res
	}
	if res := request("sftp://user:secret@example.com/file.bin", 1); res.Code != http.StatusBadRequest {
		t.Fatalf("password URL status %d", res.Code)
	}
	if res := request("sftp://user@example.com/file.bin", 4); res.Code != http.StatusBadRequest {
		t.Fatalf("multi-part status %d", res.Code)
	}
	res := request("sftp://user@example.com/file.bin", 1)
	if res.Code != http.StatusCreated {
		t.Fatalf("enqueue status %d: %s", res.Code, res.Body)
	}
	var job Job
	if err := json.Unmarshal(res.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.Type != "sftp" || job.State != Queued || job.Parts != 1 {
		t.Fatalf("unexpected job: %+v", job)
	}
	withoutParts, _ := json.Marshal(map[string]any{"type": "sftp", "url": "sftp://user@example.com/other.bin", "output": filepath.Join(dir, "other.bin")})
	omitted := httptest.NewRequest("POST", "/v1/jobs", bytes.NewReader(withoutParts))
	omitted.Header.Set("Authorization", "Bearer secret")
	omittedResult := httptest.NewRecorder()
	Handler(m, "secret").ServeHTTP(omittedResult, omitted)
	if omittedResult.Code != http.StatusCreated {
		t.Fatalf("omitted parts status %d: %s", omittedResult.Code, omittedResult.Body)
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
		t.Fatalf("partial survived cancel: %v", err)
	}
	if _, err := os.Stat(partial + ".json"); !os.IsNotExist(err) {
		t.Fatalf("metadata survived cancel: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "state", "jobs.json"))
	if err != nil || strings.Contains(string(data), "secret") {
		t.Fatalf("job history has password or cannot be read: %v", err)
	}
}
