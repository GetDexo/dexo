package site

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestArgs(t *testing.T) {
	dir := t.TempDir()
	got, err := (Config{URL: "https://example.com/watch?v=1", Dir: dir}).Args()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--ignore-config", "--quiet", "--progress", "--newline", "--progress-delta", "0.5", "--progress-template", progressTemplate, "--paths", dir, "--print", "after_move:" + filePrefix + "%(filepath)s", "--no-playlist", "--", "https://example.com/watch?v=1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %q; want %q", got, want)
	}
}

func TestFormatArgsAndValidation(t *testing.T) {
	dir := t.TempDir()
	got, err := (Config{URL: "https://example.com/watch", Dir: dir, Format: "137"}).Args()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--ignore-config", "--quiet", "--progress", "--newline", "--progress-delta", "0.5", "--progress-template", progressTemplate, "--paths", dir, "--print", "after_move:" + filePrefix + "%(filepath)s", "--no-playlist", "--format", "137", "--", "https://example.com/watch"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %q; want %q", got, want)
	}
	for _, format := range []string{"-f", "--exec", "bestvideo+bestaudio", "a b", strings.Repeat("x", 65)} {
		if err := ValidateFormat(format); err == nil {
			t.Fatalf("accepted format %q", format)
		}
	}
	if _, err := (Config{URL: "https://user:pass@example.com/watch", Dir: dir}).Args(); err == nil {
		t.Fatal("accepted embedded credentials")
	}
}

func TestAudioOnlyArgsAndValidation(t *testing.T) {
	dir := t.TempDir()
	args, err := (Config{URL: "https://example.com/watch", Dir: dir, AudioFormat: "mp3"}).Args()
	if err != nil {
		t.Fatal(err)
	}
	wantSuffix := []string{"--no-playlist", "--format", "bestaudio/best", "--extract-audio", "--audio-format", "mp3", "--", "https://example.com/watch"}
	if !reflect.DeepEqual(args[len(args)-len(wantSuffix):], wantSuffix) {
		t.Fatalf("audio arguments = %q", args)
	}
	for _, value := range []string{"-mp3", "MP3", "mp3/best", "mp3 --exec", "mp3\n--exec"} {
		if err := ValidateAudioFormat(value); err == nil {
			t.Fatalf("accepted audio format %q", value)
		}
	}
	args, err = (Config{URL: "https://example.com/watch", Dir: dir, Format: "18", AudioFormat: "m4a"}).Args()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(args[len(args)-8:], []string{"--no-playlist", "--format", "18", "--extract-audio", "--audio-format", "m4a", "--", "https://example.com/watch"}) {
		t.Fatalf("explicit format audio arguments = %q", args)
	}
}

func TestSubtitleArgsAndValidation(t *testing.T) {
	dir := t.TempDir()
	args, err := (Config{URL: "https://example.com/watch", Dir: dir, SubtitleLang: "pt-BR", SubtitleFormat: "vtt", AutoSubtitles: true}).Args()
	if err != nil {
		t.Fatal(err)
	}
	wantSuffix := []string{"--no-playlist", "--write-subs", "--sub-langs", "^pt-BR$", "--write-auto-subs", "--sub-format", "vtt", "--", "https://example.com/watch"}
	if !reflect.DeepEqual(args[len(args)-len(wantSuffix):], wantSuffix) {
		t.Fatalf("subtitle arguments = %q", args)
	}
	for _, input := range []struct {
		lang, format string
		automatic    bool
	}{
		{"", "srt", false}, {"", "", true}, {"all", "", false}, {"en,ja", "", false}, {"en.*", "", false}, {"-en", "", false}, {"en--US", "", false}, {"en", "srt/best", false}, {"en", "--exec", false},
	} {
		if err := ValidateSubtitles(input.lang, input.format, input.automatic); err == nil {
			t.Fatalf("accepted subtitle option %+v", input)
		}
	}
	if err := ValidateSubtitles("zh-Hans", "srt", false); err != nil {
		t.Fatal(err)
	}
}

func TestListFormatsUsesSafeArguments(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin := t.TempDir()
	argsFile := filepath.Join(bin, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$DEXO_ARGS_FILE\"\nprintf '%s\\n' 'ID EXT RESOLUTION' '18 mp4 360p'\n"
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("DEXO_ARGS_FILE", argsFile)
	got, err := ListFormats(context.Background(), "https://example.com/watch")
	if err != nil || !strings.Contains(got, "18 mp4 360p") {
		t.Fatalf("formats = %q, %v", got, err)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(args) != "--ignore-config\n--no-playlist\n--list-formats\n--\nhttps://example.com/watch\n" {
		t.Fatalf("args = %q", args)
	}
	if _, err := ListFormats(context.Background(), "https://user:pass@example.com/watch"); err == nil {
		t.Fatal("accepted credentials")
	}
}

func TestBoundedFormatOutput(t *testing.T) {
	output := &boundedOutput{max: 3}
	if n, err := output.Write([]byte("abcd")); n != 3 || err == nil || !output.exceeded || output.String() != "abc" {
		t.Fatalf("bounded write = %d, %v, %t, %q", n, err, output.exceeded, output.String())
	}
}

func TestRunWithResultCapturesCompletedFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin := t.TempDir()
	path := filepath.Join(bin, "yt-dlp")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf '%s\\n' 'DEXO_PROGRESS\t25\t100\tnull' 'DEXO_PROGRESS\t100\t100\tnull' 'DEXO_FILE\t/tmp/first video.mp4' 'DEXO_FILE\t/tmp/second.mp4'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	var progress []Progress
	files, err := RunWithResult(context.Background(), Config{URL: "https://example.com/watch", Dir: t.TempDir(), OnProgress: func(p Progress) { progress = append(progress, p) }})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(files, []string{"/tmp/first video.mp4", "/tmp/second.mp4"}) {
		t.Fatalf("files = %q", files)
	}
	if !reflect.DeepEqual(progress, []Progress{{Done: 25, Total: 100}, {Done: 100, Total: 100}}) {
		t.Fatalf("progress = %+v", progress)
	}
}

func TestParseProgressBounds(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  Progress
		valid bool
	}{
		{"25\t100\tnull", Progress{25, 100}, true},
		{"50\tnull\t80", Progress{50, 80}, true},
		{"120\t100\tnull", Progress{120, 120}, true},
		{"10\tnull\tnull", Progress{10, 0}, true},
		{"-1\t100\tnull", Progress{}, false},
		{"not-a-number\t100\tnull", Progress{}, false},
		{"10\t20", Progress{}, false},
	} {
		got, ok := parseProgress(tc.input)
		if ok != tc.valid || got != tc.want {
			t.Fatalf("parse %q = %+v, %t", tc.input, got, ok)
		}
	}
}

func TestRunWithResultCancellation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nprintf 'DEXO_PROGRESS\\t10\\t100\\tnull\\n'\nexec /bin/sleep 10\n"
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	begin := time.Now()
	_, err := RunWithResult(ctx, Config{URL: "https://example.com/watch", Dir: t.TempDir(), OnProgress: func(Progress) { cancel() }})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
	if time.Since(begin) > 4*time.Second {
		t.Fatalf("cancellation took %s", time.Since(begin))
	}
}

func TestRunWithResultRejectsOversizedOutputLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\ni=0\nwhile [ \"$i\" -lt 9000 ]; do printf x; i=$((i+1)); done\nprintf '\\n'\n"
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	_, err := RunWithResult(context.Background(), Config{URL: "https://example.com/watch", Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "token too long") {
		t.Fatalf("error = %v", err)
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
