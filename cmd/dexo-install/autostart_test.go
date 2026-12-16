package main

import (
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// This validates the entry produced by an actual helper-managed install with
// the platform parser. It does not log in or launch the background process.
func TestNativeAutostartEntrySmoke(t *testing.T) {
	var validator string
	switch runtime.GOOS {
	case "darwin":
		validator = "plutil"
	case "linux":
		validator = "desktop-file-validate"
	default:
		t.Skip("native file autostart exists only on macOS and Linux")
	}
	if _, err := exec.LookPath(validator); err != nil {
		t.Skipf("%s is unavailable: %v", validator, err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	target := filepath.Join(home, "installed", "Dexo")
	if err := installFrom(fixture(t), target, browserOptions{autostart: true}); err != nil {
		t.Fatal(err)
	}
	spec, err := autostartFor(target, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{spec.path}
	if runtime.GOOS == "darwin" {
		args = append([]string{"-lint"}, args...)
	}
	if output, err := exec.Command(validator, args...).CombinedOutput(); err != nil {
		t.Fatalf("%s rejected installed autostart entry: %s: %v", validator, output, err)
	}
	if _, err := os.Stat(filepath.Join(target, "dxo")); err != nil {
		t.Fatalf("autostart executable missing: %v", err)
	}
	if err := uninstallFrom(target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestAutostartSpecs(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	home := t.TempDir()
	target := filepath.Join(home, "Dexo & tools")
	mac, err := autostartSpec(target, home, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	if mac.path != filepath.Join(home, "Library", "LaunchAgents", "net.getdexo.service.plist") || !strings.Contains(string(mac.data), "Dexo &amp; tools") {
		t.Fatalf("unexpected LaunchAgent: %s, %s", mac.path, mac.data)
	}
	var parsed any
	if err := xml.Unmarshal(mac.data, &parsed); err != nil {
		t.Fatalf("invalid LaunchAgent XML: %v", err)
	}
	linux, err := autostartSpec(target, home, "linux")
	if err != nil {
		t.Fatal(err)
	}
	expectedExec := strings.ReplaceAll(filepath.Join(target, "dxo"), `\`, `\\`)
	if linux.path != filepath.Join(home, ".config", "autostart", "net.getdexo.service.desktop") || !strings.Contains(string(linux.data), "\""+expectedExec+"\" serve") {
		t.Fatalf("unexpected Linux desktop autostart: %s, %s", linux.path, linux.data)
	}
	if _, err := autostartSpec(filepath.Join(home, "bad\nname"), home, "darwin"); err == nil {
		t.Fatal("accepted control character in executable path")
	}
	if _, err := windowsRunCommand(filepath.Join(home, `bad"name`)); err == nil {
		t.Fatal("accepted quote in Windows Run command")
	}
}

func TestAutostartLifecycleAndOwnership(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file-based autostart is macOS/Linux only")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	source := fixture(t)
	target := filepath.Join(home, "installed", "Dexo")
	if err := installFrom(source, target, browserOptions{autostart: true}); err != nil {
		t.Fatal(err)
	}
	spec, err := autostartFor(target, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(spec.path); err != nil || string(data) != string(spec.data) {
		t.Fatalf("autostart entry mismatch: %v", err)
	}
	receipt, err := readReceipt(target)
	if err != nil || !receipt.Autostart {
		t.Fatalf("missing autostart receipt: %+v, %v", receipt, err)
	}
	if err := installFrom(source, target, browserOptions{}); err != nil {
		t.Fatalf("upgrade should preserve autostart: %v", err)
	}
	if err := os.WriteFile(spec.path, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := uninstallFrom(target, browserOptions{}); err == nil {
		t.Fatal("removed installation with modified autostart entry")
	}
	if err := installFrom(source, target, browserOptions{}); err == nil {
		t.Fatal("upgrade overwrote modified autostart entry")
	}
	if data, err := os.ReadFile(spec.path); err != nil || string(data) != "foreign" {
		t.Fatalf("modified entry changed: %q, %v", data, err)
	}
	if err := os.WriteFile(spec.path, spec.data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := uninstallFrom(target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(spec.path); !os.IsNotExist(err) {
		t.Fatalf("autostart entry was not removed: %v", err)
	}
}

func TestAutostartRefusesForeignEntryAndSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file-based autostart is macOS/Linux only")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	target := filepath.Join(home, "installed", "Dexo")
	spec, err := autostartFor(target, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(spec.path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(spec.path, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := installFrom(fixture(t), target, browserOptions{autostart: true}); err == nil {
		t.Fatal("overwrote foreign autostart entry")
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("install should not have started: %v", err)
	}
	if err := os.Remove(spec.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "foreign"), spec.path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := verifyAutostart(target, runtime.GOOS); err == nil {
		t.Fatal("accepted symlink autostart entry")
	}
}

func TestLinuxAutostartFileLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux XDG file paths use POSIX separators")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	target := filepath.Join(home, "app")
	for i := 0; i < 2; i++ {
		if err := installAutostart(target, "linux"); err != nil {
			t.Fatalf("install %d: %v", i, err)
		}
	}
	spec, err := autostartFor(target, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(spec.path); err != nil || string(data) != string(spec.data) {
		t.Fatalf("XDG entry mismatch: %q, %v", data, err)
	}
	if err := removeAutostart(target, "linux"); err != nil {
		t.Fatal(err)
	}
	if err := removeAutostart(target, "linux"); err != nil {
		t.Fatalf("repeat removal: %v", err)
	}
}
