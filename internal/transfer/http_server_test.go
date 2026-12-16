package transfer

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
