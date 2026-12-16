//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func TestStatusReadOnlyWindows(t *testing.T) {
	target := filepath.Join(t.TempDir(), "missing")
	status, err := collectStatus(target)
	if err != nil {
		t.Fatal(err)
	}
	if status.Files.State != "not_installed" {
		t.Fatalf("missing installation: %+v", status)
	}
	if status.Desktop.State == "" || status.Autostart.State == "" {
		t.Fatalf("missing component states: %+v", status)
	}
}

func TestStatusReadsWindowsRegistryWithoutChangingIt(t *testing.T) {
	path := fmt.Sprintf(`Software\DexoStatusTest\%d-%d`, os.Getpid(), time.Now().UnixNano())
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, path) })
	if _, found, err := readRegistryString(path, "DexoService"); err != nil || found {
		t.Fatalf("absent registry value: found=%v, err=%v", found, err)
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := key.SetStringValue("DexoService", `"C:\Dexo\dxo.exe" serve`); err != nil {
		t.Fatal(err)
	}
	key.Close()
	before, found, err := readRegistryString(path, "DexoService")
	if err != nil || !found {
		t.Fatalf("existing registry value: found=%v, err=%v", found, err)
	}
	after, found, err := readRegistryString(path, "DexoService")
	if err != nil || !found || after != before {
		t.Fatalf("read changed registry value: before=%q after=%q found=%v err=%v", before, after, found, err)
	}
}
