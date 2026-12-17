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
	"sync/atomic"
	"testing"
	"time"
)

// A strong ETag can change after the probe but before parallel part requests.
// That response must fail instead of publishing a mixture of revisions.
func TestChangingValidatorOverHTTPRejectsParallelParts(t *testing.T) {
	old := bytes.Repeat([]byte("old-version"), 32)
	newData := bytes.Repeat([]byte("new-version"), 32)
	var ranged atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, end, ok := parseFixtureRange(r.Header.Get("Range"), len(old))
		if !ok {
			http.Error(w, "bad range", http.StatusBadRequest)
			return
		}
		if start == 0 && end == 0 {
			writeFixturePart(w, old, `"revision-1"`, start, end)
			return
		}
		if r.Header.Get("If-Range") != `"revision-1"` {
			http.Error(w, "missing If-Range", http.StatusBadRequest)
			return
		}
		ranged.Add(1)
		writeFixturePart(w, newData, `"revision-2"`, start, end)
	}))
	defer server.Close()

	output := filepath.Join(t.TempDir(), "changed.bin")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := Download(ctx, Config{URL: server.URL + "/file", Output: output, Parts: 4})
	if err == nil || !strings.Contains(err.Error(), "changed or returned invalid metadata") {
		t.Fatalf("changed validator error = %v", err)
	}
	if ranged.Load() == 0 {
		t.Fatal("no parallel range was requested")
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("published file after validator changed: %v", err)
	}
}

func TestMisbehavingHTTPRangeResponsesStayUnpublished(t *testing.T) {
	want := bytes.Repeat([]byte("range-content"), 32)
	for _, tc := range []struct {
		name, errorText string
		respond         func(http.ResponseWriter, []byte, int, int)
	}{
		{
			name: "range ignored and full GET rejected", errorText: "download returned 400 Bad Request",
			respond: func(w http.ResponseWriter, data []byte, start, end int) {
				w.Header().Set("ETag", `"stable"`)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(data)
			},
		},
		{
			name: "range omits validator", errorText: "changed or returned invalid metadata",
			respond: func(w http.ResponseWriter, data []byte, start, end int) {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(data[start : end+1])
			},
		},
		{
			name: "wrong total", errorText: "changed or returned invalid metadata",
			respond: func(w http.ResponseWriter, data []byte, start, end int) {
				w.Header().Set("ETag", `"stable"`)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)+1))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(data[start : end+1])
			},
		},
		{
			name: "extra body", errorText: "returned extra data",
			respond: func(w http.ResponseWriter, data []byte, start, end int) {
				w.Header().Set("ETag", `"stable"`)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(append(append([]byte(nil), data[start:end+1]...), '!'))
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				start, end, ok := parseFixtureRange(r.Header.Get("Range"), len(want))
				if !ok {
					http.Error(w, "bad range", http.StatusBadRequest)
					return
				}
				if start == 0 && end == 0 {
					writeFixturePart(w, want, `"stable"`, start, end)
					return
				}
				tc.respond(w, want, start, end)
			}))
			defer server.Close()

			output := filepath.Join(t.TempDir(), "bad.bin")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err := Download(ctx, Config{URL: server.URL + "/file", Output: output, Parts: 4})
			if err == nil || !strings.Contains(err.Error(), tc.errorText) {
				t.Fatalf("bad range error = %v", err)
			}
			if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Fatalf("published file from invalid ranges: %v", err)
			}
		})
	}
}

func TestRangeFreeHTTPServerStreamsOneVerifiedFile(t *testing.T) {
	want := bytes.Repeat([]byte("single-stream"), 64)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := requests.Add(1)
		if request == 1 {
			if r.Header.Get("Range") != "bytes=0-0" {
				http.Error(w, "probe did not request one byte", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusOK) // Ignores Range, so Dexo must use one stream.
			return
		}
		if r.Header.Get("Range") != "" {
			http.Error(w, "unexpected parallel range", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(want)))
		_, _ = w.Write(want)
	}))
	defer server.Close()

	dir := t.TempDir()
	partial := filepath.Join(dir, ".old-partial")
	for _, path := range []string{partial, partial + ".json"} {
		if err := os.WriteFile(path, []byte("stale"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	output := filepath.Join(dir, "streamed.bin")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := Download(ctx, Config{URL: server.URL + "/file", Output: output, Parts: 4, ResumePath: partial}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("single-stream output differs: %v", err)
	}
	if requests.Load() != 2 {
		t.Fatalf("HTTP requests = %d, want probe and one full GET", requests.Load())
	}
	for _, path := range []string{partial, partial + ".json"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("stale partial remains: %s (%v)", path, err)
		}
	}
}

func TestUnknownLengthRangeProbeStreamsOneVerifiedFile(t *testing.T) {
	want := bytes.Repeat([]byte("unknown-complete-length"), 64)
	var probes, full atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Range") {
		case "bytes=0-0":
			probes.Add(1)
			w.Header().Set("Content-Range", "bytes 0-0/*")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(want[:1])
		case "":
			full.Add(1)
			w.Header().Set("Content-Length", fmt.Sprint(len(want)))
			_, _ = w.Write(want)
		default:
			http.Error(w, "unexpected parallel range", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	partial := filepath.Join(dir, ".stale-partial")
	for _, path := range []string{partial, partial + ".json"} {
		if err := os.WriteFile(path, []byte("stale"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	output := filepath.Join(dir, "streamed.bin")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := Download(ctx, Config{URL: server.URL + "/file", Output: output, Parts: 4, ResumePath: partial}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("single-stream output differs: %v", err)
	}
	if probes.Load() != 1 || full.Load() != 1 {
		t.Fatalf("requests probe=%d full=%d, want one of each", probes.Load(), full.Load())
	}
	for _, path := range []string{partial, partial + ".json"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("stale partial remains: %s (%v)", path, err)
		}
	}
}

func TestUnknownLengthProbeRejectsWrongByteRange(t *testing.T) {
	var full atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-0" {
			full.Add(1)
		}
		w.Header().Set("Content-Range", "bytes 1-1/*")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("x"))
	}))
	defer server.Close()

	output := filepath.Join(t.TempDir(), "not-published.bin")
	err := Download(context.Background(), Config{URL: server.URL + "/file", Output: output, Parts: 4})
	if err == nil || !strings.Contains(err.Error(), "invalid probe Content-Range") {
		t.Fatalf("wrong unknown-length probe error = %v", err)
	}
	if full.Load() != 0 {
		t.Fatalf("full GET attempted after invalid probe: %d", full.Load())
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("published invalid response: %v", err)
	}
}

func TestEmptyHTTPResourceFallsBackAfterUnsatisfiedRange(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Range") == "bytes=0-0" {
			w.Header().Set("Content-Range", "bytes */0")
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if r.Header.Get("Range") != "" {
			http.Error(w, "unexpected range", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	dir := t.TempDir()
	partial := filepath.Join(dir, ".old-partial")
	for _, path := range []string{partial, partial + ".json"} {
		if err := os.WriteFile(path, []byte("stale"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	zero := int64(0)
	output := filepath.Join(dir, "empty.bin")
	if err := Download(context.Background(), Config{URL: server.URL + "/empty", Output: output, Parts: 4, ResumePath: partial, ExpectedSize: &zero}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(output); err != nil || info.Size() != 0 {
		t.Fatalf("empty output = %+v, %v", info, err)
	}
	if requests.Load() != 2 {
		t.Fatalf("HTTP requests = %d, want probe and full GET", requests.Load())
	}
	for _, path := range []string{partial, partial + ".json"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("stale partial remains: %s (%v)", path, err)
		}
	}
}

func TestUnsatisfiedNonemptyRangeRemainsAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", "bytes */17")
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
	}))
	defer server.Close()

	output := filepath.Join(t.TempDir(), "not-published.bin")
	err := Download(context.Background(), Config{URL: server.URL + "/bad", Output: output, Parts: 4})
	if err == nil || !strings.Contains(err.Error(), "probe returned") {
		t.Fatalf("nonempty 416 probe error = %v", err)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("published invalid response: %v", err)
	}
}

func TestHTTPRangeValidatorStrength(t *testing.T) {
	old := bytes.Repeat([]byte("old-representation"), 32)
	newData := bytes.Repeat([]byte("new-representation"), 32)
	for _, tc := range []struct {
		name, etag, modified, date string
		parallel                   bool
	}{
		{name: "weak ETag overrides old date", etag: `W/"revision-1"`, modified: "Tue, 15 Nov 1994 12:45:26 GMT", date: "Tue, 15 Nov 1994 12:47:26 GMT"},
		{name: "recent modification is weak", modified: "Tue, 15 Nov 1994 12:45:26 GMT", date: "Tue, 15 Nov 1994 12:45:26 GMT"},
		{name: "malformed ETag is not a validator", etag: "revision-1", modified: "Tue, 15 Nov 1994 12:45:26 GMT", date: "Tue, 15 Nov 1994 12:47:26 GMT"},
		{name: "old modification is strong", modified: "Tue, 15 Nov 1994 12:45:26 GMT", date: "Tue, 15 Nov 1994 12:47:26 GMT", parallel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var probes, parts, full atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Date", tc.date)
				w.Header().Set("Last-Modified", tc.modified)
				if tc.etag != "" {
					w.Header().Set("ETag", tc.etag)
				}
				if r.Header.Get("Range") == "" {
					full.Add(1)
					_, _ = w.Write(newData)
					return
				}
				start, end, ok := parseFixtureRange(r.Header.Get("Range"), len(old))
				if !ok {
					http.Error(w, "bad range", http.StatusBadRequest)
					return
				}
				if start == 0 && end == 0 {
					probes.Add(1)
				} else {
					parts.Add(1)
					if r.Header.Get("If-Range") != tc.modified {
						http.Error(w, "bad If-Range", http.StatusBadRequest)
						return
					}
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(old)))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(old[start : end+1])
			}))
			defer server.Close()

			output := filepath.Join(t.TempDir(), "download.bin")
			if err := Download(context.Background(), Config{URL: server.URL + "/file", Output: output, Parts: 4}); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			want := newData
			if tc.parallel {
				want = old
			}
			if !bytes.Equal(got, want) || probes.Load() != 1 || (parts.Load() > 0) != tc.parallel || (full.Load() > 0) == tc.parallel {
				t.Fatalf("output matched = %t; requests probe=%d parts=%d full=%d", bytes.Equal(got, want), probes.Load(), parts.Load(), full.Load())
			}
		})
	}
}

func parseFixtureRange(value string, size int) (int, int, bool) {
	var start, end int
	if _, err := fmt.Sscanf(value, "bytes=%d-%d", &start, &end); err != nil || start < 0 || end < start || end >= size {
		return 0, 0, false
	}
	return start, end, true
}

func writeFixturePart(w http.ResponseWriter, data []byte, etag string, start, end int) {
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write(data[start : end+1])
}
