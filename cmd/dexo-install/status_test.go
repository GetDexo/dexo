package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestStatusDistinguishesAbsentHealthyAndModified(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file launcher fixture uses Unix home paths")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	target := filepath.Join(home, "installed", "Dexo")
	status, err := collectStatus(target)
	if err != nil {
		t.Fatal(err)
	}
	if status.Files.State != "not_installed" || status.Desktop.State != "absent" || status.Autostart.State != "absent" {
		t.Fatalf("unexpected absent status: %+v", status)
	}
	if err := os.MkdirAll(target, 0700); err != nil {
		t.Fatal(err)
	}
	status, err = collectStatus(target)
	if err != nil || status.Files.State != "foreign" {
		t.Fatalf("foreign directory: %+v, %v", status.Files, err)
	}
	if err := os.RemoveAll(target); err != nil {
		t.Fatal(err)
	}
	if err := installFrom(fixture(t), target, browserOptions{desktop: true, autostart: true}); err != nil {
		t.Fatal(err)
	}
	status, err = collectStatus(target)
	if err != nil {
		t.Fatal(err)
	}
	if status.Files.State != "ok" || status.Desktop.State != "ok" || !status.Desktop.Expected || status.Autostart.State != "ok" || !status.Autostart.Expected {
		t.Fatalf("healthy installation: %+v", status)
	}
	manifest, err := hostManifestPath("firefox")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(manifest), 0700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]string{"name": "net.getdexo.bridge", "type": "stdio", "path": filepath.Join(target, program("dexo-native-host"))})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, data, 0600); err != nil {
		t.Fatal(err)
	}
	status, err = collectStatus(target)
	if err != nil || status.Browsers["firefox"].State != "ok" {
		t.Fatalf("browser registration: %+v, %v", status.Browsers, err)
	}
	if err := os.WriteFile(filepath.Join(target, "README.md"), []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte(`{"name":"other","path":"/other","type":"stdio"}`), 0600); err != nil {
		t.Fatal(err)
	}
	status, err = collectStatus(target)
	if err != nil || status.Files.State != "modified" || status.Browsers["firefox"].State != "foreign" {
		t.Fatalf("modified and foreign status: %+v, %v", status, err)
	}
	desktop, err := desktopSpec(target, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(desktop.path); err != nil {
		t.Fatal(err)
	}
	autostart, err := autostartFor(target, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(autostart.path); err != nil {
		t.Fatal(err)
	}
	status, err = collectStatus(target)
	if err != nil || status.Desktop.State != "missing" || status.Autostart.State != "missing" {
		t.Fatalf("missing expected entries: %+v, %v", status, err)
	}
	var text bytes.Buffer
	if err := printStatus(&text, status, false); err != nil || !strings.Contains(text.String(), "Files:") || !strings.Contains(text.String(), "Firefox:") {
		t.Fatalf("text output: %q, %v", text.String(), err)
	}
	var raw bytes.Buffer
	if err := printStatus(&raw, status, true); err != nil {
		t.Fatal(err)
	}
	var decoded installStatus
	if err := json.Unmarshal(raw.Bytes(), &decoded); err != nil || decoded.Files.State != "modified" {
		t.Fatalf("JSON output: %s, %v", raw.String(), err)
	}
}
