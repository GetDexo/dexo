// Package site runs yt-dlp as an optional site extractor for queued jobs.
package site

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
)

type Config struct {
	URL      string
	Dir      string
	Playlist bool
	Format   string
}

func (c Config) Args() ([]string, error) {
	if err := validateURL(c.URL); err != nil {
		return nil, err
	}
	if err := ValidateFormat(c.Format); err != nil {
		return nil, err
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
	args := []string{"--ignore-config", "--quiet", "--paths", c.Dir, "--print", "after_move:filepath"}
	if !c.Playlist {
		args = append(args, "--no-playlist")
	}
	if c.Format != "" {
		args = append(args, "--format", c.Format)
	}
	return append(args, "--", c.URL), nil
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
// No user configuration, cookies, or credential flags are loaded by Dexo.
func ListFormats(ctx context.Context, rawURL string) (string, error) {
	if err := validateURL(rawURL); err != nil {
		return "", err
	}
	path, err := exec.LookPath("yt-dlp")
	if err != nil {
		return "", errors.New("yt-dlp is not installed or is not on PATH; install it from https://github.com/yt-dlp/yt-dlp")
	}
	cmd := exec.CommandContext(ctx, path, "--ignore-config", "--no-playlist", "--list-formats", "--", rawURL)
	stdout := &boundedOutput{max: 128 << 10}
	stderr := &boundedOutput{max: 4096}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err = cmd.Run()
	if stdout.exceeded {
		return "", errors.New("yt-dlp format list exceeds 128 KiB")
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if stderr.Len() > 0 {
			detail := strings.ReplaceAll(stderr.String(), rawURL, "[URL]")
			return "", fmt.Errorf("yt-dlp: %w: %s", err, strings.TrimSpace(detail))
		}
		return "", fmt.Errorf("yt-dlp: %w", err)
	}
	return stdout.String(), nil
}

type boundedOutput struct {
	bytes.Buffer
	max      int
	exceeded bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	remaining := b.max - b.Len()
	if len(p) > remaining {
		b.exceeded = true
		if remaining > 0 {
			_, _ = b.Buffer.Write(p[:remaining])
		}
		return remaining, errors.New("output limit exceeded")
	}
	return b.Buffer.Write(p)
}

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
	path, err := exec.LookPath("yt-dlp")
	if err != nil {
		return nil, errors.New("yt-dlp is not installed or is not on PATH; install it from https://github.com/yt-dlp/yt-dlp")
	}
	cmd := exec.CommandContext(ctx, path, args...)
	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if exit, ok := err.(*exec.ExitError); ok && len(exit.Stderr) > 0 {
			detail := strings.ReplaceAll(string(exit.Stderr), c.URL, "[URL]")
			if len(detail) > 4096 {
				detail = detail[:4096]
			}
			return nil, fmt.Errorf("yt-dlp: %w: %s", err, strings.TrimSpace(detail))
		}
		return nil, fmt.Errorf("yt-dlp: %w", err)
	}
	var files []string
	for _, line := range strings.Split(string(output), "\n") {
		if line = strings.TrimSuffix(line, "\r"); line != "" {
			files = append(files, line)
		}
	}
	return files, nil
}
