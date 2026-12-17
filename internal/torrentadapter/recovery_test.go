package torrentadapter

import (
	"bytes"
	"context"
	"crypto/sha1"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cenkalti/rain/v2/torrent"
	"github.com/zeebo/bencode"
)

func TestRecoverLegacyCopiesAndVerifiesPieces(t *testing.T) {
	const id = "legacy"
	const pieceSize = 16 << 10
	first := bytes.Repeat([]byte("a"), pieceSize)
	second := bytes.Repeat([]byte("b"), pieceSize)
	h1, h2 := sha1.Sum(first), sha1.Sum(second)
	info, err := bencode.EncodeBytes(map[string]any{"name": "payload.bin", "length": int64(pieceSize * 2), "piece length": pieceSize, "pieces": append(h1[:], h2[:]...)})
	if err != nil {
		t.Fatal(err)
	}
	meta, err := bencode.EncodeBytes(struct {
		Info bencode.RawMessage `bencode:"info"`
	}{Info: info})
	if err != nil {
		t.Fatal(err)
	}
	state, oldParent, newParent := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(state, "torrent"), 0700); err != nil {
		t.Fatal(err)
	}
	c := torrent.DefaultConfig
	c.Database = databasePath(state, id)
	c.DataDir = oldParent
	c.DataDirIncludesTorrentID = true
	c.PortBegin, c.PortEnd = 0, 1
	c.DHTEnabled, c.RPCEnabled, c.ResumeOnStartup = false, false, false
	c.MaxOpenFiles = 0
	s, err := torrent.NewSession(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTorrent(bytes.NewReader(meta), &torrent.AddTorrentOptions{ID: id, Stopped: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	oldRoot := filepath.Join(oldParent, id)
	if err := os.Mkdir(oldRoot, 0700); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(oldRoot, "payload.bin")
	// The old resume DB can claim nothing about the bytes on disk. One piece
	// is valid and the other is corrupt; verification must count only one.
	if err := os.WriteFile(legacy, append(append([]byte{}, first...), bytes.Repeat([]byte("x"), pieceSize)...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := RecoverLegacyCopy(context.Background(), state, id, oldRoot, newParent); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(recoveryPath(state, id)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	progress := make(chan int64, 4)
	runErr := make(chan error, 1)
	go func() {
		_, err := Run(ctx, Config{ID: id, Source: filepath.Join(state, "ignored.torrent"), Dir: newParent, StateDir: state, DisableDHT: true, OnProgress: func(done, total int64) {
			if total == pieceSize*2 && done > 0 {
				select {
				case progress <- done:
				default:
				}
			}
		}})
		runErr <- err
	}()
	select {
	case done := <-progress:
		if done != pieceSize {
			t.Fatalf("verified bytes = %d, want %d", done, pieceSize)
		}
	case err := <-runErr:
		t.Fatalf("recovered run stopped: %v", err)
	case <-ctx.Done():
		t.Fatal("recovered torrent did not verify and resume")
	}
	cancel()
	original, err := os.ReadFile(legacy)
	if err != nil || !bytes.Equal(original[pieceSize:], bytes.Repeat([]byte("x"), pieceSize)) {
		t.Fatal("original partial data changed")
	}
	if _, err := os.Stat(recoveryPath(state, id)); !os.IsNotExist(err) {
		t.Fatalf("verification marker remains: %v", err)
	}
}

func TestRecoverLegacyRejectsSymlinksAndKeepsOriginal(t *testing.T) {
	state, oldParent, newParent := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(state, "torrent"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(databasePath(state, "legacy"), []byte("db"), 0600); err != nil {
		t.Fatal(err)
	}
	oldRoot := filepath.Join(oldParent, "legacy")
	if err := os.Mkdir(oldRoot, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(oldRoot, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, _, err := RecoverLegacyCopy(context.Background(), state, "legacy", oldRoot, newParent); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlink recovery = %v", err)
	}
	if _, err := os.Stat(filepath.Join(newParent, "legacy")); !os.IsNotExist(err) {
		t.Fatalf("destination left behind: %v", err)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "keep" {
		t.Fatal("outside file changed")
	}
}

func TestRecoveryCleanupLeavesReplacedAndUnknownEntries(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "copy")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	created := &recoveryCreated{}
	if err := created.record(root); err != nil {
		t.Fatal(err)
	}
	known := filepath.Join(root, "known")
	if err := os.WriteFile(known, []byte("ours"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := created.record(known); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(known, filepath.Join(parent, "moved-original")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(known, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	unknown := filepath.Join(root, "unknown")
	if err := os.WriteFile(unknown, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	created.remove()
	for _, path := range []string{known, unknown} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("cleanup deleted %s: %v", path, err)
		}
	}
	if err := os.Rename(root, filepath.Join(parent, "moved-copy")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(root, "foreign")
	if err := os.WriteFile(foreign, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	created.remove()
	if data, err := os.ReadFile(foreign); err != nil || string(data) != "keep" {
		t.Fatal("cleanup touched replaced root")
	}
}
