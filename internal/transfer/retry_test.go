package transfer

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDownloadRetriesTransientStatusAndTimeout(t *testing.T) {
	var calls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch calls.Add(1) {
		case 1:
			return response(503, nil, nil), nil
		case 2:
			return nil, &net.DNSError{Err: "temporary timeout", IsTimeout: true}
		default:
			return response(200, nil, []byte("complete")), nil
		}
	})}
	output := filepath.Join(t.TempDir(), "out.bin")
	if err := Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 1, Client: client}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || string(got) != "complete" || calls.Load() != 4 {
		t.Fatalf("output=%q err=%v calls=%d", got, err, calls.Load())
	}
}

func TestDownloadDoesNotRetryPermanentStatus(t *testing.T) {
	var calls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return response(404, nil, nil), nil
	})}
	output := filepath.Join(t.TempDir(), "out.bin")
	if err := Download(context.Background(), Config{URL: "https://example.com/missing", Output: output, Parts: 1, Client: client}); err == nil {
		t.Fatal("404 succeeded")
	}
	if calls.Load() != 1 {
		t.Fatalf("retried 404 %d times", calls.Load())
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("published failed download: %v", err)
	}
}

type interruptedBody struct {
	read bool
	data string
}

func (b *interruptedBody) Read(p []byte) (int, error) {
	if !b.read {
		b.read = true
		return copy(p, b.data), nil
	}
	return 0, &net.DNSError{Err: "body timeout", IsTimeout: true}
}
func (b *interruptedBody) Close() error { return nil }

func TestDownloadRetriesInterruptedBodyFromStart(t *testing.T) {
	var calls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		call := calls.Add(1)
		if call == 2 {
			return &http.Response{StatusCode: 200, Status: "200 OK", Body: &interruptedBody{data: "partial"}, Header: make(http.Header)}, nil
		}
		return response(200, nil, []byte("complete file")), nil
	})}
	output := filepath.Join(t.TempDir(), "out.bin")
	if err := Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 1, Client: client}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || string(got) != "complete file" || calls.Load() != 3 {
		t.Fatalf("output=%q err=%v calls=%d", got, err, calls.Load())
	}
}

func TestDownloadRetriesInterruptedRangeBody(t *testing.T) {
	want := "abcdefgh"
	var firstRangeCalls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rangeHeader := r.Header.Get("Range")
		if rangeHeader == "bytes=0-0" {
			return response(206, http.Header{"Etag": {`"v1"`}, "Content-Range": {"bytes 0-0/8"}}, []byte("a")), nil
		}
		if rangeHeader == "bytes=0-3" {
			if firstRangeCalls.Add(1) == 1 {
				return &http.Response{StatusCode: 206, Status: "206 Partial Content", Header: http.Header{"Etag": {`"v1"`}, "Content-Range": {"bytes 0-3/8"}}, Body: &interruptedBody{data: "ab"}}, nil
			}
			return response(206, http.Header{"Etag": {`"v1"`}, "Content-Range": {"bytes 0-3/8"}}, []byte(want[:4])), nil
		}
		if rangeHeader == "bytes=4-7" {
			return response(206, http.Header{"Etag": {`"v1"`}, "Content-Range": {"bytes 4-7/8"}}, []byte(want[4:])), nil
		}
		return response(400, nil, nil), nil
	})}
	output := filepath.Join(t.TempDir(), "out.bin")
	if err := Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 2, Client: client}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || string(got) != want || firstRangeCalls.Load() != 2 {
		t.Fatalf("output=%q err=%v first range calls=%d", got, err, firstRangeCalls.Load())
	}
}

func TestInterruptedBodyExhaustionLeavesNoDestination(t *testing.T) {
	var requests atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if requests.Add(1) == 1 {
			return response(200, nil, nil), nil // probe
		}
		return &http.Response{StatusCode: 200, Status: "200 OK", Body: &interruptedBody{data: "half"}, Header: make(http.Header)}, nil
	})}
	output := filepath.Join(t.TempDir(), "out.bin")
	if err := Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 1, Client: client}); err == nil {
		t.Fatal("interrupted body succeeded")
	}
	if requests.Load() != maxHTTPAttempts+1 {
		t.Fatalf("body attempts = %d", requests.Load()-1)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("published incomplete output: %v", err)
	}
}

func TestRetryAfterBoundAndCancellation(t *testing.T) {
	if got := retryDelay(0, &http.Response{Header: http.Header{"Retry-After": {"3600"}}}); got != maxRetryDelay {
		t.Fatalf("Retry-After bound = %s", got)
	}
	if got := retryDelay(0, &http.Response{Header: http.Header{"Retry-After": {"invalid"}}}); got != 100*time.Millisecond {
		t.Fatalf("invalid Retry-After delay = %s", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	called := make(chan struct{}, 1)
	var count atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		count.Add(1)
		called <- struct{}{}
		return response(429, http.Header{"Retry-After": {"3600"}}, nil), nil
	})}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://example.com/file", nil)
	done := make(chan error, 1)
	go func() {
		resp, err := DoWithRetry(ctx, client, req)
		if resp != nil {
			resp.Body.Close()
		}
		done <- err
	}()
	<-called
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || count.Load() != 1 {
			t.Fatalf("cancel error=%v requests=%d", err, count.Load())
		}
	case <-time.After(time.Second):
		t.Fatal("retry wait ignored cancellation")
	}
}

func TestRetryStatusExhaustionIsBounded(t *testing.T) {
	var count atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		count.Add(1)
		return response(503, nil, []byte("busy")), nil
	})}
	req, _ := http.NewRequest(http.MethodGet, "https://example.com/file", nil)
	resp, err := DoWithRetry(context.Background(), client, req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if count.Load() != maxHTTPAttempts || resp.StatusCode != 503 || !strings.Contains(string(body), "busy") {
		t.Fatalf("attempts=%d status=%d body=%s", count.Load(), resp.StatusCode, body)
	}
}
