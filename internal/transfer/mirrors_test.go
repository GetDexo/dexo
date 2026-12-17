package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/piecehash"
)

func rangedMirror(t *testing.T, data []byte, etag string, requests *atomic.Int32, wait <-chan struct{}, corruptStart int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", etag)
		var start, end int
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil || start < 0 || end < start || end >= len(data) {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if start != 0 || end != 0 {
			requests.Add(1)
			if wait != nil {
				select {
				case <-wait:
				case <-r.Context().Done():
					return
				}
			}
		}
		body := bytes.Clone(data[start : end+1])
		if start == corruptStart {
			body[0] ^= 0xff
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(body)
	}))
}

func TestDownloadMirrorsCombinesConcurrentOriginsWithSeparateValidators(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 4096)
	hash := sha256.Sum256(data)
	var firstCalls, secondCalls atomic.Int32
	gate := make(chan struct{})
	first := rangedMirror(t, data, `"first"`, &firstCalls, gate, -1)
	defer first.Close()
	second := rangedMirror(t, data, `"second"`, &secondCalls, gate, -1)
	defer second.Close()
	output := filepath.Join(t.TempDir(), "out.bin")
	result := make(chan error, 1)
	go func() {
		result <- DownloadMirrors(context.Background(), Config{Output: output, Parts: 2, ResumePath: output + ".part", ExpectedSHA256: hex.EncodeToString(hash[:])}, []string{first.URL, second.URL})
	}()
	deadline := time.After(3 * time.Second)
	for firstCalls.Load() == 0 || secondCalls.Load() == 0 {
		select {
		case err := <-result:
			t.Fatalf("download ended before both origins sent a part: %v", err)
		case <-deadline:
			t.Fatal("two origins did not start concurrently")
		case <-time.After(5 * time.Millisecond):
		}
	}
	close(gate)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("combined output mismatch: %v", err)
	}
}

func TestDownloadMirrorsRepairsBadPieceFromAnotherOrigin(t *testing.T) {
	data := []byte("abcdefghijkl")
	pieces := &piecehash.SHA256{Length: 3}
	for offset := 0; offset < len(data); offset += 3 {
		sum := sha256.Sum256(data[offset : offset+3])
		pieces.Hashes = append(pieces.Hashes, hex.EncodeToString(sum[:]))
	}
	var badCalls, goodCalls atomic.Int32
	bad := rangedMirror(t, data, `"bad"`, &badCalls, nil, 0)
	defer bad.Close()
	good := rangedMirror(t, data, `"good"`, &goodCalls, nil, -1)
	defer good.Close()
	output := filepath.Join(t.TempDir(), "out.bin")
	if err := DownloadMirrors(context.Background(), Config{Output: output, Parts: 2, ResumePath: output + ".part", ExpectedPieces: pieces}, []string{bad.URL, good.URL}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, data) || badCalls.Load() == 0 || goodCalls.Load() == 0 {
		t.Fatalf("piece repair did not use both sources: bad=%d good=%d err=%v", badCalls.Load(), goodCalls.Load(), err)
	}
}

func TestDownloadMirrorsRequiresTrustedDigest(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer server.Close()
	output := filepath.Join(t.TempDir(), "out")
	err := DownloadMirrors(context.Background(), Config{Output: output, Parts: 2, ResumePath: output + ".part"}, []string{server.URL, server.URL + "/other"})
	if !strings.Contains(fmt.Sprint(err), "unavailable") || calls.Load() != 0 {
		t.Fatalf("unverified mirrors: err=%v calls=%d", err, calls.Load())
	}
}

func TestDownloadMirrorsResumesVerifiedSavedRange(t *testing.T) {
	data := bytes.Repeat([]byte("resume-range"), 4096)
	sum := sha256.Sum256(data)
	var firstCalls, secondCalls atomic.Int32
	first := rangedMirror(t, data, `"first"`, &firstCalls, nil, -1)
	defer first.Close()
	gate := make(chan struct{})
	second := rangedMirror(t, data, `"second"`, &secondCalls, gate, -1)
	defer second.Close()
	output := filepath.Join(t.TempDir(), "out.bin")
	partial := output + ".part"
	cfg := Config{Output: output, Parts: 2, ResumePath: partial, ExpectedSHA256: hex.EncodeToString(sum[:])}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- DownloadMirrors(ctx, cfg, []string{first.URL, second.URL}) }()
	deadline := time.After(3 * time.Second)
	for {
		manifest, err := readManifest(partial + ".json")
		if err == nil && len(manifest.Parts) == 2 && manifest.Parts[0].Done && secondCalls.Load() > 0 {
			break
		}
		select {
		case err := <-result:
			t.Fatalf("transfer ended before first range was durable: %v", err)
		case <-deadline:
			t.Fatal("first range was not saved while second stalled")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	if err := <-result; err == nil {
		t.Fatal("canceled transfer succeeded")
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("canceled transfer published output: %v", err)
	}
	completedFirstCalls := firstCalls.Load()
	close(gate)
	if err := DownloadMirrors(context.Background(), cfg, []string{first.URL, second.URL}); err != nil {
		t.Fatal(err)
	}
	if firstCalls.Load() != completedFirstCalls {
		t.Fatalf("saved first range was fetched again: before=%d after=%d", completedFirstCalls, firstCalls.Load())
	}
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("resumed output mismatch: %v", err)
	}
}
