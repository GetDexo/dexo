package transfer

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/piecehash"
)

func TestResumeReusesVerifiedPart(t *testing.T) {
	want := bytes.Repeat([]byte("resumable-download"), 256)
	var phase atomic.Int32
	var firstPartRequests atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rangeHeader := r.Header.Get("Range")
		if rangeHeader == "bytes=0-0" {
			return response(206, http.Header{"Etag": {`"v1"`}, "Content-Range": {fmt.Sprintf("bytes 0-0/%d", len(want))}}, want[:1]), nil
		}
		start, end := requestedBounds(t, rangeHeader)
		if start == 0 {
			firstPartRequests.Add(1)
		}
		if phase.Load() == 0 && start > 0 {
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		return response(206, http.Header{"Etag": {`"v1"`}, "Content-Range": {fmt.Sprintf("bytes %d-%d/%d", start, end, len(want))}}, want[start:end+1]), nil
	})}
	dir := t.TempDir()
	output := filepath.Join(dir, "out.bin")
	partial := filepath.Join(dir, ".partial")
	cfg := Config{URL: "https://example.com/file", Output: output, Parts: 2, Client: client, ResumePath: partial}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- Download(ctx, cfg) }()
	waitForSavedPart(t, partial+".json", 0, result)
	cancel()
	if err := <-result; err == nil {
		t.Fatal("interrupted transfer succeeded")
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("output exists after interruption: %v", err)
	}
	phase.Store(1)
	if err := Download(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("resumed output mismatch: %v", err)
	}
	if firstPartRequests.Load() != 1 {
		t.Fatalf("first part fetched %d times, want 1", firstPartRequests.Load())
	}
	if _, err := os.Stat(partial); !os.IsNotExist(err) {
		t.Fatalf("partial remains after completion: %v", err)
	}
}

func TestFailedFullFallbackPreservesVerifiedPartial(t *testing.T) {
	want := bytes.Repeat([]byte("server-range-recovery"), 256)
	dir := t.TempDir()
	cfg := Config{URL: "https://example.com/file", Output: filepath.Join(dir, "out.bin"), Parts: 2, ResumePath: filepath.Join(dir, ".partial")}
	meta := resource{size: int64(len(want)), validator: `"v1"`, key: "ETag", finalURL: cfg.URL}
	manifest := newManifest(cfg, meta)
	if err := os.WriteFile(cfg.ResumePath, want, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(cfg.ResumePath)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := hashPart(f, manifest.Parts[0])
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	manifest.Parts[0].Done, manifest.Parts[0].Hash = true, hash
	if err := writeManifest(cfg.ResumePath+".json", manifest); err != nil {
		t.Fatal(err)
	}
	var phase atomic.Int32
	var firstPartRequests atomic.Int32
	cfg.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if phase.Load() == 0 {
			if r.Header.Get("Range") != "bytes=0-0" {
				return response(http.StatusServiceUnavailable, nil, nil), nil
			}
			return response(http.StatusOK, nil, nil), nil
		}
		if r.Header.Get("Range") == "bytes=0-0" {
			return response(http.StatusPartialContent, http.Header{"Etag": {`"v1"`}, "Content-Range": {fmt.Sprintf("bytes 0-0/%d", len(want))}}, want[:1]), nil
		}
		start, end := requestedBounds(t, r.Header.Get("Range"))
		if start == 0 {
			firstPartRequests.Add(1)
		}
		return response(http.StatusPartialContent, http.Header{"Etag": {`"v1"`}, "Content-Range": {fmt.Sprintf("bytes %d-%d/%d", start, end, len(want))}}, want[start:end+1]), nil
	})}
	if err := Download(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "Service Unavailable") {
		t.Fatalf("failed full fallback error = %v", err)
	}
	if _, err := os.Stat(cfg.Output); !os.IsNotExist(err) {
		t.Fatalf("output exists after failed full fallback: %v", err)
	}
	if saved, err := readManifest(cfg.ResumePath + ".json"); err != nil || !saved.Parts[0].Done {
		t.Fatalf("verified partial lost after failed full fallback: %+v, %v", saved, err)
	}
	phase.Store(1)
	if err := Download(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(cfg.Output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("resumed output mismatch: %v", err)
	}
	if firstPartRequests.Load() != 0 {
		t.Fatalf("verified first part was fetched %d times", firstPartRequests.Load())
	}
	for _, path := range []string{cfg.ResumePath, cfg.ResumePath + ".json"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("partial remains after completion %s: %v", path, err)
		}
	}
}

func TestChangedValidatorRestartsPartial(t *testing.T) {
	oldData := bytes.Repeat([]byte("a"), 4096)
	newData := bytes.Repeat([]byte("b"), 4096)
	var phase atomic.Int32
	var firstPartRequests atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		data, etag := oldData, `"old"`
		if phase.Load() == 1 {
			data, etag = newData, `"new"`
		}
		if r.Header.Get("Range") == "bytes=0-0" {
			return response(206, http.Header{"Etag": {etag}, "Content-Range": {fmt.Sprintf("bytes 0-0/%d", len(data))}}, data[:1]), nil
		}
		start, end := requestedBounds(t, r.Header.Get("Range"))
		if start == 0 {
			firstPartRequests.Add(1)
		}
		if phase.Load() == 0 && start > 0 {
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		return response(206, http.Header{"Etag": {etag}, "Content-Range": {fmt.Sprintf("bytes %d-%d/%d", start, end, len(data))}}, data[start:end+1]), nil
	})}
	dir := t.TempDir()
	cfg := Config{URL: "https://example.com/file", Output: filepath.Join(dir, "out.bin"), Parts: 2, Client: client, ResumePath: filepath.Join(dir, ".partial")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- Download(ctx, cfg) }()
	waitForSavedPart(t, cfg.ResumePath+".json", 0, result)
	cancel()
	<-result
	phase.Store(1)
	if err := Download(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(cfg.Output)
	if err != nil || !bytes.Equal(got, newData) {
		t.Fatalf("changed output mismatch: %v", err)
	}
	if firstPartRequests.Load() != 2 {
		t.Fatalf("first part fetched %d times, want 2", firstPartRequests.Load())
	}
}

func TestDamagedSavedPartIsFetchedAgain(t *testing.T) {
	want := bytes.Repeat([]byte("safe-bytes"), 512)
	dir := t.TempDir()
	cfg := Config{URL: "https://example.com/file", Output: filepath.Join(dir, "out.bin"), Parts: 2, ResumePath: filepath.Join(dir, ".partial")}
	meta := resource{size: int64(len(want)), validator: `"v1"`, key: "ETag", finalURL: cfg.URL}
	manifest := newManifest(cfg, meta)
	if err := os.WriteFile(cfg.ResumePath, want, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(cfg.ResumePath)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := hashPart(f, manifest.Parts[0])
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	manifest.Parts[0].Done, manifest.Parts[0].Hash = true, hash
	if err := writeManifest(cfg.ResumePath+".json", manifest); err != nil {
		t.Fatal(err)
	}
	f, err = os.OpenFile(cfg.ResumePath, os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte("X"), 0); err != nil {
		t.Fatal(err)
	}
	f.Close()
	var firstPartRequests atomic.Int32
	cfg.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Range") == "bytes=0-0" {
			return response(206, http.Header{"Etag": {`"v1"`}, "Content-Range": {fmt.Sprintf("bytes 0-0/%d", len(want))}}, want[:1]), nil
		}
		start, end := requestedBounds(t, r.Header.Get("Range"))
		if start == 0 {
			firstPartRequests.Add(1)
		}
		return response(206, http.Header{"Etag": {`"v1"`}, "Content-Range": {fmt.Sprintf("bytes %d-%d/%d", start, end, len(want))}}, want[start:end+1]), nil
	})}
	if err := Download(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(cfg.Output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("output mismatch after corruption: %v", err)
	}
	if firstPartRequests.Load() != 1 {
		t.Fatalf("corrupted part fetched %d times, want 1", firstPartRequests.Load())
	}
}

func TestResumableChecksumMismatchClearsPartial(t *testing.T) {
	want := bytes.Repeat([]byte("verified"), 512)
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Range") == "bytes=0-0" {
			return response(206, http.Header{"Etag": {`"v1"`}, "Content-Range": {fmt.Sprintf("bytes 0-0/%d", len(want))}}, want[:1]), nil
		}
		start, end := requestedBounds(t, r.Header.Get("Range"))
		return response(206, http.Header{"Etag": {`"v1"`}, "Content-Range": {fmt.Sprintf("bytes %d-%d/%d", start, end, len(want))}}, want[start:end+1]), nil
	})}
	dir := t.TempDir()
	cfg := Config{URL: "https://example.com/file", Output: filepath.Join(dir, "out.bin"), Parts: 2, Client: client, ResumePath: filepath.Join(dir, ".partial"), ExpectedSHA256: strings.Repeat("0", 64)}
	if err := Download(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("checksum error = %v", err)
	}
	for _, path := range []string{cfg.Output, cfg.ResumePath, cfg.ResumePath + ".json"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("unexpected file %s: %v", path, err)
		}
	}
}

func TestResumablePieceMismatchClearsPartial(t *testing.T) {
	want := []byte("abcXX")
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Range") == "bytes=0-0" {
			return response(206, http.Header{"Etag": {`"v1"`}, "Content-Range": {fmt.Sprintf("bytes 0-0/%d", len(want))}}, want[:1]), nil
		}
		start, end := requestedBounds(t, r.Header.Get("Range"))
		return response(206, http.Header{"Etag": {`"v1"`}, "Content-Range": {fmt.Sprintf("bytes %d-%d/%d", start, end, len(want))}}, want[start:end+1]), nil
	})}
	dir := t.TempDir()
	cfg := Config{URL: "https://example.com/file", Output: filepath.Join(dir, "out.bin"), Parts: 2, Client: client, ResumePath: filepath.Join(dir, ".partial"), ExpectedPieces: &piecehash.SHA256{Length: 3, Hashes: []string{
		"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", // abc
		strings.Repeat("0", 64), // deliberately wrong for XX
	}}}
	if err := Download(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "piece 1 mismatch") {
		t.Fatalf("piece error = %v", err)
	}
	for _, path := range []string{cfg.Output, cfg.ResumePath, cfg.ResumePath + ".json"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("unexpected file %s: %v", path, err)
		}
	}
}

func requestedBounds(t *testing.T, value string) (int, int) {
	t.Helper()
	if !strings.HasPrefix(value, "bytes=") {
		t.Fatalf("unexpected range %q", value)
	}
	bounds := strings.Split(strings.TrimPrefix(value, "bytes="), "-")
	if len(bounds) != 2 {
		t.Fatalf("unexpected range %q", value)
	}
	start, err1 := strconv.Atoi(bounds[0])
	end, err2 := strconv.Atoi(bounds[1])
	if err1 != nil || err2 != nil {
		t.Fatalf("unexpected range %q", value)
	}
	return start, end
}

func waitForSavedPart(t *testing.T, path string, index int, result <-chan error) {
	t.Helper()
	// Windows CI can spend time flushing the partial file while other packages
	// compile and run. Require the saved part, but allow a loaded runner time to
	// finish the sync; fail promptly if the transfer itself already stopped.
	deadline := time.Now().Add(60 * time.Second)
	var lastErr error
	var lastManifest resumeManifest
	for time.Now().Before(deadline) {
		manifest, err := readManifest(path)
		if err == nil && len(manifest.Parts) > index && manifest.Parts[index].Done {
			return
		}
		lastErr = err
		lastManifest = manifest
		select {
		case err := <-result:
			t.Fatalf("transfer stopped before saving part %d: %v", index, err)
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("part %d was not saved in %s: last manifest read: %v; last parts: %+v", index, path, lastErr, lastManifest.Parts)
}
