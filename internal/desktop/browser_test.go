package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFindBrowserAcrossSupportedPlatforms(t *testing.T) {
	const url = "http://127.0.0.1:39009/ui/#code=one-time-launch-code"
	tests := []struct {
		goos string
		env  map[string]string
		path string
		want string
	}{
		{"darwin", map[string]string{"HOME": "/home/test"}, filepath.Join("/Applications", "Google Chrome.app", "Contents", "MacOS", "Google Chrome"), ""},
		{"linux", nil, "/usr/bin/chromium", "chromium"},
		{"windows", map[string]string{"ProgramFiles": `C:\Program Files`}, filepath.Join(`C:\Program Files`, "Microsoft", "Edge", "Application", "msedge.exe"), ""},
	}
	for _, tc := range tests {
		t.Run(tc.goos, func(t *testing.T) {
			getenv := func(name string) string { return tc.env[name] }
			lookPath := func(name string) (string, error) {
				if name == tc.want {
					return tc.path, nil
				}
				return "", errors.New("not installed")
			}
			isFile := func(path string) bool { return path == tc.path }
			command, ok := findBrowser(tc.goos, url, getenv, lookPath, isFile)
			if !ok || command.path != tc.path || !reflect.DeepEqual(command.args, []string{"--app=" + url}) {
				t.Fatalf("command = %+v, available = %v", command, ok)
			}
		})
	}
}

func TestFindBrowserFallbackWhenNoAppBrowser(t *testing.T) {
	lookup := func(string) (string, error) { return "", os.ErrNotExist }
	if _, ok := findBrowser("linux", "http://127.0.0.1/ui/", func(string) string { return "" }, lookup, func(string) bool { return false }); ok {
		t.Fatal("found an app browser that is not installed")
	}
	if _, ok := findBrowser("freebsd", "http://127.0.0.1/ui/", func(string) string { return "" }, lookup, func(string) bool { return false }); ok {
		t.Fatal("unsupported OS should use default browser fallback")
	}
}

func TestCLICommandRequiresAdjacentCLI(t *testing.T) {
	dir := t.TempDir()
	launcher := filepath.Join(dir, "dexo-desktop")
	if _, _, err := CLICommand(launcher, "linux"); !errors.Is(err, ErrMissingCLI) {
		t.Fatalf("missing CLI: %v", err)
	}
	for _, tc := range []struct{ goos, name string }{{"linux", "dxo"}, {"darwin", "dxo"}, {"windows", "dxo.exe"}} {
		path := filepath.Join(dir, tc.name)
		if err := os.WriteFile(path, []byte("test"), 0700); err != nil {
			t.Fatal(err)
		}
		got, args, err := CLICommand(launcher, tc.goos)
		if err != nil || got != path || !reflect.DeepEqual(args, []string{"ui", "-window"}) {
			t.Fatalf("%s: path=%q args=%v err=%v", tc.goos, got, args, err)
		}
	}
}
