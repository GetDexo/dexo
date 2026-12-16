// Command site_live_smoke checks Dexo's site adapter against a small public
// Wikimedia Commons fixture using an externally installed yt-dlp. It is opt-in
// because it depends on a live website and never belongs in ordinary CI.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const fixtureURL = "https://commons.wikimedia.org/wiki/File:Test-webM.webm"

type job struct {
	ID    string   `json:"id"`
	State string   `json:"state"`
	Error string   `json:"error"`
	Files []string `json:"files"`
}

func main() {
	if len(os.Args) != 1 {
		fail(errors.New("run from the repository root: go run ./scripts/site_live_smoke"))
	}
	if err := smoke(); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "live site smoke:", err)
	os.Exit(1)
}

func smoke() error {
	if _, err := exec.LookPath("yt-dlp"); err != nil {
		return errors.New("yt-dlp must be installed on PATH; run dxo doctor first")
	}
	version, err := command(nil, "yt-dlp", "--version")
	if err != nil || len(bytes.TrimSpace(version)) == 0 || len(version) > 64 {
		return fmt.Errorf("yt-dlp version check: %s: %w", version, err)
	}
	// Dexo uses this fixed loopback port. Refuse to attach to or disrupt any
	// service that was already present before the disposable test started.
	listener, err := net.Listen("tcp", "127.0.0.1:39009")
	if err != nil {
		return fmt.Errorf("Dexo port is already occupied; stop your own service before this smoke: %w", err)
	}
	listener.Close()
	temp, err := os.MkdirTemp("", "dexo-site-live-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	cli := filepath.Join(temp, program("dxo"))
	if out, err := command(nil, "go", "build", "-o", cli, "./cmd/dxo"); err != nil {
		return fmt.Errorf("build disposable CLI: %s: %w", out, err)
	}
	state := filepath.Join(temp, "state")
	if err := os.Mkdir(state, 0700); err != nil {
		return err
	}
	goodEnv := withEnv("DEXO_HOME", state)
	// If a queued job fails, always shut down this isolated service before
	// removing its files. This does not use the user's DEXO_HOME.
	defer command(goodEnv, cli, "shutdown")

	metadataDir := filepath.Join(temp, "metadata")
	mediaDir := filepath.Join(temp, "media")
	queueDir := filepath.Join(temp, "queue")
	for _, dir := range []string{metadataDir, mediaDir, queueDir} {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
	}
	metadataOutput, err := command(goodEnv, cli, "site", "-metadata-only", "-dir", metadataDir, fixtureURL)
	if err != nil {
		return fmt.Errorf("direct metadata: %s: %w", metadataOutput, err)
	}
	metadataPath := strings.TrimSpace(string(metadataOutput))
	if err := containedFile(metadataDir, metadataPath); err != nil {
		return fmt.Errorf("metadata file: %w", err)
	}
	metadata, err := os.ReadFile(metadataPath)
	if err != nil || len(metadata) == 0 || len(metadata) > 16<<20 {
		return fmt.Errorf("metadata size/read: %d bytes: %w", len(metadata), err)
	}
	var info struct {
		Extractor string `json:"extractor"`
		Title     string `json:"title"`
	}
	if err := json.Unmarshal(metadata, &info); err != nil || !strings.Contains(strings.ToLower(info.Extractor), "wikimedia") || info.Title == "" {
		return fmt.Errorf("unexpected Commons metadata: extractor=%q title=%q: %w", info.Extractor, info.Title, err)
	}

	mediaOutput, err := command(goodEnv, cli, "site", "-dir", mediaDir, fixtureURL)
	if err != nil {
		return fmt.Errorf("direct media: %s: %w", mediaOutput, err)
	}
	mediaPath := strings.TrimSpace(string(mediaOutput))
	media, err := readWebM(mediaDir, mediaPath)
	if err != nil {
		return fmt.Errorf("direct media: %w", err)
	}

	// Force a reproducible missing-tool failure in the shared queue, then
	// restore the user's normal PATH and retry the same persisted job.
	emptyBin := filepath.Join(temp, "empty-bin")
	if err := os.Mkdir(emptyBin, 0700); err != nil {
		return err
	}
	badEnv := withEnv("DEXO_HOME", state, "PATH", emptyBin)
	added, err := command(badEnv, cli, "add", "-json", "-type", "site", "-dir", queueDir, fixtureURL)
	if err != nil {
		return fmt.Errorf("queue site job: %s: %w", added, err)
	}
	var queued job
	if err := json.Unmarshal(added, &queued); err != nil || queued.ID == "" {
		return fmt.Errorf("invalid queued job: %s: %w", added, err)
	}
	failed, err := awaitJob(badEnv, cli, queued.ID, "failed")
	if err != nil || !strings.Contains(failed.Error, "yt-dlp is not installed") {
		return fmt.Errorf("missing yt-dlp job failure: %+v: %w", failed, err)
	}
	if files, err := os.ReadDir(queueDir); err != nil || len(files) != 0 {
		return fmt.Errorf("failed job created files: %d: %w", len(files), err)
	}
	if out, err := command(badEnv, cli, "shutdown"); err != nil {
		return fmt.Errorf("stop missing-tool service: %s: %w", out, err)
	}
	if out, err := command(goodEnv, cli, "retry", queued.ID); err != nil {
		return fmt.Errorf("retry after restoring yt-dlp: %s: %w", out, err)
	}
	completed, err := awaitJob(goodEnv, cli, queued.ID, "completed")
	if err != nil || len(completed.Files) != 1 {
		return fmt.Errorf("retried job: %+v: %w", completed, err)
	}
	queuedMedia, err := readWebM(queueDir, completed.Files[0])
	if err != nil || !bytes.Equal(media, queuedMedia) {
		return fmt.Errorf("queued media differs from direct media (%d versus %d bytes): %w", len(queuedMedia), len(media), err)
	}
	fmt.Printf("verified live Wikimedia metadata, direct WebM, failed queued job, and retry with yt-dlp %s (%d bytes)\n", strings.TrimSpace(string(version)), len(media))
	return nil
}

func awaitJob(env []string, cli, id, want string) (job, error) {
	deadline := time.Now().Add(45 * time.Second)
	for {
		output, err := command(env, cli, "inspect", id)
		if err != nil {
			return job{}, fmt.Errorf("inspect %s: %s: %w", id, output, err)
		}
		var current job
		if err := json.Unmarshal(output, &current); err != nil {
			return job{}, fmt.Errorf("decode job %s: %w", id, err)
		}
		if current.State == want {
			return current, nil
		}
		if current.State == "failed" || current.State == "canceled" || current.State == "completed" || time.Now().After(deadline) {
			return current, fmt.Errorf("job %s reached %s while waiting for %s: %s", id, current.State, want, current.Error)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func containedFile(dir, path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("output path is not absolute: %q", path)
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("output is outside disposable directory: %q: %w", path, err)
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("output is not a regular file: %q: %w", path, err)
	}
	return nil
}

func readWebM(dir, path string) ([]byte, error) {
	if err := containedFile(dir, path); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) < 4 || len(data) > 2<<20 || !bytes.Equal(data[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}) {
		return nil, fmt.Errorf("expected a small WebM file, got %d bytes at %q: %w", len(data), path, err)
	}
	return data, nil
}

func withEnv(values ...string) []string {
	settings := make(map[string]string)
	for i := 0; i < len(values); i += 2 {
		settings[values[i]] = values[i+1]
	}
	var env []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if _, replaced := settings[name]; !replaced {
			env = append(env, entry)
		}
	}
	for name, value := range settings {
		env = append(env, name+"="+value)
	}
	return env
}

func command(env []string, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	if env != nil {
		cmd.Env = env
	}
	out, err := cmd.CombinedOutput()
	return out, err
}

func program(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}
