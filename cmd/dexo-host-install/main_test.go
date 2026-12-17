package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestRestrictions(t *testing.T) {
	id := strings.Repeat("a", 32)
	chrome, err := newManifest("/tmp/dexo-native-host", "chrome", id)
	if err != nil || len(chrome.AllowedOrigins) != 1 || chrome.AllowedOrigins[0] != "chrome-extension://"+id+"/" {
		t.Fatalf("Chrome manifest: %+v, %v", chrome, err)
	}
	if len(chrome.AllowedExtensions) != 0 {
		t.Fatal("Chrome manifest allowed Firefox extensions")
	}
	firefox, err := newManifest("/tmp/dexo-native-host", "firefox", "bridge@getdexo.net")
	if err != nil || len(firefox.AllowedExtensions) != 1 || len(firefox.AllowedOrigins) != 0 {
		t.Fatalf("Firefox manifest: %+v, %v", firefox, err)
	}
	if _, err := newManifest("/tmp/dexo-native-host", "chrome", "invalid"); err == nil {
		t.Fatal("invalid extension ID accepted")
	}
}

func TestInstallPreflightsAllBrowsersBeforeWriting(t *testing.T) {
	home := t.TempDir()
	host := filepath.Join(home, "dexo-native-host")
	if err := os.WriteFile(host, []byte("host"), 0700); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	chromePath, err := manifestPathForOS(home, "chrome", "linux")
	if err != nil {
		t.Fatal(err)
	}
	if err := installInto(host, id, "invalid", false, home, "linux", nil); err == nil {
		t.Fatal("accepted invalid Edge ID")
	}
	if _, err := os.Stat(chromePath); !os.IsNotExist(err) {
		t.Fatalf("Chrome registration was written before Edge ID validation: %v", err)
	}

	edgePath, err := manifestPathForOS(home, "edge", "linux")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(edgePath), 0700); err != nil {
		t.Fatal(err)
	}
	foreign := []byte(`{"name":"someone.else","path":"/bin/false","type":"stdio"}`)
	if err := os.WriteFile(edgePath, foreign, 0600); err != nil {
		t.Fatal(err)
	}
	if err := installInto(host, id, id, false, home, "linux", nil); err == nil {
		t.Fatal("accepted foreign Edge manifest")
	}
	if _, err := os.Stat(chromePath); !os.IsNotExist(err) {
		t.Fatalf("Chrome registration was written before Edge ownership check: %v", err)
	}
	if data, err := os.ReadFile(edgePath); err != nil || string(data) != string(foreign) {
		t.Fatalf("foreign Edge manifest changed: %q, %v", data, err)
	}
}

func writeManifestForTest(t *testing.T, home, goos, browser string) string {
	t.Helper()
	path, err := manifestPathForOS(home, browser, goos)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	if browser == "firefox" {
		id = "bridge@getdexo.net"
	}
	m, err := newManifest(filepath.Join(home, "dexo-native-host"), browser, id)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUninstallIsSelectiveAndIdempotent(t *testing.T) {
	for _, goos := range []string{"darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			home := t.TempDir()
			chrome := writeManifestForTest(t, home, goos, "chrome")
			edge := writeManifestForTest(t, home, goos, "edge")
			for i := 0; i < 2; i++ {
				if err := uninstallFrom(home, goos, true, false, true, nil); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(chrome); !os.IsNotExist(err) {
				t.Fatalf("Chrome manifest still exists: %v", err)
			}
			if _, err := os.Stat(edge); err != nil {
				t.Fatalf("unselected Edge manifest removed: %v", err)
			}
		})
	}
}

func TestUninstallRefusesForeignManifest(t *testing.T) {
	home := t.TempDir()
	path := writeManifestForTest(t, home, "linux", "chrome")
	if err := os.WriteFile(path, []byte(`{"name":"someone.else","path":"/bin/false","type":"stdio"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := uninstallFrom(home, "linux", true, false, false, nil); err == nil {
		t.Fatal("removed foreign manifest")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("foreign manifest removed: %v", err)
	}
}

type fakeRegistry map[string]string

func (r fakeRegistry) QueryDefault(key string) (string, bool, error) {
	value, ok := r[key]
	return value, ok, nil
}
func (r fakeRegistry) DeleteDefault(key string) error { delete(r, key); return nil }

func TestWindowsInstallRefusesForeignRegistryValue(t *testing.T) {
	destination := `C:\Users\Test\AppData\Local\Dexo\NativeMessagingHosts\chrome\net.getdexo.bridge.json`
	registry := fakeRegistry{registryKey("chrome"): `C:\Other\net.getdexo.bridge.json`}
	if err := checkRegistrationOwnership(registry, "chrome", destination); err == nil {
		t.Fatal("accepted foreign registration")
	}
	registry[registryKey("chrome")] = destination
	if err := checkRegistrationOwnership(registry, "chrome", destination); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsInstallPreflightsAllRegistryValues(t *testing.T) {
	home := t.TempDir()
	host := filepath.Join(home, "dexo-native-host.exe")
	if err := os.WriteFile(host, []byte("host"), 0700); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	registry := fakeRegistry{registryKey("edge"): filepath.Join(home, "foreign-edge.json")}
	if err := installInto(host, id, id, false, home, "windows", registry); err == nil {
		t.Fatal("accepted foreign Edge registry value")
	}
	chromePath, err := manifestPathForOS(home, "chrome", "windows")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(chromePath); !os.IsNotExist(err) {
		t.Fatalf("Chrome registration was written before Edge registry check: %v", err)
	}
}

func TestWindowsUninstallChecksRegistryValue(t *testing.T) {
	home := t.TempDir()
	path := writeManifestForTest(t, home, "windows", "chrome")
	key := registryKey("chrome")
	registry := fakeRegistry{key: "C:\\Other\\manifest.json"}
	if err := uninstallFrom(home, "windows", true, false, false, registry); err == nil {
		t.Fatal("removed foreign registry value")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("manifest removed after mismatch: %v", err)
	}
	if registry[key] != "C:\\Other\\manifest.json" {
		t.Fatal("foreign registry value changed")
	}
	registry[key] = strings.ToUpper(path)
	if err := uninstallFrom(home, "windows", true, false, false, registry); err != nil {
		t.Fatal(err)
	}
	if _, ok := registry[key]; ok {
		t.Fatal("Dexo registry value remains")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("manifest remains: %v", err)
	}
	if err := uninstallFrom(home, "windows", true, false, false, registry); err != nil {
		t.Fatalf("second uninstall: %v", err)
	}
}

func TestWindowsUninstallClearsStaleOwnRegistryValue(t *testing.T) {
	home := t.TempDir()
	path, err := manifestPathForOS(home, "firefox", "windows")
	if err != nil {
		t.Fatal(err)
	}
	registry := fakeRegistry{registryKey("firefox"): path}
	if err := uninstallFrom(home, "windows", false, false, true, registry); err != nil {
		t.Fatal(err)
	}
	if _, ok := registry[registryKey("firefox")]; ok {
		t.Fatal("stale Dexo registry value remains")
	}
}

func TestWindowsPathAndKeys(t *testing.T) {
	dir, err := manifestRelativeDir("windows", "edge")
	if err != nil || dir != "AppData/Local/Dexo/NativeMessagingHosts/edge" {
		t.Fatalf("Windows relative path: %q, %v", dir, err)
	}
	if got := registryKey("edge"); got != `HKCU\Software\Microsoft\Edge\NativeMessagingHosts\net.getdexo.bridge` {
		t.Fatalf("Edge key: %q", got)
	}
	if got := registryKey("firefox"); got != `HKCU\Software\Mozilla\NativeMessagingHosts\net.getdexo.bridge` {
		t.Fatalf("Firefox key: %q", got)
	}
	if _, err := manifestRelativeDir("windows", "safari"); err == nil {
		t.Fatal("accepted unsupported browser")
	}
}
