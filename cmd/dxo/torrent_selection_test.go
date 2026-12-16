package main

import (
	"context"
	"crypto/sha1"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeebo/bencode"
)

func TestTorrentFilesCLIAndSelectionFlagValidation(t *testing.T) {
	hash := sha1.Sum([]byte("payload"))
	info, err := bencode.EncodeBytes(map[string]any{"name": "payload.bin", "length": int64(7), "piece length": 16 << 10, "pieces": hash[:]})
	if err != nil {
		t.Fatal(err)
	}
	meta, err := bencode.EncodeBytes(struct {
		Info bencode.RawMessage `bencode:"info"`
	}{info})
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "sample.torrent")
	if err := os.WriteFile(source, meta, 0600); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = old }()
	if err := run(context.Background(), []string{"torrent", "files", source}); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	output, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(output), "7\tpayload.bin") || !strings.Contains(string(output), "Info hash:") {
		t.Fatalf("CLI preview: %s", output)
	}
	if err := run(context.Background(), []string{"add", "-type", "file", "-file", "payload.bin", "-o", filepath.Join(t.TempDir(), "out"), "https://example.com/file"}); err == nil || !strings.Contains(err.Error(), "-file is available for torrent") {
		t.Fatalf("file job selection error: %v", err)
	}
	if err := run(context.Background(), []string{"add", "-type", "torrent", "-file", "payload.bin", "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"}); err == nil || !strings.Contains(err.Error(), "local .torrent") {
		t.Fatalf("magnet selection error: %v", err)
	}
}
