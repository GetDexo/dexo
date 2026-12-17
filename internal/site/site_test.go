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
	want := []string{"--ignore-config", "--quiet", "--windows-filenames", "--restrict-filenames", "--progress", "--newline", "--progress-delta", "0.5", "--progress-template", progressTemplate, "--paths", dir, "--print", "after_move:" + filePrefix + "%(filepath)s", "--no-playlist", "--", "https://example.com/watch?v=1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %q; want %q", got, want)
	}
}

func TestBrowserCookiesAreExplicitAndAllowlisted(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name     string
		metadata bool
	}{
		{"media", false}, {"metadata", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args, err := (Config{URL: "https://example.com/watch", Dir: dir, MetadataOnly: tc.metadata, CookieBrowser: "firefox"}).Args()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(args, " "), "--cookies-from-browser firefox") {
				t.Fatalf("missing browser option: %q", args)
			}
		})
	}
	for _, bad := range []string{"Firefox", "chrome:Profile 1", "chrome+gnomekeyring", "../firefox", "--exec", "firefox\n--exec"} {
		if err := ValidateCookieBrowser(bad); err == nil {
			t.Fatalf("accepted browser %q", bad)
		}
		if _, err := (Config{URL: "https://example.com/watch", Dir: dir, CookieBrowser: bad}).Args(); err == nil {
			t.Fatalf("accepted browser in config %q", bad)
		}
	}
}

func TestFormatArgsAndValidation(t *testing.T) {
	dir := t.TempDir()
	got, err := (Config{URL: "https://example.com/watch", Dir: dir, Format: "137"}).Args()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--ignore-config", "--quiet", "--windows-filenames", "--restrict-filenames", "--progress", "--newline", "--progress-delta", "0.5", "--progress-template", progressTemplate, "--paths", dir, "--print", "after_move:" + filePrefix + "%(filepath)s", "--no-playlist", "--format", "137", "--", "https://example.com/watch"}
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

func TestMetadataOnlyArgsAndValidation(t *testing.T) {
	dir := t.TempDir()
	args, err := (Config{URL: "https://example.com/watch", Dir: dir, MetadataOnly: true}).Args()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--ignore-config", "--quiet", "--ignore-no-formats-error", "--dump-single-json", "--no-playlist", "--", "https://example.com/watch"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("metadata arguments = %q; want %q", args, want)
	}
	args, err = (Config{URL: "https://example.com/playlist", Dir: dir, MetadataOnly: true, Playlist: true}).Args()
	if err != nil || !reflect.DeepEqual(args, []string{"--ignore-config", "--quiet", "--ignore-no-formats-error", "--dump-single-json", "--", "https://example.com/playlist"}) {
		t.Fatalf("playlist metadata arguments = %q, %v", args, err)
	}
	for _, config := range []Config{
		{Format: "18"}, {AudioFormat: "mp3"}, {SubtitleLang: "en"}, {AutoSubtitles: true},
	} {
		config.URL, config.Dir, config.MetadataOnly = "https://example.com/watch", dir, true
		if _, err := config.Args(); err == nil {
			t.Fatalf("accepted metadata combination %+v", config)
		}
	}
}

func TestMetadataOnlyRunWritesPrivateJSON(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin, dir := t.TempDir(), t.TempDir()
	argsFile := filepath.Join(bin, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$DEXO_ARGS_FILE\"\nprintf '%s\\n' '{\"id\":\"video-1\",\"title\":\"Example\"}'\n"
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	// Keep the exact argument assertion independent of Node installed on the CI host.
	if err := os.WriteFile(filepath.Join(bin, "node"), []byte("#!/bin/sh\nprintf 'v20.0.0\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("DEXO_ARGS_FILE", argsFile)
	for i := 0; i < 2; i++ {
		files, err := RunWithResult(context.Background(), Config{URL: "https://example.com/watch", Dir: dir, MetadataOnly: true})
		if err != nil || len(files) != 1 {
			t.Fatalf("metadata run = %q, %v", files, err)
		}
		if filepath.Dir(files[0]) != dir || !strings.HasSuffix(files[0], ".info.json") {
			t.Fatalf("unsafe output path %q", files[0])
		}
		info, err := os.Stat(files[0])
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("metadata permissions = %v, %v", info, err)
		}
		data, err := os.ReadFile(files[0])
		if err != nil || string(data) != "{\"id\":\"video-1\",\"title\":\"Example\"}\n" {
			t.Fatalf("metadata file = %q, %v", data, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("metadata files = %v, %v", entries, err)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil || string(args) != "--ignore-config\n--quiet\n--ignore-no-formats-error\n--dump-single-json\n--no-playlist\n--\nhttps://example.com/watch\n" {
		t.Fatalf("yt-dlp arguments = %q, %v", args, err)
	}
}

func TestMetadataOnlyRunRejectsInvalidOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin, dir := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte("#!/bin/sh\nprintf '%s\\n' 'not JSON'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if _, err := RunWithResult(context.Background(), Config{URL: "https://example.com/watch", Dir: dir, MetadataOnly: true}); err == nil || !strings.Contains(err.Error(), "valid metadata") {
		t.Fatalf("invalid metadata error = %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("unexpected metadata files = %v, %v", entries, err)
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
	// Keep the exact argument assertion independent of Node installed on the CI host.
	if err := os.WriteFile(filepath.Join(bin, "node"), []byte("#!/bin/sh\nprintf 'v20.0.0\\n'\n"), 0700); err != nil {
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
	if _, err := ListFormats(context.Background(), "https://example.com/watch", "chrome"); err != nil {
		t.Fatal(err)
	}
	args, err = os.ReadFile(argsFile)
	if err != nil || string(args) != "--ignore-config\n--no-playlist\n--list-formats\n--cookies-from-browser\nchrome\n--\nhttps://example.com/watch\n" {
		t.Fatalf("browser format args = %q, %v", args, err)
	}
	if _, err := ListFormats(context.Background(), "https://example.com/watch", "chrome:Other"); err == nil {
		t.Fatal("accepted browser profile selector")
	}
}

func TestBoundedFormatOutput(t *testing.T) {
	output := &boundedOutput{max: 3}
	if n, err := output.Write([]byte("abcd")); n != 4 || err != nil || !output.exceeded || output.String() != "abc" {
		t.Fatalf("bounded write = %d, %v, %t, %q", n, err, output.exceeded, output.String())
	}
}

func TestRunWithResultCapturesCompletedFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin := t.TempDir()
	path := filepath.Join(bin, "yt-dlp")
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first video.mp4"), filepath.Join(dir, "second.mp4")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf first > \"$DEXO_OUTPUT_1\"\nprintf second > \"$DEXO_OUTPUT_2\"\nprintf 'DEXO_PROGRESS\\t25\\t100\\tnull\\nDEXO_PROGRESS\\t100\\t100\\tnull\\nDEXO_FILE\\t%s\\nDEXO_FILE\\t%s\\n' \"$DEXO_OUTPUT_1\" \"$DEXO_OUTPUT_2\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("DEXO_OUTPUT_1", first)
	t.Setenv("DEXO_OUTPUT_2", second)
	var progress []Progress
	files, err := RunWithResult(context.Background(), Config{URL: "https://example.com/watch", Dir: dir, OnProgress: func(p Progress) { progress = append(progress, p) }})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(files, []string{first, second}) {
		t.Fatalf("files = %q", files)
	}
	if !reflect.DeepEqual(progress, []Progress{{Done: 25, Total: 100}, {Done: 100, Total: 100}}) {
		t.Fatalf("progress = %+v", progress)
	}
}

func TestRunWithResultRejectsMissingReportedFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin, dir := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte("#!/bin/sh\nprintf 'DEXO_FILE\\t%s\\n' \"$DEXO_MISSING_OUTPUT\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("DEXO_MISSING_OUTPUT", filepath.Join(dir, "missing.mp4"))
	if files, err := RunWithResult(context.Background(), Config{URL: "https://example.com/watch", Dir: dir}); err == nil || !strings.Contains(err.Error(), "invalid output") || len(files) != 0 {
		t.Fatalf("missing reported file = %q, %v", files, err)
	}
}

func TestValidateDownloadedFileResolvesOutputDirectory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "downloads")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "downloads-link")
	if err := os.Symlink(dir, alias); err != nil {
		t.Skipf("directory symlinks unavailable: %v", err)
	}
	inside := filepath.Join(dir, "video.mp4")
	if err := os.WriteFile(inside, []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{inside, filepath.Join(alias, "video.mp4")} {
		if err := validateDownloadedFile(alias, file); err != nil {
			t.Fatalf("file %q under symlinked output directory: %v", file, err)
		}
	}

	outside := filepath.Join(root, "outside.mp4")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{filepath.Join(dir, "escape.mp4"), filepath.Join(alias, "escape2.mp4")} {
		if err := os.Symlink(outside, link); err != nil {
			t.Skipf("file symlinks unavailable: %v", err)
		}
		if err := validateDownloadedFile(alias, link); err == nil || !strings.Contains(err.Error(), "outside the output directory") {
			t.Fatalf("accepted symlink escape %q: %v", link, err)
		}
	}
}

func TestRunWithResultAcceptsResolvedPathForSymlinkedDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "downloads")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "downloads-link")
	if err := os.Symlink(dir, alias); err != nil {
		t.Skipf("directory symlinks unavailable: %v", err)
	}
	output := filepath.Join(dir, "video.mp4")
	bin := t.TempDir()
	script := "#!/bin/sh\nprintf video > \"$DEXO_OUTPUT\"\nprintf 'DEXO_FILE\\t%s\\n' \"$DEXO_OUTPUT\"\n"
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("DEXO_OUTPUT", output)
	files, err := RunWithResult(context.Background(), Config{URL: "https://example.com/watch", Dir: alias})
	if err != nil || !reflect.DeepEqual(files, []string{output}) {
		t.Fatalf("resolved output under symlinked directory = %q, %v", files, err)
	}
}

func TestAudioRunReportsMissingFFmpegBeforeExtractorStarts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin := t.TempDir()
	marker := filepath.Join(t.TempDir(), "started")
	script := "#!/bin/sh\nprintf started > \"$DEXO_STARTED\"\nprintf audio > \"$DEXO_AUDIO_OUTPUT\"\nprintf 'DEXO_FILE\\t%s\\n' \"$DEXO_AUDIO_OUTPUT\"\n"
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("DEXO_STARTED", marker)
	dir := t.TempDir()
	audioOutput := filepath.Join(dir, "audio.mp3")
	t.Setenv("DEXO_AUDIO_OUTPUT", audioOutput)
	config := Config{URL: "https://example.com/watch", Dir: dir, AudioFormat: "mp3"}
	if _, err := RunWithResult(context.Background(), config); err == nil || !strings.Contains(err.Error(), "ffmpeg and ffprobe") || !strings.Contains(err.Error(), "dxo doctor") {
		t.Fatalf("missing dependency error = %v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("extractor started before dependency check: %v", err)
	}
	if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := RunWithResult(context.Background(), config); err == nil || !strings.Contains(err.Error(), "requires ffprobe") {
		t.Fatalf("missing ffprobe error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	files, err := RunWithResult(context.Background(), config)
	if err != nil || !reflect.DeepEqual(files, []string{audioOutput}) {
		t.Fatalf("audio run = %q, %v", files, err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("extractor did not start: %v", err)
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
