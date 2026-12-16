package manager

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setHistoryState(t *testing.T, m *Manager, id string, state State) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobs[id].State = state
	if err := m.saveLocked(); err != nil {
		t.Fatal(err)
	}
}

func deleteRequest(m *Manager, token, id string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodDelete, "/v1/jobs/"+id, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res := httptest.NewRecorder()
	Handler(m, "secret").ServeHTTP(res, req)
	return res
}

func TestDeleteCompletedHistoryIsAuthenticatedDurableAndKeepsOutput(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "download.bin")
	j, err := m.Add("https://example.com/download.bin", output, 2)
	if err != nil {
		t.Fatal(err)
	}
	setHistoryState(t, m, j.ID, Completed)
	if err := os.WriteFile(output, []byte("keep downloaded bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	partial := partialPath(j)
	if err := os.WriteFile(partial, []byte("old partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partial+".json", []byte(`{"url":"https://example.com/download.bin"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if res := deleteRequest(m, "", j.ID); res.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status %d", res.Code)
	}
	if _, err := m.Get(j.ID); err != nil {
		t.Fatalf("unauthorized deletion changed job: %v", err)
	}
	if res := deleteRequest(m, "secret", j.ID); res.Code != http.StatusNoContent {
		t.Fatalf("delete status %d: %s", res.Code, res.Body)
	}
	if _, err := m.Get(j.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted job still exists: %v", err)
	}
	if data, err := os.ReadFile(output); err != nil || string(data) != "keep downloaded bytes" {
		t.Fatalf("download changed: %q, %v", data, err)
	}
	for _, path := range []string{partial, partial + ".json"} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("owned resume file %s survived: %v", path, err)
		}
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Get(j.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("job survived manager restart: %v", err)
	}
	if res := deleteRequest(reopened, "secret", j.ID); res.Code != http.StatusNotFound {
		t.Fatalf("second delete status %d", res.Code)
	}
}

func TestDeleteRejectsActivePausedAndStoppingJobs(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []State{Queued, Running, Paused} {
		j, err := m.Add("https://example.com/file", filepath.Join(dir, string(state)+".bin"), 1)
		if err != nil {
			t.Fatal(err)
		}
		setHistoryState(t, m, j.ID, state)
		if res := deleteRequest(m, "secret", j.ID); res.Code != http.StatusConflict {
			t.Errorf("%s delete status %d", state, res.Code)
		}
		if _, err := m.Get(j.ID); err != nil {
			t.Errorf("%s job removed: %v", state, err)
		}
	}
	j, err := m.Add("https://example.com/stopping", filepath.Join(dir, "stopping.bin"), 1)
	if err != nil {
		t.Fatal(err)
	}
	setHistoryState(t, m, j.ID, Canceled)
	m.mu.Lock()
	m.cancel[j.ID] = func() {}
	m.mu.Unlock()
	if res := deleteRequest(m, "secret", j.ID); res.Code != http.StatusConflict {
		t.Fatalf("stopping job delete status %d", res.Code)
	}
	m.mu.Lock()
	delete(m.cancel, j.ID)
	m.mu.Unlock()
	if res := deleteRequest(m, "secret", j.ID); res.Code != http.StatusNoContent {
		t.Fatalf("stopped job delete status %d", res.Code)
	}
}

func TestDeleteLeavesUnverifiedPartialAndTorrentData(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	j, err := m.Add("https://example.com/file", filepath.Join(dir, "failed.bin"), 1)
	if err != nil {
		t.Fatal(err)
	}
	setHistoryState(t, m, j.ID, Failed)
	partial := partialPath(j)
	if err := os.WriteFile(partial, []byte("keep uncertain partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partial+".json", []byte(`{"url":"https://another.example/file"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(j.ID); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(partial); err != nil || string(data) != "keep uncertain partial" {
		t.Fatalf("uncertain partial was removed: %q, %v", data, err)
	}
	if _, err := os.Stat(partial + ".json"); err != nil {
		t.Fatalf("foreign metadata was removed: %v", err)
	}
	torrent, err := m.enqueue(Job{Type: "torrent", URL: "magnet:?xt=urn:btih:0000000000000000000000000000000000000000", Output: dir})
	if err != nil {
		t.Fatal(err)
	}
	setHistoryState(t, m, torrent.ID, Canceled)
	dataDir := filepath.Join(dir, torrent.ID)
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	payload := filepath.Join(dataDir, "payload.bin")
	if err := os.WriteFile(payload, []byte("keep torrent data"), 0600); err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Join(dir, "torrent")
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{".torrent", ".db"} {
		if err := os.WriteFile(filepath.Join(stateDir, torrent.ID+ext), []byte("Dexo state"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Delete(torrent.ID); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(payload); err != nil || string(data) != "keep torrent data" {
		t.Fatalf("torrent output changed: %q, %v", data, err)
	}
	for _, ext := range []string{".torrent", ".db"} {
		if _, err := os.Stat(filepath.Join(stateDir, torrent.ID+ext)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("torrent state %s survived: %v", ext, err)
		}
	}
}

func TestDeleteRollsBackWhenJobStoreCannotBeWritten(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	j, err := m.Add("https://example.com/file", filepath.Join(dir, "file.bin"), 1)
	if err != nil {
		t.Fatal(err)
	}
	setHistoryState(t, m, j.ID, Completed)
	m.path = filepath.Join(dir, "missing-directory", "jobs.json")
	if res := deleteRequest(m, "secret", j.ID); res.Code != http.StatusInternalServerError {
		t.Fatalf("save failure status %d", res.Code)
	}
	if stored, err := m.Get(j.ID); err != nil || stored.State != Completed {
		t.Fatalf("failed persistence lost job: %+v, %v", stored, err)
	}
}

func TestDeleteSkipsMalformedJobIDCleanup(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	j := &Job{ID: "not-a-generated-id", Type: "file", URL: "https://example.com/file", Output: filepath.Join(dir, "file.bin"), State: Completed}
	m.jobs[j.ID] = j
	if err := m.saveLocked(); err != nil {
		t.Fatal(err)
	}
	partial := partialPath(*j)
	if err := os.WriteFile(partial, []byte("leave"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partial+".json", []byte(`{"url":"https://example.com/file"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(j.ID); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(partial); err != nil || strings.TrimSpace(string(data)) != "leave" {
		t.Fatalf("unexpected cleanup of untrusted ID path: %q, %v", data, err)
	}
}
