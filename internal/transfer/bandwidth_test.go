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
	"sync"
	"testing"
	"time"
)

func TestParallelRangesShareAggregateBandwidthLimit(t *testing.T) {
	want := bytes.Repeat([]byte("x"), 1024)
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rangeHeader := r.Header.Get("Range")
		if rangeHeader == "bytes=0-0" {
			return response(206, http.Header{"Etag": {`"v1"`}, "Content-Range": {"bytes 0-0/1024"}}, want[:1]), nil
		}
		bounds := strings.Split(strings.TrimPrefix(rangeHeader, "bytes="), "-")
		start, _ := strconv.Atoi(bounds[0])
		end, _ := strconv.Atoi(bounds[1])
		return response(206, http.Header{"Etag": {`"v1"`}, "Content-Range": {fmt.Sprintf("bytes %d-%d/1024", start, end)}}, want[start:end+1]), nil
	})}
	output := filepath.Join(t.TempDir(), "out.bin")
	start := time.Now()
	if err := Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 4, Client: client, BandwidthLimit: 1024}); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 600*time.Millisecond {
		t.Fatalf("parallel workers exceeded aggregate cap: completed in %s", elapsed)
	}
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("output differs after throttling: %v", err)
	}
}

type signalingBody struct {
	once sync.Once
	read chan struct{}
	data []byte
}

func (b *signalingBody) Read(p []byte) (int, error) {
	if len(b.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, b.data)
	b.data = b.data[n:]
	b.once.Do(func() { close(b.read) })
	return n, nil
}
func (b *signalingBody) Close() error { return nil }

func TestBandwidthWaitStopsOnCancellation(t *testing.T) {
	read := make(chan struct{})
	body := &signalingBody{read: read, data: []byte("ab")}
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Range") != "" {
			return response(200, nil, nil), nil
		}
		return &http.Response{StatusCode: 200, Status: "200 OK", Header: make(http.Header), Body: body}, nil
	})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	output := filepath.Join(t.TempDir(), "out.bin")
	done := make(chan error, 1)
	go func() {
		done <- Download(ctx, Config{URL: "https://example.com/file", Output: output, Parts: 1, Client: client, BandwidthLimit: 1})
	}()
	select {
	case <-read:
	case <-time.After(time.Second):
		t.Fatal("first byte was not read")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled download succeeded")
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("bandwidth wait ignored cancellation")
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("canceled download published output: %v", err)
	}
}

func TestBandwidthLimiterValidation(t *testing.T) {
	if _, err := NewBandwidthLimiter(-1); err == nil {
		t.Fatal("negative bandwidth limit accepted")
	}
	limiter, err := NewBandwidthLimiter(0)
	if err != nil || limiter != nil {
		t.Fatalf("unlimited bandwidth = %v, %v", limiter, err)
	}
}
