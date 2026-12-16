package manager

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenRejectsNullJobRecord(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "jobs.json"), []byte(`[null]`), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := Open(dir)
	if err == nil || !strings.Contains(err.Error(), "invalid job record") {
		t.Fatalf("Open error = %v, want invalid record", err)
	}
}

func TestOpenRejectsDuplicateIDsWithoutDiscardingQueue(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddSite("https://example.com/first", dir, false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddSite("https://example.com/second", dir, false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "jobs.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var jobs []storedJob
	if err := json.Unmarshal(data, &jobs); err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 {
		t.Fatalf("stored jobs = %d", len(jobs))
	}
	jobs[1].ID = jobs[0].ID
	corrupt, err := json.Marshal(jobs)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "duplicate job ID") {
		t.Fatalf("reopen duplicate queue = %v", err)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(corrupt) {
		t.Fatalf("reopen changed snapshot: %v", err)
	}
}

func TestOpenRejectsPathLikeJobIDBeforeCleanup(t *testing.T) {
	dir := t.TempDir()
	outputDir := filepath.Join(dir, "downloads")
	if err := os.Mkdir(outputDir, 0700); err != nil {
		t.Fatal(err)
	}
	id := "a/../../victim"
	victim := filepath.Clean(filepath.Join(outputDir, ".dexo-"+id+".part"))
	if err := os.WriteFile(victim, []byte("keep unrelated file"), 0600); err != nil {
		t.Fatal(err)
	}
	jobs := []storedJob{{Job: Job{ID: id, Type: "file", URL: "https://example.com/file", Output: filepath.Join(outputDir, "file.bin"), State: Queued}}}
	data, err := json.Marshal(jobs)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jobs.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "invalid job ID") {
		t.Fatalf("reopen path-like job ID = %v", err)
	}
	if got, err := os.ReadFile(victim); err != nil || string(got) != "keep unrelated file" {
		t.Fatalf("unrelated file changed: %q, %v", got, err)
	}
}
