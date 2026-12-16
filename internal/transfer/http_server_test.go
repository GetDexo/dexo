package transfer

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Exercise real HTTP connections, response streaming, and parallel range
// joining. In-memory RoundTrippers cannot catch transport-level mistakes.
func TestParallelRangesFromSlowHTTPServer(t *testing.T) {
	want := bytes.Repeat([]byte("dexo-range-stream"), 16<<10)
	var requests atomic.Int32
	var once sync.Once
	barrier := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var start, end int
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil || start < 0 || end < start || end >= len(want) {
			http.Error(w, "invalid range", http.StatusBadRequest)
			return
		}
		w.Header().Set("ETag", `"stable-v1"`)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(want)))
		if start == 0 && end == 0 {
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(want[:1])
			return
		}
		if requests.Add(1) == 4 {
			once.Do(func() { close(barrier) })
		}
		select {
		case <-barrier:
		case <-r.Context().Done():
			return
		case <-time.After(3 * time.Second):
			http.Error(w, "range requests were not concurrent", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusPartialContent)
		for pos := start; pos <= end; {
			limit := min(pos+1024, end+1)
			if _, err := w.Write(want[pos:limit]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			pos = limit
			time.Sleep(3 * time.Millisecond)
		}
	}))
	defer server.Close()
	var intermediate atomic.Bool
	output := filepath.Join(t.TempDir(), "joined.bin")
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	err := Download(ctx, Config{URL: server.URL + "/file", Output: output, Parts: 4, OnProgress: func(p Progress) {
		if p.Done > 0 && p.Done < int64(len(want)) {
			intermediate.Store(true)
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("joined file differs: %v", err)
	}
	if requests.Load() != 4 || !intermediate.Load() {
		t.Fatalf("range requests = %d; intermediate progress = %v", requests.Load(), intermediate.Load())
	}
}

// ETags are scoped to a resource: two redirect targets can legitimately use
// the same validator and size for different bytes. Never join their ranges.
func TestRejectsRangesRedirectedToDifferentResources(t *testing.T) {
	const size = 64
	first := bytes.Repeat([]byte("a"), size)
	second := bytes.Repeat([]byte("b"), size)
	var ranges atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file" {
			target := "/first"
			if r.Header.Get("Range") != "bytes=0-0" && ranges.Add(1)%2 == 0 {
				target = "/second"
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		var body []byte
		switch r.URL.Path {
		case "/first":
			body = first
		case "/second":
			body = second
		default:
			http.NotFound(w, r)
			return
		}
		var start, end int
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil || start < 0 || end < start || end >= len(body) {
			http.Error(w, "invalid range", http.StatusBadRequest)
			return
		}
		w.Header().Set("ETag", `"same-validator"`)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(body)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(body[start : end+1])
	}))
	defer server.Close()
	output := filepath.Join(t.TempDir(), "joined.bin")
	err := Download(context.Background(), Config{URL: server.URL + "/file", Output: output, Parts: 4})
	if err == nil || !strings.Contains(err.Error(), "redirected to a different resource") {
		t.Fatalf("expected redirect-target rejection, got %v", err)
	}
	if _, statErr := os.Stat(output); !os.IsNotExist(statErr) {
		t.Fatalf("published mixed-resource download: %v", statErr)
	}
}

func TestParallelRangesFollowStableRedirect(t *testing.T) {
	want := bytes.Repeat([]byte("stable-target"), 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file" {
			http.Redirect(w, r, "/data", http.StatusFound)
			return
		}
		if r.URL.Path != "/data" {
			http.NotFound(w, r)
			return
		}
		var start, end int
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil || start < 0 || end < start || end >= len(want) {
			http.Error(w, "invalid range", http.StatusBadRequest)
			return
		}
		w.Header().Set("ETag", `"stable"`)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(want)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(want[start : end+1])
	}))
	defer server.Close()
	output := filepath.Join(t.TempDir(), "joined.bin")
	if err := Download(context.Background(), Config{URL: server.URL + "/file", Output: output, Parts: 4}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("stable redirected download differs: %v", err)
	}
}
