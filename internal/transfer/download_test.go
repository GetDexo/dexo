package transfer

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(status int, headers http.Header, body []byte) *http.Response {
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: headers, Body: io.NopCloser(bytes.NewReader(body))}
}

func TestCanceledFullStreamIsNotPublished(t *testing.T) {
	want := bytes.Repeat([]byte("last-byte-cancel"), 256)
	var requests atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if requests.Add(1) == 1 {
			return response(http.StatusOK, nil, nil), nil // Range-free probe.
		}
		time.Sleep(120 * time.Millisecond) // Allow the progress callback to fire.
		return response(http.StatusOK, nil, want), nil
	})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	output := filepath.Join(t.TempDir(), "canceled.bin")
	err := Download(ctx, Config{URL: "https://example.com/file", Output: output, Parts: 4, Client: client, OnProgress: func(p Progress) {
		if p.Done == int64(len(want)) {
			cancel()
		}
	}})
	if err != context.Canceled {
		t.Fatalf("download error = %v, want cancellation", err)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("canceled output published: %v", err)
	}
}

func TestParallelJoinsRanges(t *testing.T) {
	want := bytes.Repeat([]byte("part-join-works!"), 4096)
	var ranged atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		v := r.Header.Get("Range")
		if v == "" {
			t.Error("unexpected full download")
			return response(500, nil, nil), nil
		}
		if r.Header.Get("If-Range") != "" && r.Header.Get("If-Range") != `"version-1"` {
			t.Error("wrong validator")
			return response(500, nil, nil), nil
		}
		bounds := strings.Split(strings.TrimPrefix(v, "bytes="), "-")
		start, _ := strconv.Atoi(bounds[0])
		end := start
		if bounds[1] != "" {
			end, _ = strconv.Atoi(bounds[1])
		}
		ranged.Add(1)
		return response(http.StatusPartialContent, http.Header{"Etag": {`"version-1"`}, "Content-Range": {fmt.Sprintf("bytes %d-%d/%d", start, end, len(want))}}, want[start:end+1]), nil
	})}
	output := filepath.Join(t.TempDir(), "result.bin")
	if err := Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 4, Client: client}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("joined data mismatch: %v", err)
	}
	if ranged.Load() != 5 {
		t.Fatalf("expected probe plus four ranges; got %d", ranged.Load())
	}
}

func TestFallbackWithoutRangeSupport(t *testing.T) {
	want := []byte("a server that ignores Range")
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return response(http.StatusOK, nil, want), nil
	})}
	output := filepath.Join(t.TempDir(), "result.bin")
	if err := Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 4, Client: client}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("fallback data mismatch: %v", err)
	}
}

func TestRejectsBodyContradictingZeroContentLength(t *testing.T) {
	var requests atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		if r.Header.Get("Range") != "" {
			return response(http.StatusOK, nil, nil), nil
		}
		resp := response(http.StatusOK, http.Header{"Content-Length": {"0"}}, []byte("unexpected data"))
		resp.ContentLength = 0
		return resp, nil
	})}
	output := filepath.Join(t.TempDir(), "result.bin")
	err := Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 4, Client: client})
	if err == nil || !strings.Contains(err.Error(), "more bytes than Content-Length") {
		t.Fatalf("invalid zero-length response error = %v", err)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("published contradictory body: %v", err)
	}
	if requests.Load() != 2 {
		t.Fatalf("HTTP requests = %d, want probe and full GET", requests.Load())
	}
}

func TestRejectsChangedRangeAndLeavesNoDestination(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("If-Range") != "" {
			return response(http.StatusOK, nil, []byte("changed")), nil
		}
		return response(http.StatusPartialContent, http.Header{"Etag": {`"version-1"`}, "Content-Range": {"bytes 0-0/100"}}, []byte("a")), nil
	})}
	dir := t.TempDir()
	output := filepath.Join(dir, "result.bin")
	if err := Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 4, Client: client}); err == nil {
		t.Fatal("expected a range failure")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed download left files: %v, %v", entries, err)
	}
}

func TestRejectsEncodedResponsesWithoutPublishing(t *testing.T) {
	for _, stage := range []string{"probe", "range", "single"} {
		t.Run(stage, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Accept-Encoding") != "identity" {
					t.Errorf("missing identity request encoding: %q", r.Header.Get("Accept-Encoding"))
				}
				if stage == "single" {
					h := http.Header{}
					if r.Header.Get("Range") == "" {
						h.Set("Content-Encoding", "gzip")
					}
					return response(http.StatusOK, h, []byte("file")), nil
				}
				h := http.Header{"Etag": {`"v1"`}, "Content-Range": {"bytes 0-0/4"}}
				body := []byte("f")
				if r.Header.Get("If-Range") != "" {
					h.Set("Content-Range", "bytes 0-1/4")
					body = []byte("fi")
				}
				if stage == "probe" || r.Header.Get("If-Range") != "" {
					h.Set("Content-Encoding", "gzip")
				}
				return response(http.StatusPartialContent, h, body), nil
			})}
			dir := t.TempDir()
			output := filepath.Join(dir, "result.bin")
			err := Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 2, Client: client})
			if err == nil || !strings.Contains(err.Error(), "Content-Encoding") {
				t.Fatalf("expected encoding rejection, got %v", err)
			}
			if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Fatalf("encoded response created destination: %v", err)
			}
		})
	}
}

func TestDoesNotReplaceDestinationCreatedDuringTransfer(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "result.bin")
	var calls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 2 {
			if err := os.WriteFile(output, []byte("other file"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		return response(http.StatusOK, nil, []byte("download")), nil
	})}
	if err := Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 4, Client: client}); err == nil {
		t.Fatal("expected publish failure")
	}
	got, err := os.ReadFile(output)
	if err != nil || string(got) != "other file" {
		t.Fatalf("destination changed: %q, %v", got, err)
	}
}
