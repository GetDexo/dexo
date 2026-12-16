package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	if !strings.Contains(strings.Join(cmd.Env, "\n"), "DEXO_SHORTCUT_ICON="+shortcutIconPath(target)) {
		t.Fatal("icon path not passed intact via environment")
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
	if err := verifyShortcutIcon(alias, target); err != nil {
		t.Fatalf("same icon with different spelling rejected: %v", err)
	}
	if err := verifyShortcutIcon(alias+",0", target); err != nil {
		t.Fatalf("zero-index icon location rejected: %v", err)
	}
	if err := verifyShortcutIcon(other, target); err == nil {
		t.Fatal("different icon accepted")
	}
}

func TestWindowsShortcutUpgradeAddsIcon(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Shell Link only")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	source := fixture(t)
	target := filepath.Join(t.TempDir(), "app")
	if err := installFrom(source, target, browserOptions{desktop: true}); err != nil {
		t.Fatal(err)
	}
	spec, err := desktopSpec(target, "windows")
	if err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(filepath.Dir(spec.path), "legacy.lnk")
	legacy := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `$ErrorActionPreference='Stop'; $shell=New-Object -ComObject WScript.Shell; $link=$shell.CreateShortcut($env:DEXO_SHORTCUT_PATH); $link.TargetPath=$env:DEXO_SHORTCUT_TARGET; $link.Arguments=''; $link.WorkingDirectory=[System.IO.Path]::GetDirectoryName($env:DEXO_SHORTCUT_TARGET); $link.Description='Dexo download manager'; $link.Save()`)
	legacy.Env = append(os.Environ(), "DEXO_SHORTCUT_PATH="+legacyPath, "DEXO_SHORTCUT_TARGET="+filepath.Join(target, "dexo-desktop.exe"))
	if output, err := legacy.CombinedOutput(); err != nil {
		t.Fatalf("create legacy shortcut: %s: %v", output, err)
	}
	if err := os.Remove(spec.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(legacyPath, spec.path); err != nil {
		t.Fatal(err)
	}
	oldReceipt, err := readReceipt(target)
	if err != nil {
		t.Fatal(err)
	}
	oldReceipt.DesktopSHA256, err = shortcutDigest(spec.path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(oldReceipt, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, markerName), append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err := installFrom(source, target, browserOptions{}); err != nil {
		t.Fatalf("upgrade of owned iconless shortcut: %v", err)
	}
	if err := verifyWindowsShortcut(target, spec.path); err != nil {
		t.Fatalf("upgraded shortcut ownership: %v", err)
	}
	readIcon := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `$shell=New-Object -ComObject WScript.Shell; $shell.CreateShortcut($env:DEXO_SHORTCUT_PATH).IconLocation`)
	readIcon.Env = append(os.Environ(), "DEXO_SHORTCUT_PATH="+spec.path)
	location, err := readIcon.CombinedOutput()
	if err != nil {
		t.Fatalf("read shortcut icon: %s: %v", location, err)
	}
	if err := verifyShortcutIcon(strings.TrimSpace(string(location)), filepath.Join(target, "assets", "Dexo.ico")); err != nil {
		t.Fatal(err)
	}
	if err := uninstallFrom(target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsShortcutSurvivesFailedUpgrade(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Shell Link only")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	source := fixture(t)
	target := filepath.Join(t.TempDir(), "app")
	if err := installFrom(source, target, browserOptions{desktop: true}); err != nil {
		t.Fatal(err)
	}
	spec, err := desktopSpec(target, "windows")
	if err != nil {
		t.Fatal(err)
	}
	oldDigest, err := shortcutDigest(spec.path)
	if err != nil {
		t.Fatal(err)
	}
	// The fixture's host installer is deliberately non-executable. Browser
	// registration fails after the file swap, before shortcut migration.
	err = installFrom(source, target, browserOptions{firefox: true})
	if err == nil || !strings.Contains(err.Error(), "upgrade rolled back") {
		t.Fatalf("expected rollback after host registration failure, got %v", err)
	}
	if err := verifyInstalled(target); err != nil {
		t.Fatalf("restored install: %v", err)
	}
	if err := verifyWindowsShortcut(target, spec.path); err != nil {
		t.Fatalf("restored shortcut ownership: %v", err)
	}
	gotDigest, err := shortcutDigest(spec.path)
	if err != nil {
		t.Fatal(err)
	}
	if gotDigest != oldDigest {
		t.Fatalf("shortcut changed during failed upgrade: %s != %s", gotDigest, oldDigest)
	}
	if err := uninstallFrom(target, browserOptions{}); err != nil {
		t.Fatalf("uninstall restored version: %v", err)
	}
}
