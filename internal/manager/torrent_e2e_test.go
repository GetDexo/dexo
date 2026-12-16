package manager

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/torrentadapter"
	"github.com/cenkalti/rain/v2/torrent"
	"github.com/zeebo/bencode"
)

// This is an actual peer-to-peer transfer. Both sessions bind to loopback,
// DHT is disabled, and the magnet specifies only the local seeder as a peer.
func TestTorrentDownloadFromLocalSeeder(t *testing.T) {
	const name = "payload.bin"
	content := bytes.Repeat([]byte("Dexo local swarm fixture."), 4096)
	const pieceSize = 16 << 10
	var pieces []byte
	for off := 0; off < len(content); off += pieceSize {
		end := off + pieceSize
		if end > len(content) {
			end = len(content)
		}
		h := sha1.Sum(content[off:end])
		pieces = append(pieces, h[:]...)
	}
	info, err := bencode.EncodeBytes(map[string]any{
		"length": int64(len(content)), "name": name,
		"piece length": pieceSize, "pieces": pieces,
	})
	if err != nil {
		t.Fatal(err)
	}
	meta, err := bencode.EncodeBytes(struct {
		Info bencode.RawMessage `bencode:"info"`
	}{Info: info})
	if err != nil {
		t.Fatal(err)
	}
	infoHash := sha1.Sum(info)

	seedRoot := t.TempDir()
	seedCfg := torrent.DefaultConfig
	seedCfg.Database = filepath.Join(seedRoot, "seed.db")
	seedCfg.DataDir = seedRoot
	seedCfg.Host = "127.0.0.1"
	seedCfg.DHTEnabled = false
	seedCfg.PEXEnabled = false
	seedCfg.RPCEnabled = false
	seedCfg.MaxOpenFiles = 0
	seed, err := torrent.NewSession(seedCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := seed.Close(); err != nil {
			t.Error(err)
		}
	}()
	seedTorrent, err := seed.AddTorrent(bytes.NewReader(meta), &torrent.AddTorrentOptions{ID: "seed", Stopped: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(seedRoot, "seed"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seedRoot, "seed", name), content, 0600); err != nil {
		t.Fatal(err)
	}
	if err := seedTorrent.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-seedTorrent.NotifyComplete():
	case err := <-seedTorrent.NotifyStop():
		t.Fatalf("seeder stopped: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("seeder did not verify local data")
	}
	var port int
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		port = seedTorrent.Stats().Port
		if port > 0 {
			if conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)), 100*time.Millisecond); err == nil {
				_ = conn.Close()
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if port == 0 {
		t.Fatal("seeder has no peer port")
	}
	addr := net.JoinHostPort("127.0.0.1", fmt.Sprint(port))
	magnet := "magnet:?xt=urn:btih:" + hex.EncodeToString(infoHash[:]) + "&x.pe=" + addr

	stateRoot, outputRoot := t.TempDir(), t.TempDir()
	m, err := Open(stateRoot)
	if err != nil {
		t.Fatal(err)
	}
	paused := make(chan struct{})
	var pauseOnce sync.Once
	m.torrentRun = func(ctx context.Context, cfg torrentadapter.Config) ([]string, error) {
		cfg.DisableDHT = true
		cfg.DownloadKBps = 64
		originalProgress := cfg.OnProgress
		cfg.OnProgress = func(done, total int64) {
			originalProgress(done, total)
			if done <= 0 || done >= total {
				return
			}
			pauseOnce.Do(func() {
				if _, err := m.Action(cfg.ID, "pause"); err != nil {
					t.Errorf("pause: %v", err)
				}
				close(paused)
			})
		}
		return torrentadapter.Run(ctx, cfg)
	}
	job, err := m.AddTorrent(magnet, outputRoot)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	finished := make(chan struct{})
	go func() { m.Run(ctx); close(finished) }()
	select {
	case <-paused:
	case <-ctx.Done():
		t.Fatal("torrent was not paused")
	}
	if got, err := m.Get(job.ID); err != nil || got.State != Paused {
		t.Fatalf("paused job = %+v, %v", got, err)
	} else if got.BytesDone <= 0 || got.BytesDone >= got.TotalBytes {
		t.Fatalf("expected verified partial bytes before resume, got %d/%d", got.BytesDone, got.TotalBytes)
	}
	if _, err := m.Action(job.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	for {
		got, err := m.Get(job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.State == Completed {
			if got.BytesDone != int64(len(content)) || got.TotalBytes != int64(len(content)) {
				t.Fatalf("progress = %d/%d", got.BytesDone, got.TotalBytes)
			}
			if len(got.Files) != 1 {
				t.Fatalf("files = %v", got.Files)
			}
			data, err := os.ReadFile(got.Files[0])
			if err != nil || !bytes.Equal(data, content) {
				t.Fatalf("downloaded bytes mismatch: %v", err)
			}
			cancel()
			<-finished
			return
		}
		if got.State == Failed {
			t.Fatalf("torrent failed: %s", got.Error)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("torrent timed out in %s: %s", got.State, got.Error)
		case <-time.After(50 * time.Millisecond):
		}
	}
}
