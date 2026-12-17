package transfer

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// Some origins answer the probe with a range but later ignore If-Range after
// the resource changes. A fresh full GET is still safe; range bytes must not
// be mixed with it, and an old durable partial must not survive.
func TestRangeIgnoredAfterProbeFallsBackToFreshStream(t *testing.T) {
	for _, resumable := range []bool{false, true} {
		name := "one_shot"
		if resumable {
			name = "resumable"
		}
		t.Run(name, func(t *testing.T) {
			old := bytes.Repeat([]byte("before"), 40)
			fresh := bytes.Repeat([]byte("after!"), 40)
			var probes, parts, full atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Header.Get("Range") {
				case "bytes=0-0":
					probes.Add(1)
					w.Header().Set("ETag", `"old"`)
					w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-0/%d", len(old)))
					w.WriteHeader(http.StatusPartialContent)
					_, _ = w.Write(old[:1])
				case "":
					full.Add(1)
					w.Header().Set("ETag", `"new"`)
					_, _ = w.Write(fresh)
				default:
					parts.Add(1)
					if r.Header.Get("If-Range") != `"old"` {
						t.Errorf("If-Range = %q", r.Header.Get("If-Range"))
					}
					w.Header().Set("ETag", `"new"`)
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write(fresh)
				}
			}))
			defer server.Close()
			dir := t.TempDir()
			output := filepath.Join(dir, "file.bin")
			cfg := Config{URL: server.URL + "/file", Output: output, Parts: 4}
			if resumable {
				cfg.ResumePath = filepath.Join(dir, ".partial")
				meta := resource{size: int64(len(old)), validator: `"old"`, key: "ETag", finalURL: cfg.URL}
				manifest := newManifest(cfg, meta)
				partial, err := os.OpenFile(cfg.ResumePath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
				if err != nil {
					t.Fatal(err)
				}
				if err := partial.Truncate(int64(len(old))); err != nil {
					t.Fatal(err)
				}
				first := manifest.Parts[0]
				if _, err := partial.WriteAt(old[first.Start:first.End+1], first.Start); err != nil {
					t.Fatal(err)
				}
				manifest.Parts[0].Hash, err = hashPart(partial, first)
				if err != nil {
					t.Fatal(err)
				}
				manifest.Parts[0].Done = true
				if err := partial.Close(); err != nil {
					t.Fatal(err)
				}
				if err := writeManifest(cfg.ResumePath+".json", manifest); err != nil {
					t.Fatal(err)
				}
			}
			if err := Download(context.Background(), cfg); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(output)
			if err != nil || !bytes.Equal(got, fresh) {
				t.Fatalf("output differs from fresh full response: %v", err)
			}
			if probes.Load() != 1 || parts.Load() < 1 || full.Load() != 1 {
				t.Fatalf("requests: probe=%d parts=%d full=%d", probes.Load(), parts.Load(), full.Load())
			}
			for _, name := range []string{cfg.ResumePath, cfg.ResumePath + ".json"} {
				if cfg.ResumePath == "" {
					break
				}
				if _, err := os.Stat(name); !os.IsNotExist(err) {
					t.Fatalf("stale resume file remains at %s: %v", name, err)
				}
			}
		})
	}
}
