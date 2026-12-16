package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func doctorTestEnv(t *testing.T, goos string) (doctorEnv, string) {
	t.Helper()
	root := t.TempDir()
	exe := filepath.Join(root, doctorProgram(goos, "dxo"))
	for _, name := range []string{exe, filepath.Join(root, doctorProgram(goos, "dexo-desktop")), filepath.Join(root, doctorProgram(goos, "dexo-native-host"))} {
		if err := os.WriteFile(name, []byte("binary"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	env := doctorEnv{
		goos: goos, home: root, executable: exe,
		readFile: os.ReadFile, stat: os.Stat,
		lookPath: func(string) (string, error) { return "/fake/yt-dlp", nil },
		version:  func(context.Context, string) (string, error) { return "2026.12.01", nil },
		service:  func(context.Context, string) (bool, error) { return true, nil },
		registry: func(context.Context, string) (string, bool, error) { return "", false, nil },
	}
	return env, root
}

func TestDoctorReadOnlyAndNoSecrets(t *testing.T) {
	env, root := doctorTestEnv(t, "linux")
	dir := filepath.Join(root, "state")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("a", 64)
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := runDoctor(context.Background(), dir, &output, env); err != nil {
		t.Fatal(err)
	}
	got := output.String()
	for _, want := range []string{"CLI/service binary: OK", "Desktop binary: OK", "yt-dlp: OK (2026.12.01)", "ffmpeg: found", "ffprobe: found", "Local service: running", "Chrome: not registered"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q from %q", want, got)
		}
	}
	if strings.Contains(got, token) {
		t.Fatal("token leaked")
	}
	if _, err := os.Stat(filepath.Join(dir, "jobs.json")); !os.IsNotExist(err) {
		t.Fatal("doctor changed service state")
	}
}

func TestDoctorReportsMissingSiteDependencies(t *testing.T) {
	env, root := doctorTestEnv(t, "linux")
	env.lookPath = func(name string) (string, error) {
		if name == "ffprobe" {
			return "", os.ErrNotExist
		}
		return "/fake/" + name, nil
	}
	var output bytes.Buffer
	if err := runDoctor(context.Background(), filepath.Join(root, "state"), &output, env); err != nil {
		t.Fatal(err)
	}
	if got := output.String(); !strings.Contains(got, "ffmpeg: found") || !strings.Contains(got, "ffprobe: missing") {
		t.Fatalf("missing dependency status: %s", got)
	}
}

func TestDoctorRejectsUntrustedVersionAndManifest(t *testing.T) {
	env, root := doctorTestEnv(t, "linux")
	env.version = func(context.Context, string) (string, error) { return "2026.12\nSECRET=value", nil }
	manifest := doctorManifestPath("linux", root, "chrome")
	missingHost := filepath.Join(root, "missing", "secret")
	if err := os.MkdirAll(filepath.Dir(manifest), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte(`{"name":"net.getdexo.bridge","type":"stdio","path":`+quoteJSON(missingHost)+`,"allowed_origins":["chrome-extension://abc/"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := runDoctor(context.Background(), filepath.Join(root, "state"), &output, env); err != nil {
		t.Fatal(err)
	}
	got := output.String()
	if strings.Contains(got, "SECRET") || strings.Contains(got, missingHost) {
		t.Fatal("untrusted diagnostic data leaked")
	}
	if !strings.Contains(got, "version check failed") || !strings.Contains(got, "host binary missing") {
		t.Fatalf("unexpected output: %s", got)
	}
}

func TestDoctorBrowserManifestAndWindowsRegistry(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		t.Run(goos, func(t *testing.T) {
			env, root := doctorTestEnv(t, goos)
			manifest := doctorManifestPath(goos, root, "firefox")
			if err := os.MkdirAll(filepath.Dir(manifest), 0700); err != nil {
				t.Fatal(err)
			}
			data := `{"name":"net.getdexo.bridge","type":"stdio","path":` + quoteJSON(filepath.Join(root, doctorProgram(goos, "dexo-native-host"))) + `,"allowed_extensions":["bridge@getdexo.net"]}`
			if err := os.WriteFile(manifest, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if goos == "windows" {
				env.registry = func(context.Context, string) (string, bool, error) { return manifest, true, nil }
			}
			if got := doctorBrowser(context.Background(), env, "firefox"); got != "registered" {
				t.Fatalf("got %q", got)
			}
			if goos == "windows" {
				env.registry = func(context.Context, string) (string, bool, error) { return `C:\foreign\host.json`, true, nil }
				if got := doctorBrowser(context.Background(), env, "firefox"); !strings.Contains(got, "points elsewhere") {
					t.Fatalf("got %q", got)
				}
			}
		})
	}
}

func quoteJSON(s string) string {
	var b bytes.Buffer
	for _, c := range s {
		switch c {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		default:
			b.WriteRune(c)
		}
	}
	return `"` + b.String() + `"`
}
