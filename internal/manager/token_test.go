package manager

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTokenRejectsNonRegularExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Token(dir); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("expected non-regular token error, got %v", err)
	}
}

func TestTokenRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte(strings.Repeat("a", 64)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "token")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := Token(dir); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("expected symlink token error, got %v", err)
	}
}

func TestTokenRejectsGroupReadableFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits are not a Windows ACL check")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "token")
	if err := os.WriteFile(path, []byte(strings.Repeat("a", 64)+"\n"), 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := Token(dir); err == nil || !strings.Contains(err.Error(), "readable by other users") {
		t.Fatalf("expected insecure token permissions error, got %v", err)
	}
}

func TestTokenRejectsOversizedFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte(strings.Repeat("a", 1024*1024)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Token(dir); err == nil || !strings.Contains(err.Error(), "invalid service token") {
		t.Fatalf("expected oversized token error, got %v", err)
	}
}
