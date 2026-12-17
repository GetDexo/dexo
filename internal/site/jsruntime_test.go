package site

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSupportedNodeVersion(t *testing.T) {
	for _, tc := range []struct {
		output string
		want   bool
	}{
		{"v22.0.0\n", true}, {"v24.13.1\n", true}, {"v21.9.0\n", false},
		{"v22.0.0-rc.1", false}, {"v+22.0.0", false}, {"v22.0.x", false},
		{"22.0.0", false}, {"v22.0.0\nsecret", false},
	} {
		if got := SupportedNodeVersion(tc.output); got != tc.want {
			t.Errorf("SupportedNodeVersion(%q) = %t, want %t", tc.output, got, tc.want)
		}
	}
}

func TestNodeAlternativeWorksForSiteOperations(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell fixture")
	}
	bin, dir := t.TempDir(), t.TempDir()
	argsFile := filepath.Join(bin, "args")
	if err := os.WriteFile(filepath.Join(bin, "node"), []byte("#!/bin/sh\nprintf 'v22.3.0\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$DEXO_ARGS_FILE\"\ncase \"$DEXO_MODE\" in\n  formats) printf 'ID EXT RESOLUTION\\n18 mp4 360p\\n';;\n  metadata) printf '{\"id\":\"video-1\"}\\n';;\n  media) printf file > \"$DEXO_OUTPUT\"; printf 'DEXO_FILE\\t%s\\n' \"$DEXO_OUTPUT\";;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("DEXO_ARGS_FILE", argsFile)
	t.Setenv("DEXO_OUTPUT", filepath.Join(dir, "video.mp4"))
	for _, mode := range []string{"formats", "metadata", "media"} {
		t.Setenv("DEXO_MODE", mode)
		var err error
		switch mode {
		case "formats":
			_, err = ListFormats(context.Background(), "https://example.com/watch")
		case "metadata":
			_, err = RunWithResult(context.Background(), Config{URL: "https://example.com/watch", Dir: dir, MetadataOnly: true})
		case "media":
			_, err = RunWithResult(context.Background(), Config{URL: "https://example.com/watch", Dir: dir})
		}
		if err != nil {
			t.Fatalf("%s operation: %v", mode, err)
		}
		args, err := os.ReadFile(argsFile)
		if err != nil || !strings.Contains(string(args), "--js-runtimes\nnode\n--\nhttps://example.com/watch") {
			t.Fatalf("%s arguments = %q, %v", mode, args, err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "node"), []byte("#!/bin/sh\nprintf 'v20.0.0\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEXO_MODE", "formats")
	if _, err := ListFormats(context.Background(), "https://example.com/watch"); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil || strings.Contains(string(args), "--js-runtimes") {
		t.Fatalf("unsupported Node was enabled: %q, %v", args, err)
	}
}
