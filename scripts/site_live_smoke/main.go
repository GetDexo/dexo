// Command site_live_smoke checks Dexo's site adapter against a small public
// Wikimedia Commons fixture using an externally installed yt-dlp. The -audio
// option also checks FFmpeg extraction; -peertube and -archiveorg check two
// additional extractors. -youtube-only checks a small public test clip.
// It is opt-in because it depends on live websites and never belongs in ordinary CI.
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

const peerTubeURL = "https://video.blender.org/w/4f9qYWd4X5gE1Ffr2knZGL"

// This Internet Archive item labels the selected 1960 election ad as public
// domain. Its derivative MP4 format 0 was 4.13 MiB when this smoke was added.
const archiveOrgURL = "https://archive.org/details/Election_Ads/Commercial-Nixon1960ElectionAdToughonDefense.mpg"

// A ten-second public test clip. Format 160 is a small video-only MP4, so this
// check does not require FFmpeg or depend on audio/video merge behavior.
const youTubeURL = "https://www.youtube.com/watch?v=DTi8wZ1a1TA"

type job struct {
	ID    string   `json:"id"`
	State string   `json:"state"`
	Error string   `json:"error"`
	Files []string `json:"files"`
}

func main() {
	var withAudio, withPeerTube, withArchiveOrg, archiveOrgOnly, youTubeOnly bool
	for _, arg := range os.Args[1:] {
		switch arg {
		case "-audio":
			withAudio = true
		case "-peertube":
			withPeerTube = true
		case "-archiveorg":
			withArchiveOrg = true
		case "-archiveorg-only":
			archiveOrgOnly = true
		case "-youtube-only":
			youTubeOnly = true
		default:
			fail(errors.New("run from the repository root: go run ./scripts/site_live_smoke [-audio] [-peertube] [-archiveorg] | -archiveorg-only | -youtube-only"))
		}
	}
	if (archiveOrgOnly || youTubeOnly) && (withAudio || withPeerTube || withArchiveOrg || (archiveOrgOnly && youTubeOnly)) {
		fail(errors.New("-archiveorg-only and -youtube-only cannot be combined with other options"))
	}
	if err := smoke(withAudio, withPeerTube, withArchiveOrg, archiveOrgOnly, youTubeOnly); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "live site smoke:", err)
	os.Exit(1)
}

func smoke(withAudio, withPeerTube, withArchiveOrg, archiveOrgOnly, youTubeOnly bool) error {
	if _, err := exec.LookPath("yt-dlp"); err != nil {
		return errors.New("yt-dlp must be installed on PATH; run dxo doctor first")
	}
	if withAudio {
		for _, tool := range []string{"ffmpeg", "ffprobe"} {
			if _, err := exec.LookPath(tool); err != nil {
				return fmt.Errorf("%s must be installed on PATH for -audio; run dxo doctor first", tool)
			}
		}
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
	if archiveOrgOnly {
		return smokeArchiveOrg(temp, goodEnv, cli)
	}
	if youTubeOnly {
		return smokeYouTube(temp, goodEnv, cli)
	}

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
	if withAudio {
		if err := smokeAudio(temp, goodEnv, cli); err != nil {
			return err
		}
	}
	if withPeerTube {
		if err := smokePeerTube(temp, goodEnv, cli); err != nil {
			return err
		}
	}
	if withArchiveOrg {
		if err := smokeArchiveOrg(temp, goodEnv, cli); err != nil {
			return err
		}
	}
	fmt.Printf("verified live Wikimedia metadata, direct WebM, failed queued job, and retry with yt-dlp %s (%d bytes)\n", strings.TrimSpace(string(version)), len(media))
	return nil
}

func smokePeerTube(temp string, env []string, cli string) error {
	metadataDir := filepath.Join(temp, "peertube-metadata")
	directDir := filepath.Join(temp, "peertube-direct")
	queueDir := filepath.Join(temp, "peertube-queue")
	for _, dir := range []string{metadataDir, directDir, queueDir} {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
	}
	metaOut, err := command(env, cli, "site", "-metadata-only", "-dir", metadataDir, peerTubeURL)
	if err != nil {
		return fmt.Errorf("PeerTube metadata: %s: %w", metaOut, err)
	}
	metaPath := strings.TrimSpace(string(metaOut))
	if err := containedFile(metadataDir, metaPath); err != nil {
		return fmt.Errorf("PeerTube metadata: %w", err)
	}
	metaBytes, err := os.ReadFile(metaPath)
	if err != nil || len(metaBytes) == 0 || len(metaBytes) > 16<<20 {
		return fmt.Errorf("PeerTube metadata size/read: %d bytes: %w", len(metaBytes), err)
	}
	var info struct {
		ID           string `json:"id"`
		Title        string `json:"title"`
		ExtractorKey string `json:"extractor_key"`
	}
	if err := json.Unmarshal(metaBytes, &info); err != nil || info.ID != "4f9qYWd4X5gE1Ffr2knZGL" || info.Title == "" || info.ExtractorKey != "PeerTube" {
		return fmt.Errorf("unexpected Blender PeerTube metadata: %+v: %w", info, err)
	}
	directOut, err := command(env, cli, "site", "-format", "480p", "-dir", directDir, peerTubeURL)
	if err != nil {
		return fmt.Errorf("direct PeerTube media: %s: %w", directOut, err)
	}
	direct, err := readSmallMP4(directDir, strings.TrimSpace(string(directOut)))
	if err != nil {
		return fmt.Errorf("direct PeerTube media: %w", err)
	}
	added, err := command(env, cli, "add", "-json", "-type", "site", "-format", "480p", "-dir", queueDir, peerTubeURL)
	if err != nil {
		return fmt.Errorf("queued PeerTube media: %s: %w", added, err)
	}
	var queued job
	if err := json.Unmarshal(added, &queued); err != nil || queued.ID == "" {
		return fmt.Errorf("invalid queued PeerTube job: %s: %w", added, err)
	}
	completed, err := awaitJob(env, cli, queued.ID, "completed")
	if err != nil || len(completed.Files) != 1 {
		return fmt.Errorf("queued PeerTube media: %+v: %w", completed, err)
	}
	queuedMedia, err := readSmallMP4(queueDir, completed.Files[0])
	if err != nil || !bytes.Equal(direct, queuedMedia) {
		return fmt.Errorf("queued PeerTube media differs from direct (%d versus %d bytes): %w", len(queuedMedia), len(direct), err)
	}
	fmt.Printf("verified Blender PeerTube metadata, direct and queued 480p MP4 (%d bytes)\n", len(direct))
	return nil
}

func smokeArchiveOrg(temp string, env []string, cli string) error {
	metadataDir := filepath.Join(temp, "archiveorg-metadata")
	directDir := filepath.Join(temp, "archiveorg-direct")
	queueDir := filepath.Join(temp, "archiveorg-queue")
	for _, dir := range []string{metadataDir, directDir, queueDir} {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
	}
	metaOut, err := command(env, cli, "site", "-metadata-only", "-dir", metadataDir, archiveOrgURL)
	if err != nil {
		return fmt.Errorf("Archive.org metadata: %s: %w", metaOut, err)
	}
	metaPath := strings.TrimSpace(string(metaOut))
	if err := containedFile(metadataDir, metaPath); err != nil {
		return fmt.Errorf("Archive.org metadata: %w", err)
	}
	metaBytes, err := os.ReadFile(metaPath)
	if err != nil || len(metaBytes) == 0 || len(metaBytes) > 16<<20 {
		return fmt.Errorf("Archive.org metadata size/read: %d bytes: %w", len(metaBytes), err)
	}
	var info struct {
		ID           string `json:"id"`
		Title        string `json:"title"`
		ExtractorKey string `json:"extractor_key"`
	}
	if err := json.Unmarshal(metaBytes, &info); err != nil || info.ID != "Election_Ads/Commercial-Nixon1960ElectionAdToughonDefense.mpg" || info.Title == "" || info.ExtractorKey != "ArchiveOrg" {
		return fmt.Errorf("unexpected Archive.org metadata: %+v: %w", info, err)
	}
	directOut, err := command(env, cli, "site", "-format", "0", "-dir", directDir, archiveOrgURL)
	if err != nil {
		return fmt.Errorf("direct Archive.org media: %s: %w", directOut, err)
	}
	direct, err := readSmallMP4(directDir, strings.TrimSpace(string(directOut)))
	if err != nil {
		return fmt.Errorf("direct Archive.org media: %w", err)
	}
	added, err := command(env, cli, "add", "-json", "-type", "site", "-format", "0", "-dir", queueDir, archiveOrgURL)
	if err != nil {
		return fmt.Errorf("queued Archive.org media: %s: %w", added, err)
	}
	var queued job
	if err := json.Unmarshal(added, &queued); err != nil || queued.ID == "" {
		return fmt.Errorf("invalid queued Archive.org job: %s: %w", added, err)
	}
	completed, err := awaitJob(env, cli, queued.ID, "completed")
	if err != nil || len(completed.Files) != 1 {
		return fmt.Errorf("queued Archive.org media: %+v: %w", completed, err)
	}
	queuedMedia, err := readSmallMP4(queueDir, completed.Files[0])
	if err != nil || !bytes.Equal(direct, queuedMedia) {
		return fmt.Errorf("queued Archive.org media differs from direct (%d versus %d bytes): %w", len(queuedMedia), len(direct), err)
	}
	fmt.Printf("verified Archive.org metadata, direct and queued public-domain MP4 (%d bytes)\n", len(direct))
	return nil
}

func smokeYouTube(temp string, env []string, cli string) error {
	metadataDir := filepath.Join(temp, "youtube-metadata")
	directDir := filepath.Join(temp, "youtube-direct")
	queueDir := filepath.Join(temp, "youtube-queue")
	for _, dir := range []string{metadataDir, directDir, queueDir} {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
	}
	metaOut, err := command(env, cli, "site", "-metadata-only", "-dir", metadataDir, youTubeURL)
	if err != nil {
		return fmt.Errorf("YouTube metadata: %s: %w", metaOut, err)
	}
	metaPath := strings.TrimSpace(string(metaOut))
	if err := containedFile(metadataDir, metaPath); err != nil {
		return fmt.Errorf("YouTube metadata: %w", err)
	}
	metaBytes, err := os.ReadFile(metaPath)
	if err != nil || len(metaBytes) == 0 || len(metaBytes) > 16<<20 {
		return fmt.Errorf("YouTube metadata size/read: %d bytes: %w", len(metaBytes), err)
	}
	var info struct {
		ID           string `json:"id"`
		Title        string `json:"title"`
		ExtractorKey string `json:"extractor_key"`
		Duration     int    `json:"duration"`
	}
	if err := json.Unmarshal(metaBytes, &info); err != nil || info.ID != "DTi8wZ1a1TA" || info.Title == "" || info.ExtractorKey != "Youtube" || info.Duration != 10 {
		return fmt.Errorf("unexpected YouTube test clip metadata: %+v: %w", info, err)
	}
	directOut, err := command(env, cli, "site", "-format", "160", "-dir", directDir, youTubeURL)
	if err != nil {
		return fmt.Errorf("direct YouTube media: %s: %w", directOut, err)
	}
	direct, err := readSmallMP4(directDir, strings.TrimSpace(string(directOut)))
	if err != nil {
		return fmt.Errorf("direct YouTube media: %w", err)
	}
	added, err := command(env, cli, "add", "-json", "-type", "site", "-format", "160", "-dir", queueDir, youTubeURL)
	if err != nil {
		return fmt.Errorf("queued YouTube media: %s: %w", added, err)
	}
	var queued job
	if err := json.Unmarshal(added, &queued); err != nil || queued.ID == "" {
		return fmt.Errorf("invalid queued YouTube job: %s: %w", added, err)
	}
	completed, err := awaitJob(env, cli, queued.ID, "completed")
	if err != nil || len(completed.Files) != 1 {
		return fmt.Errorf("queued YouTube media: %+v: %w", completed, err)
	}
	queuedMedia, err := readSmallMP4(queueDir, completed.Files[0])
	if err != nil || !bytes.Equal(direct, queuedMedia) {
		return fmt.Errorf("queued YouTube media differs from direct (%d versus %d bytes): %w", len(queuedMedia), len(direct), err)
	}
	fmt.Printf("verified YouTube test clip metadata, direct and queued format 160 MP4 (%d bytes)\n", len(direct))
	return nil
}

func smokeAudio(temp string, env []string, cli string) error {
	directDir := filepath.Join(temp, "audio-direct")
	queueDir := filepath.Join(temp, "audio-queue")
	for _, dir := range []string{directDir, queueDir} {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
	}
	out, err := command(env, cli, "site", "-audio-format", "wav", "-dir", directDir, fixtureURL)
	if err != nil {
		return fmt.Errorf("direct audio: %s: %w", out, err)
	}
	direct, err := readWAV(directDir, strings.TrimSpace(string(out)))
	if err != nil {
		return fmt.Errorf("direct audio: %w", err)
	}
	added, err := command(env, cli, "add", "-json", "-type", "site", "-audio-format", "wav", "-dir", queueDir, fixtureURL)
	if err != nil {
		return fmt.Errorf("queue audio: %s: %w", added, err)
	}
	var queued job
	if err := json.Unmarshal(added, &queued); err != nil || queued.ID == "" {
		return fmt.Errorf("invalid queued audio job: %s: %w", added, err)
	}
	completed, err := awaitJob(env, cli, queued.ID, "completed")
	if err != nil || len(completed.Files) != 1 {
		return fmt.Errorf("queued audio: %+v: %w", completed, err)
	}
	queuedAudio, err := readWAV(queueDir, completed.Files[0])
	if err != nil || !bytes.Equal(direct, queuedAudio) {
		return fmt.Errorf("queued audio differs from direct audio (%d versus %d bytes): %w", len(queuedAudio), len(direct), err)
	}
	fmt.Printf("verified direct and queued Wikimedia WAV extraction (%d bytes)\n", len(direct))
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

func readWAV(dir, path string) ([]byte, error) {
	if err := containedFile(dir, path); err != nil {
		return nil, err
	}
	if filepath.Ext(path) != ".wav" {
		return nil, fmt.Errorf("expected a WAV path, got %q", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 44 || len(data) > 10<<20 || !bytes.Equal(data[:4], []byte("RIFF")) || !bytes.Equal(data[8:12], []byte("WAVE")) {
		return nil, fmt.Errorf("expected a small WAV file, got %d bytes at %q", len(data), path)
	}
	codec, err := command(nil, "ffprobe", "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=codec_name", "-of", "default=noprint_wrappers=1:nokey=1", path)
	if err != nil {
		return nil, fmt.Errorf("ffprobe audio: %w", err)
	}
	if strings.TrimSpace(string(codec)) != "pcm_s16le" {
		return nil, fmt.Errorf("expected decodable PCM audio, got ffprobe codec %q", strings.TrimSpace(string(codec)))
	}
	return data, nil
}

func readSmallMP4(dir, path string) ([]byte, error) {
	if err := containedFile(dir, path); err != nil {
		entries, listErr := os.ReadDir(dir)
		if listErr != nil {
			return nil, fmt.Errorf("%w; list output directory: %v", err, listErr)
		}
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		return nil, fmt.Errorf("%w; output directory entries: %q", err, names)
	}
	if filepath.Ext(path) != ".mp4" {
		return nil, fmt.Errorf("expected an MP4 path, got %q", path)
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) < 1024 || len(data) > 8<<20 || !bytes.Equal(data[4:8], []byte("ftyp")) {
		return nil, fmt.Errorf("expected a small MP4 file, got %d bytes at %q: %w", len(data), path, err)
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
