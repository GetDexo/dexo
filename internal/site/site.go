// Package site provides a temporary CLI adapter for yt-dlp site extractors.
// It will become a job adapter when the persistent job service is available.
package site

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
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
	args := []string{"--paths", c.Dir, "--print", "after_move:filepath"}
	if !c.Playlist {
		args = append(args, "--no-playlist")
	}
	return append(args, "--", c.URL), nil
}

func Run(ctx context.Context, c Config) error {
	args, err := c.Args()
	if err != nil {
		return err
	}
	path, err := exec.LookPath("yt-dlp")
	if err != nil {
		return errors.New("yt-dlp is not installed or is not on PATH; install it from https://github.com/yt-dlp/yt-dlp")
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("yt-dlp: %w", err)
	}
	return nil
}
