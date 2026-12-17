// Package site runs yt-dlp as an optional site extractor for queued jobs.
package site

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const progressPrefix = "DEXO_PROGRESS\t"
const filePrefix = "DEXO_FILE\t"
const progressTemplate = "download:DEXO_PROGRESS\t%(progress.downloaded_bytes)j\t%(progress.total_bytes)j\t%(progress.total_bytes_estimate)j"

type Progress struct{ Done, Total int64 }

type Config struct {
	URL            string
	Dir            string
	Playlist       bool
	Format         string
	AudioFormat    string
	SubtitleLang   string
	SubtitleFormat string
	AutoSubtitles  bool
	MetadataOnly   bool
	CookieBrowser  string
	OnProgress     func(Progress)
}

func (c Config) Args() ([]string, error) {
	if err := validateURL(c.URL); err != nil {
		return nil, err
	}
	if err := ValidateFormat(c.Format); err != nil {
		return nil, err
	}
	if err := ValidateAudioFormat(c.AudioFormat); err != nil {
		return nil, err
	}
	if err := ValidateSubtitles(c.SubtitleLang, c.SubtitleFormat, c.AutoSubtitles); err != nil {
		return nil, err
	}
	if err := ValidateCookieBrowser(c.CookieBrowser); err != nil {
		return nil, err
	}
	if c.MetadataOnly && (c.Format != "" || c.AudioFormat != "" || c.SubtitleLang != "" || c.SubtitleFormat != "" || c.AutoSubtitles) {
		return nil, errors.New("metadata-only jobs cannot select media, audio, or subtitles")
	}
	if c.Dir == "" {
		return nil, errors.New("output directory is required")
	}
	info, err := os.Stat(c.Dir)
	if err != nil {
		return nil, fmt.Errorf("output directory: %w", err)
	}
	if !info.IsDir() {
		return nil, errors.New("output path is not a directory")
	}
	if c.MetadataOnly {
		args := []string{"--ignore-config", "--quiet", "--ignore-no-formats-error", "--dump-single-json"}
		args = appendBrowserCookies(args, c.CookieBrowser)
		if !c.Playlist {
			args = append(args, "--no-playlist")
		}
		return append(args, "--", c.URL), nil
	}
	// Use one portable filename policy on every platform. Without restricted
	// names, yt-dlp can report a Windows path with punctuation removed while
	// writing a filename with replacement Unicode punctuation instead.
	args := []string{"--ignore-config", "--quiet", "--windows-filenames", "--restrict-filenames", "--progress", "--newline", "--progress-delta", "0.5", "--progress-template", progressTemplate, "--paths", c.Dir, "--print", "after_move:" + filePrefix + "%(filepath)s"}
	args = appendBrowserCookies(args, c.CookieBrowser)
	if !c.Playlist {
		args = append(args, "--no-playlist")
	}
	if c.Format != "" {
		args = append(args, "--format", c.Format)
	} else if c.AudioFormat != "" {
		args = append(args, "--format", "bestaudio/best")
	}
	if c.AudioFormat != "" {
		args = append(args, "--extract-audio", "--audio-format", c.AudioFormat)
	}
	if c.SubtitleLang != "" {
		args = append(args, "--write-subs", "--sub-langs", "^"+c.SubtitleLang+"$")
		if c.AutoSubtitles {
			args = append(args, "--write-auto-subs")
		}
		if c.SubtitleFormat != "" {
			args = append(args, "--sub-format", c.SubtitleFormat)
		}
	}
	return append(args, "--", c.URL), nil
}

// ValidateCookieBrowser accepts only a browser name. Profiles, keyring
// selectors, paths, and arbitrary yt-dlp options are intentionally excluded.
// The browser's cookies are read by yt-dlp at run time, not copied into Dexo.
func ValidateCookieBrowser(browser string) error {
	switch browser {
	case "", "brave", "chrome", "chromium", "edge", "firefox", "opera", "safari", "vivaldi", "whale":
		return nil
	default:
		return errors.New("cookie browser must be brave, chrome, chromium, edge, firefox, opera, safari, vivaldi, or whale")
	}
}

func appendBrowserCookies(args []string, browser string) []string {
	if browser != "" {
		return append(args, "--cookies-from-browser", browser)
	}
	return args
}

// ValidateSubtitles accepts one literal language tag and one format, avoiding
// yt-dlp's regex, exclusion, comma-list, and format-expression syntax.
func ValidateSubtitles(lang, format string, automatic bool) error {
	if lang == "" {
		if format != "" || automatic {
			return errors.New("subtitle language is required when subtitle format or generated captions are selected")
		}
		return nil
	}
	if len(lang) < 2 || len(lang) > 35 || lang == "all" || lang[0] == '-' || lang[len(lang)-1] == '-' {
		return errors.New("subtitle language must be one 2 to 35 character language tag")
	}
	for _, part := range strings.Split(lang, "-") {
		if part == "" {
			return errors.New("subtitle language must be one 2 to 35 character language tag")
		}
		for _, c := range part {
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
				continue
			}
			return errors.New("subtitle language must be one 2 to 35 character language tag")
		}
	}
	switch format {
	case "", "best", "srt", "vtt", "ass":
		return nil
	default:
		return errors.New("subtitle format must be best, srt, vtt, or ass")
	}
}

// ValidateAudioFormat permits only yt-dlp's single audio format names.
func ValidateAudioFormat(value string) error {
	switch value {
	case "", "best", "aac", "alac", "flac", "m4a", "mp3", "opus", "vorbis", "wav":
		return nil
	default:
		return errors.New("audio format must be best, aac, alac, flac, m4a, mp3, opus, vorbis, or wav")
	}
}

// ValidateFormat accepts a single yt-dlp format ID, not an option or expression.
func ValidateFormat(value string) error {
	if value == "" {
		return nil
	}
	if len(value) > 64 {
		return errors.New("format ID must be 1 to 64 ASCII letters, digits, dots, underscores, or hyphens")
	}
	for i, c := range value {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || (i > 0 && (c == '.' || c == '_' || c == '-')) {
			continue
		}
		return errors.New("format ID must be 1 to 64 ASCII letters, digits, dots, underscores, or hyphens")
	}
	return nil
}

func validateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Opaque != "" || strings.ContainsAny(raw, " \t\r\n") {
		return errors.New("site URL must be an absolute HTTP or HTTPS URL without embedded credentials")
	}
	return nil
}

// ListFormats returns yt-dlp's human-readable format table for a single page.
// No user configuration is loaded. Browser cookies are read only when the
// caller explicitly selects an allowlisted browser.
func ListFormats(ctx context.Context, rawURL string, cookieBrowser ...string) (string, error) {
	if err := validateURL(rawURL); err != nil {
		return "", err
	}
	browser := ""
	if len(cookieBrowser) > 1 {
		return "", errors.New("select at most one cookie browser")
	}
	if len(cookieBrowser) == 1 {
		browser = cookieBrowser[0]
	}
	if err := ValidateCookieBrowser(browser); err != nil {
		return "", err
	}
	path, err := FindTool("yt-dlp")
	if err != nil {
		return "", errors.New("yt-dlp is not installed or was not found in PATH or common install locations; install it from https://github.com/yt-dlp/yt-dlp")
	}
	args := appendBrowserCookies([]string{"--ignore-config", "--no-playlist", "--list-formats"}, browser)
	args = withNodeRuntime(ctx, append(args, "--", rawURL))
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = toolEnv(path)
	cmd.WaitDelay = 2 * time.Second
	stdout := &boundedOutput{max: 128 << 10}
	stderr := &boundedOutput{max: 4096}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	_, cleanup, err := startExtractor(cmd)
	if err != nil {
		return "", err
	}
	defer cleanup()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if stdout.exceeded {
		return "", errors.New("yt-dlp format list exceeds 128 KiB")
	}
	if err != nil {
		if stderr.Len() > 0 {
			detail := strings.ReplaceAll(stderr.String(), rawURL, "[URL]")
			return "", fmt.Errorf("yt-dlp: %w: %s", err, strings.TrimSpace(detail))
		}
		return "", fmt.Errorf("yt-dlp: %w", err)
	}
	return stdout.String(), nil
}

type boundedOutput struct {
	// Keep the buffer named: embedding bytes.Buffer exposes ReadFrom, which
	// lets io.Copy bypass Write and silently defeats the output limit.
	buf      bytes.Buffer
	max      int
	exceeded bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	remaining := b.max - b.buf.Len()
	if len(p) > remaining {
		b.exceeded = true
		if remaining > 0 {
			_, _ = b.buf.Write(p[:remaining])
		}
		// Keep draining the pipe even after the cap. Returning an error would
		// leave a chatty extractor blocked on stderr or stdout.
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *boundedOutput) Len() int       { return b.buf.Len() }
func (b *boundedOutput) String() string { return b.buf.String() }
func (b *boundedOutput) Bytes() []byte  { return b.buf.Bytes() }

func Run(ctx context.Context, c Config) error {
	files, err := RunWithResult(ctx, c)
	if err != nil {
		return err
	}
	for _, file := range files {
		fmt.Fprintln(os.Stdout, file)
	}
	return nil
}

func RunWithResult(ctx context.Context, c Config) ([]string, error) {
	args, err := c.Args()
	if err != nil {
		return nil, err
	}
	args = withNodeRuntime(ctx, args)
	if c.MetadataOnly {
		return runMetadata(ctx, c, args)
	}
	path, err := FindTool("yt-dlp")
	if err != nil {
		return nil, errors.New("yt-dlp is not installed or was not found in PATH or common install locations; install it from https://github.com/yt-dlp/yt-dlp and run dxo doctor")
	}
	// yt-dlp may need FFmpeg for ordinary site formats, depending on the
	// selected stream. Audio extraction always requests its postprocessor, so
	// report the known missing dependency before starting the extractor.
	if c.AudioFormat != "" {
		var missing []string
		for _, tool := range []string{"ffmpeg", "ffprobe"} {
			if _, err := FindTool(tool); err != nil {
				missing = append(missing, tool)
			}
		}
		if len(missing) != 0 {
			return nil, fmt.Errorf("audio extraction requires %s in PATH or a common install location; install FFmpeg from https://ffmpeg.org/download.html and run dxo doctor", strings.Join(missing, " and "))
		}
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = toolEnv(path)
	cmd.WaitDelay = 2 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &boundedOutput{max: 4096}
	cmd.Stderr = stderr
	stop, cleanup, err := startExtractor(cmd)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	var files []string
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4096), 8192)
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		switch {
		case strings.HasPrefix(line, progressPrefix):
			if progress, ok := parseProgress(strings.TrimPrefix(line, progressPrefix)); ok && c.OnProgress != nil {
				c.OnProgress(progress)
			}
		case strings.HasPrefix(line, filePrefix):
			file := strings.TrimPrefix(line, filePrefix)
			if file != "" {
				files = append(files, file)
			}
		}
		if len(files) > 1000 {
			stop()
			_ = cmd.Wait()
			return nil, errors.New("yt-dlp reported more than 1000 files")
		}
	}
	scanErr := scanner.Err()
	if scanErr != nil {
		stop()
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if scanErr != nil {
		return nil, fmt.Errorf("yt-dlp output: %w", scanErr)
	}
	if err != nil {
		if stderr.Len() > 0 {
			detail := strings.ReplaceAll(stderr.String(), c.URL, "[URL]")
			return nil, fmt.Errorf("yt-dlp: %w: %s", err, strings.TrimSpace(detail))
		}
		return nil, fmt.Errorf("yt-dlp: %w", err)
	}
	if len(files) == 0 {
		return nil, errors.New("yt-dlp completed with no downloaded files")
	}
	for _, file := range files {
		if err := validateDownloadedFile(c.Dir, file); err != nil {
			return nil, fmt.Errorf("yt-dlp reported an invalid output %q: %w", file, err)
		}
	}
	return files, nil
}

func validateDownloadedFile(dir, file string) error {
	if !filepath.IsAbs(file) {
		return errors.New("path is not absolute")
	}
	base, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	// yt-dlp can report the resolved path even when the user selected a
	// symlinked output directory. Compare the actual filesystem locations,
	// which also prevents a reported file symlink from escaping that directory.
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(file)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(base, resolved)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return errors.New("path is outside the output directory")
	}
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("path is not a regular file")
	}
	return nil
}

const maxMetadataBytes = 16 << 20

func runMetadata(ctx context.Context, c Config, args []string) ([]string, error) {
	path, err := FindTool("yt-dlp")
	if err != nil {
		return nil, errors.New("yt-dlp is not installed or was not found in PATH or common install locations; install it from https://github.com/yt-dlp/yt-dlp")
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = toolEnv(path)
	cmd.WaitDelay = 2 * time.Second
	stdout := &boundedOutput{max: maxMetadataBytes}
	stderr := &boundedOutput{max: 4096}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	_, cleanup, err := startExtractor(cmd)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if stdout.exceeded {
		return nil, errors.New("yt-dlp metadata exceeds 16 MiB")
	}
	if err != nil {
		if stderr.Len() > 0 {
			detail := strings.ReplaceAll(stderr.String(), c.URL, "[URL]")
			return nil, fmt.Errorf("yt-dlp: %w: %s", err, strings.TrimSpace(detail))
		}
		return nil, fmt.Errorf("yt-dlp: %w", err)
	}
	data := bytes.TrimSpace(stdout.Bytes())
	var metadata map[string]json.RawMessage
	if err := json.Unmarshal(data, &metadata); err != nil || len(metadata) == 0 {
		return nil, errors.New("yt-dlp returned no valid metadata object")
	}
	file, err := os.CreateTemp(c.Dir, "dexo-meta-*.info.json")
	if err != nil {
		return nil, fmt.Errorf("create metadata file: %w", err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(file.Name())
		}
	}()
	if _, err := file.Write(append(data, '\n')); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("write metadata file: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("sync metadata file: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close metadata file: %w", err)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	keep = true
	return []string{file.Name()}, nil
}

func parseProgress(line string) (Progress, bool) {
	fields := strings.Split(line, "\t")
	if len(fields) != 3 {
		return Progress{}, false
	}
	values := [3]int64{}
	for i, field := range fields {
		if field == "null" || field == "NA" || field == "None" {
			continue
		}
		value, err := strconv.ParseInt(field, 10, 64)
		if err != nil || value < 0 {
			return Progress{}, false
		}
		values[i] = value
	}
	total := values[1]
	if total == 0 {
		total = values[2]
	}
	if total > 0 && values[0] > total {
		total = values[0]
	}
	return Progress{Done: values[0], Total: total}, true
}
