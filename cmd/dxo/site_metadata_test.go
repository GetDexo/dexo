package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDirectMetadataOnlySiteCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin, output := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte("#!/bin/sh\nprintf '%s\\n' '{\"id\":\"direct-1\"}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("DEXO_HOME", t.TempDir())
	if err := run(context.Background(), []string{"site", "-metadata-only", "-dir", output, "https://example.com/watch"}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(output)
	if err != nil || len(entries) != 1 || !strings.HasSuffix(entries[0].Name(), ".info.json") {
		t.Fatalf("metadata files = %v, %v", entries, err)
	}
	if err := run(context.Background(), []string{"site", "-metadata-only", "-format", "18", "-dir", output, "https://example.com/watch"}); err == nil {
		t.Fatal("accepted media format on metadata-only command")
	}
}

func TestDirectAudioSiteCommandReportsMissingFFmpeg(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte("#!/bin/sh\necho unexpected-extractor-run >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("DEXO_HOME", t.TempDir())
	err := run(context.Background(), []string{"site", "-audio-format", "mp3", "-dir", t.TempDir(), "https://example.com/watch"})
	if err == nil || !strings.Contains(err.Error(), "ffmpeg and ffprobe") || strings.Contains(err.Error(), "unexpected-extractor-run") {
		t.Fatalf("missing FFmpeg error = %v", err)
	}
}
