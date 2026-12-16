//go:build linux

package manager

import (
	"bytes"
	"context"
	"crypto/sha1"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/torrentadapter"
	"github.com/cenkalti/rain/v2/torrent"
	"github.com/zeebo/bencode"
)

// Both seeders announce over a loopback tracker. Once the first has supplied
// data, it disconnects; the client must finish from the second peer.
func TestTorrentDownloadSurvivesSeederHandoff(t *testing.T) {
	const pieceSize = 16 << 10
	content := bytes.Repeat([]byte("two independent Dexo peers "), 96<<10)
	var hashes []byte
	for offset := 0; offset < len(content); offset += pieceSize {
		end := min(offset+pieceSize, len(content))
		hash := sha1.Sum(content[offset:end])
		hashes = append(hashes, hash[:]...)
	}
	info, err := bencode.EncodeBytes(map[string]any{
		"name": "two-peers.bin", "length": int64(len(content)),
		"piece length": pieceSize, "pieces": hashes,
	})
	if err != nil {
		t.Fatal(err)
	}
	var ports [2]atomic.Int32
	peerIPs := [2]net.IP{net.IPv4(127, 0, 0, 1), net.IPv4(127, 0, 0, 2)}
	tracker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		peers := make([]struct {
			IP   string `bencode:"ip"`
			Port uint16 `bencode:"port"`
		}, 0, 2)
		for i := range ports {
			if port := ports[i].Load(); port > 0 {
				peers = append(peers, struct {
					IP   string `bencode:"ip"`
					Port uint16 `bencode:"port"`
				}{peerIPs[i].String(), uint16(port)})
			}
		}
		body, _ := bencode.EncodeBytes(map[string]any{"interval": int64(1), "peers": peers})
		_, _ = w.Write(body)
	}))
	defer tracker.Close()
	meta, err := bencode.EncodeBytes(struct {
		Announce string             `bencode:"announce"`
		Info     bencode.RawMessage `bencode:"info"`
	}{tracker.URL, info})
	if err != nil {
		t.Fatal(err)
	}
	var sessions [2]*torrent.Session
	var seeds [2]*torrent.Torrent
	for i := range sessions {
		root := t.TempDir()
		cfg := torrent.DefaultConfig
		cfg.Database = filepath.Join(root, "seed.db")
		cfg.DataDir = root
		cfg.Host = peerIPs[i].String()
		cfg.DHTEnabled, cfg.PEXEnabled, cfg.RPCEnabled = false, false, false
		cfg.MaxOpenFiles = 0
		session, err := torrent.NewSession(cfg)
		if err != nil {
			t.Fatal(err)
		}
		sessions[i] = session
		defer func() { _ = session.Close() }()
		id := fmt.Sprintf("seed-%d", i)
		seed, err := session.AddTorrent(bytes.NewReader(meta), &torrent.AddTorrentOptions{ID: id, Stopped: true})
		if err != nil {
			t.Fatal(err)
		}
		seeds[i] = seed
		if err := os.MkdirAll(filepath.Join(root, id), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, id, "two-peers.bin"), content, 0600); err != nil {
			t.Fatal(err)
		}
		if err := seed.Start(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-seed.NotifyComplete():
		case err := <-seed.NotifyStop():
			t.Fatalf("seeder %d stopped: %v", i, err)
		case <-time.After(10 * time.Second):
			t.Fatalf("seeder %d did not verify", i)
		}
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
			port := seed.Stats().Port
			if port > 0 {
				if conn, err := net.DialTimeout("tcp", net.JoinHostPort(peerIPs[i].String(), fmt.Sprint(port)), 100*time.Millisecond); err == nil {
					_ = conn.Close()
					ports[i].Store(int32(port))
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		if ports[i].Load() == 0 {
			t.Fatalf("seeder %d peer port unavailable", i)
		}
	}
	source := filepath.Join(t.TempDir(), "two-peers.torrent")
	if err := os.WriteFile(source, meta, 0600); err != nil {
		t.Fatal(err)
	}
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var stopped atomic.Bool
	var stopOnce sync.Once
	m.torrentRun = func(ctx context.Context, cfg torrentadapter.Config) ([]string, error) {
		cfg.DisableDHT = true
		cfg.DownloadKBps = 256
		original := cfg.OnProgress
		cfg.OnProgress = func(done, total int64) {
			original(done, total)
			if done == 0 || done >= total || total == 0 {
				return
			}
			for _, seed := range seeds {
				if seed.Stats().Bytes.Uploaded > 0 {
					stopOnce.Do(func() {
						if err := seed.Stop(); err != nil {
							t.Errorf("stop first peer: %v", err)
						}
						stopped.Store(true)
					})
					break
				}
			}
		}
		return torrentadapter.Run(ctx, cfg)
	}
	job, err := m.AddTorrent(source, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	go m.Run(ctx)
	for {
		status, err := m.Get(job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if status.State == Completed {
			break
		}
		if status.State == Failed {
			t.Fatalf("torrent failed: %s", status.Error)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("torrent timed out at %d/%d bytes in %s", status.BytesDone, status.TotalBytes, status.State)
		case <-time.After(50 * time.Millisecond):
		}
	}
	if !stopped.Load() || seeds[0].Stats().Bytes.Uploaded == 0 || seeds[1].Stats().Bytes.Uploaded == 0 {
		t.Fatalf("expected handoff with two uploading peers; stopped=%v uploads=%d,%d", stopped.Load(), seeds[0].Stats().Bytes.Uploaded, seeds[1].Stats().Bytes.Uploaded)
	}
	got, err := m.Get(job.ID)
	if err != nil || len(got.Files) != 1 {
		t.Fatalf("completed files: %+v, %v", got, err)
	}
	data, err := os.ReadFile(got.Files[0])
	if err != nil || !bytes.Equal(data, content) {
		t.Fatalf("peer handoff changed content: %v", err)
	}
}
