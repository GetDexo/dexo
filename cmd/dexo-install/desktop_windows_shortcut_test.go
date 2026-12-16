package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsShortcutCommandNeverInterpolatesPaths(t *testing.T) {
	path := `C:\Users\A'; Write-Host PWNED; '\Dexo.lnk`
	target := `C:\Program Files\Dexo\$(evil)\dexo-desktop.exe`
	cmd := shortcutCommand(path, target)
	args := strings.Join(cmd.Args, " ")
	if strings.Contains(args, path) || strings.Contains(args, target) || !strings.Contains(args, "-NonInteractive") {
		t.Fatalf("unsafe shortcut command: %v", cmd.Args)
	}
	if !strings.Contains(strings.Join(cmd.Env, "\n"), "DEXO_SHORTCUT_PATH="+path) || !strings.Contains(strings.Join(cmd.Env, "\n"), "DEXO_SHORTCUT_TARGET="+target) {
		t.Fatal("paths not passed intact via environment")
	}
	if strings.Contains(createShortcutScript, path) || strings.Contains(createShortcutScript, target) {
		t.Fatal("user path interpolated into script")
	}
}

func TestWindowsShortcutOwnershipIsHashBound(t *testing.T) {
	home := t.TempDir()
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	target := filepath.Join(home, "app")
	if err := os.MkdirAll(target, 0700); err != nil {
		t.Fatal(err)
	}
	spec, err := launcherFor(target, home, "windows")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(spec.path), 0700); err != nil {
		t.Fatal(err)
	}
	content := []byte("example shortcut bytes")
	if err := os.WriteFile(spec.path, content, 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyWindowsShortcut(target, spec.path); err == nil {
		t.Fatal("accepted shortcut without receipt")
	}
	sum := sha256.Sum256(content)
	receipt := receipt{Format: 1, Files: map[string]string{"dummy": "hash"}, Desktop: true, DesktopSHA256: hex.EncodeToString(sum[:])}
	data, _ := json.Marshal(receipt)
	if err := os.WriteFile(filepath.Join(target, markerName), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyWindowsShortcut(target, spec.path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(spec.path, []byte("modified shortcut"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyWindowsShortcut(target, spec.path); err == nil {
		t.Fatal("accepted modified shortcut")
	}
}

func TestShortcutTargetUsesFileIdentity(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	alias := filepath.Join(dir, "alias")
	other := filepath.Join(dir, "other")
	if err := os.WriteFile(target, []byte("target"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(target, alias); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	if err := os.WriteFile(other, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyShortcutTarget(alias, target); err != nil {
		t.Fatalf("same file with different spelling rejected: %v", err)
	}
	if err := verifyShortcutTarget(other, target); err == nil {
		t.Fatal("different target accepted")
	}
}
