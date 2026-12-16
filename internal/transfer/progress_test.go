package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type stagedBody struct {
	data    []byte
	release <-chan struct{}
	stage   int
}

func (b *stagedBody) Read(p []byte) (int, error) {
	switch b.stage {
	case 0:
		b.stage++
		time.Sleep(150 * time.Millisecond)
		return copy(p, b.data[:len(b.data)/2]), nil
	case 1:
		b.stage++
		<-b.release
		return copy(p, b.data[len(b.data)/2:]), nil
	default:
		return 0, io.EOF
	}
}
func (b *stagedBody) Close() error { return nil }

func TestProgressReportsLiveBytesAndFinalTotal(t *testing.T) {
	want := []byte("two-stage-download")
	release := make(chan struct{})
	updates := make(chan Progress, 16)
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Range") != "" {
			return response(200, nil, nil), nil
		}
		return &http.Response{StatusCode: 200, Body: &stagedBody{data: want, release: release}, ContentLength: int64(len(want)), Header: make(http.Header)}, nil
	})}
	output := filepath.Join(t.TempDir(), "out.bin")
	result := make(chan error, 1)
	go func() {
		result <- Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 4, Client: client, OnProgress: func(p Progress) { updates <- p }})
	}()
	var partial Progress
	deadline := time.After(3 * time.Second)
wait:
	for {
		select {
		case p := <-updates:
			if p.Done > 0 && p.Done < p.Total {
				partial = p
				break wait
			}
		case <-deadline:
			close(release)
			t.Fatal("no in-flight progress update")
		}
	}
	if partial.Total != int64(len(want)) {
		t.Fatalf("partial progress = %+v", partial)
	}
	close(release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	var final Progress
	for len(updates) > 0 {
		final = <-updates
	}
	if final.Done != int64(len(want)) || final.Total != int64(len(want)) {
		t.Fatalf("final progress = %+v", final)
	}
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("output mismatch: %v", err)
	}
}

func TestSHA256RejectsMismatchBeforePublish(t *testing.T) {
	want := []byte("verified-download")
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return response(200, nil, want), nil
	})}
	dir := t.TempDir()
	output := filepath.Join(dir, "out.bin")
	wrong := strings.Repeat("0", 64)
	err := Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 1, Client: client, ExpectedSHA256: wrong})
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("mismatch error = %v", err)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("mismatched file published: %v", err)
	}
	digest := sha256.Sum256(want)
	if err := Download(context.Background(), Config{URL: "https://example.com/file", Output: output, Parts: 1, Client: client, ExpectedSHA256: strings.ToUpper(hex.EncodeToString(digest[:]))}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("verified output mismatch: %v", err)
	}
}

func TestRejectsInvalidSHA256BeforeNetwork(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Fatal("network called with invalid checksum")
		return nil, nil
	})}
	err := Download(context.Background(), Config{URL: "https://example.com/file", Output: filepath.Join(t.TempDir(), "out"), Parts: 1, Client: client, ExpectedSHA256: "xyz"})
	if err == nil {
		t.Fatal("invalid checksum accepted")
	}
}
