package manager

import (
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
