package site

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// yt-dlp enables Deno by default but needs an explicit flag for Node. Enable
// Node only when a supported installation is available. yt-dlp still chooses
// the runtime and requires its separate EJS scripts for YouTube.
func nodeRuntimeArgs(ctx context.Context) []string {
	path, err := FindTool("node")
	if err != nil {
		return nil
	}
	checkCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	stdout := &boundedOutput{max: 64}
	cmd := exec.CommandContext(checkCtx, path, "--version")
	cmd.Stdout = stdout
	cmd.Stderr = &boundedOutput{max: 64}
	if cmd.Run() != nil || stdout.exceeded || !SupportedNodeVersion(stdout.String()) {
		return nil
	}
	return []string{"--js-runtimes", "node"}
}

// SupportedNodeVersion accepts the version format printed by node --version.
// Node 22 or later is required by yt-dlp's EJS integration.
func SupportedNodeVersion(output string) bool {
	version := strings.TrimSpace(output)
	if !strings.HasPrefix(version, "v") {
		return false
	}
	parts := strings.Split(version[1:], ".")
	if len(parts) != 3 {
		return false
	}
	for _, r := range parts[0] {
		if r < '0' || r > '9' {
			return false
		}
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil || major < 22 {
		return false
	}
	for _, part := range parts[1:] {
		if part == "" {
			return false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

func withNodeRuntime(ctx context.Context, args []string) []string {
	option := nodeRuntimeArgs(ctx)
	if len(option) == 0 {
		return args
	}
	// All site command variants finish with a separator and one URL.
	end := len(args) - 2
	result := make([]string, 0, len(args)+len(option))
	result = append(result, args[:end]...)
	result = append(result, option...)
	return append(result, args[end:]...)
}
