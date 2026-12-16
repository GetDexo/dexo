package manager

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestBeginShutdownRejectsNewJobs(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.BeginShutdown()
	if _, err := m.Add("https://example.com/file", filepath.Join(t.TempDir(), "file"), 1); err == nil || !strings.Contains(err.Error(), "shutting down") {
		t.Fatalf("new job after shutdown = %v", err)
	}
}
