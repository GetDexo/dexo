package manager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type progressBody struct {
	data    []byte
	release <-chan struct{}
	stage   int
}

func (b *progressBody) Read(p []byte) (int, error) {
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
func (b *progressBody) Close() error { return nil }

func TestFileJobProgressIsLiveAndStoredOnCompletion(t *testing.T) {
	want := []byte("managed-progress")
	release := make(chan struct{})
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Range") != "" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(nilReader{}), Header: make(http.Header)}, nil
		}
		return &http.Response{StatusCode: 200, Body: &progressBody{data: want, release: release}, ContentLength: int64(len(want)), Header: make(http.Header)}, nil
	})}
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = client
	hash := sha256.Sum256(want)
	j, err := m.AddWithSHA256("https://example.com/file", filepath.Join(dir, "out.bin"), 4, hex.EncodeToString(hash[:]))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	deadline := time.Now().Add(3 * time.Second)
	for {
		live, err := m.Get(j.ID)
		if err != nil {
			t.Fatal(err)
		}
		if live.BytesDone > 0 && live.BytesDone < live.TotalBytes {
			if live.TotalBytes != int64(len(want)) {
				t.Fatalf("live job = %+v", live)
			}
			break
		}
		if time.Now().After(deadline) {
			close(release)
			t.Fatalf("no live progress: %+v", live)
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(release)
	waitForState(t, m, j.ID, Completed)
	stored, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	done, err := stored.Get(j.ID)
	if err != nil || done.BytesDone != int64(len(want)) || done.TotalBytes != int64(len(want)) || done.SHA256 != hex.EncodeToString(hash[:]) {
		t.Fatalf("stored progress = %+v, %v", done, err)
	}
	if _, err := os.Stat(j.Output); err != nil {
		t.Fatal(err)
	}
}

type nilReader struct{}

func (nilReader) Read([]byte) (int, error) { return 0, io.EOF }
