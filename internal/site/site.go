// Package site runs yt-dlp as an optional site extractor for queued jobs.
package site

import (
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
}

func (c Config) Args() ([]string, error) {
	u, err := url.Parse(c.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("site URL must be an absolute HTTP or HTTPS URL")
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
	args := []string{"--quiet", "--paths", c.Dir, "--print", "after_move:filepath"}
	if !c.Playlist {
		args = append(args, "--no-playlist")
	}
	return append(args, "--", c.URL), nil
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
