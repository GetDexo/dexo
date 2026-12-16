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

func TestWindowsAutostartRegistryOwnership(t *testing.T) {
	keyPath := fmt.Sprintf(`Software\DexoAutostartTest\%d-%d`, os.Getpid(), time.Now().UnixNano())
	name := "DexoService"
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, keyPath) })
	target := filepath.Join(t.TempDir(), "Dexo")
	if err := verifyWindowsAutostartKey(target, keyPath, name); err != nil {
		t.Fatal(err)
	}
	if err := installWindowsAutostartKey(target, keyPath, name); err != nil {
		t.Fatal(err)
	}
	if err := installWindowsAutostartKey(target, keyPath, name); err != nil {
		t.Fatalf("repeat install: %v", err)
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	want, err := windowsRunCommand(target)
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := key.GetStringValue(name); err != nil || got != want {
		t.Fatalf("Run value = %q, %v; want %q", got, err, want)
	}
	if err := key.SetStringValue(name, `"C:\Other\dxo.exe" serve`); err != nil {
		t.Fatal(err)
	}
	key.Close()
	if err := removeWindowsAutostartKey(target, keyPath, name); err == nil {
		t.Fatal("removed foreign Run value")
	}
	key, err = registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := key.SetStringValue(name, want); err != nil {
		t.Fatal(err)
	}
	key.Close()
	if err := removeWindowsAutostartKey(target, keyPath, name); err != nil {
		t.Fatal(err)
	}
	if err := removeWindowsAutostartKey(target, keyPath, name); err != nil {
		t.Fatalf("repeat removal: %v", err)
	}
}
