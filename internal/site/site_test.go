package site

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestArgs(t *testing.T) {
	dir := t.TempDir()
	got, err := (Config{URL: "https://example.com/watch?v=1", Dir: dir}).Args()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--quiet", "--paths", dir, "--print", "after_move:filepath", "--no-playlist", "--", "https://example.com/watch?v=1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %q; want %q", got, want)
	}
}

func TestRunWithResultCapturesCompletedFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin := t.TempDir()
	path := filepath.Join(bin, "yt-dlp")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf '%s\\n' '/tmp/first video.mp4' '/tmp/second.mp4'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	files, err := RunWithResult(context.Background(), Config{URL: "https://example.com/watch", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(files, []string{"/tmp/first video.mp4", "/tmp/second.mp4"}) {
		t.Fatalf("files = %q", files)
	}
}

func TestRunWithResultIncludesExtractorError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte("#!/bin/sh\necho 'unsupported site' >&2\nexit 2\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	_, err := RunWithResult(context.Background(), Config{URL: "https://example.com/watch", Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "unsupported site") {
		t.Fatalf("error = %v", err)
	}
}

func TestRejectsInvalidInput(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []Config{
		{URL: "file:///etc/passwd", Dir: dir},
		{URL: "https://example.com", Dir: filepath.Join(dir, "missing")},
	} {
		if _, err := c.Args(); err == nil {
			t.Fatalf("expected error for %+v", c)
		}
	}
}
