package site

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFindToolInKnownDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "bin")
	want := filepath.Join(dir, "yt-dlp")
	look := func(path string) (string, error) {
		if path == want {
			return path, nil
		}
		return "", exec.ErrNotFound
	}
	got, err := findToolInDirs("yt-dlp", exec.ErrNotFound, []string{"/missing", dir}, look)
	if err != nil || got != want {
		t.Fatalf("fallback tool = %q, %v; want %q", got, err, want)
	}
	got, err = findToolInDirs("ffmpeg", exec.ErrNotFound, []string{dir}, look)
	if got != "" || !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("missing tool = %q, %v", got, err)
	}
}

func TestToolDirectoriesCoverDesktopInstallers(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	for _, tc := range []struct {
		goos string
		want string
	}{
		{"darwin", "/opt/homebrew/bin"},
		{"linux", "/home/linuxbrew/.linuxbrew/bin"},
		{"windows", filepath.Join(home, "scoop", "shims")},
	} {
		found := false
		for _, dir := range toolDirs(tc.goos, home) {
			if dir == tc.want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s search directories do not include %q", tc.goos, tc.want)
		}
	}
}

func TestSiteRunFindsLocalToolsWithMinimalPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell fixture")
	}
	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin")
	output := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(output, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(output, "media.bin")
	if err := os.WriteFile(file, []byte("site fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"ffmpeg", "ffprobe", "deno", "node"} {
		content := "#!/bin/sh\nexit 0\n"
		if tool == "node" {
			content = "#!/bin/sh\nprintf 'v22.3.0\\n'\n"
		}
		if err := os.WriteFile(filepath.Join(bin, tool), []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
	}
	script := "#!/bin/sh\ncommand -v ffmpeg >/dev/null || exit 91\ncommand -v ffprobe >/dev/null || exit 92\ncommand -v deno >/dev/null || exit 93\ncommand -v node >/dev/null || exit 94\nprintf 'DEXO_FILE\\t%s\\n' \"$DEXO_SITE_OUTPUT\"\n"
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", filepath.Join(home, "empty-bin"))
	t.Setenv("DEXO_SITE_OUTPUT", file)
	got, err := FindTool("yt-dlp")
	if err != nil || got != filepath.Join(bin, "yt-dlp") {
		t.Fatalf("yt-dlp discovery = %q, %v", got, err)
	}
	files, err := RunWithResult(context.Background(), Config{URL: "https://example.com/media", Dir: output, AudioFormat: "mp3"})
	if err != nil || len(files) != 1 || files[0] != file {
		t.Fatalf("site result = %q, %v", files, err)
	}
	if path := strings.Join(toolDirs(runtime.GOOS, home), string(os.PathListSeparator)); !strings.Contains(path, bin) {
		t.Fatalf("user bin missing from search paths: %s", path)
	}
}
