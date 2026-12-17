package torrentadapter

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cenkalti/rain/v2/torrent"
	"github.com/zeebo/bencode"
)

func localSelectionSeeder(t *testing.T) (meta []byte, middle []byte, uploaded func() int64) {
	return localSelectionSeederWithPadding(t, false)
}

func localSelectionSeederWithPadding(t *testing.T, padded bool) (meta []byte, middle []byte, uploaded func() int64) {
	t.Helper()
	const pieceLength = 16 << 10
	a := bytes.Repeat([]byte("a"), 40<<10)
	middle = bytes.Repeat([]byte("b"), 32<<10)
	c := bytes.Repeat([]byte("c"), 40<<10)
	var pad []byte
	if padded {
		a = a[:24<<10]
		pad = make([]byte, 8<<10)
	}
	payload := append(append(append(append([]byte{}, a...), pad...), middle...), c...)
	var hashes []byte
	for off := 0; off < len(payload); off += pieceLength {
		end := off + pieceLength
		if end > len(payload) {
			end = len(payload)
		}
		hash := sha1.Sum(payload[off:end])
		hashes = append(hashes, hash[:]...)
	}
	type fixtureFile struct {
		Length int64    `bencode:"length"`
		Path   []string `bencode:"path"`
		Attr   string   `bencode:"attr,omitempty"`
	}
	files := []fixtureFile{{int64(len(a)), []string{"first.bin"}, ""}, {int64(len(middle)), []string{"middle.bin"}, ""}, {int64(len(c)), []string{"last.bin"}, ""}}
	if padded {
		files = append(files[:1], append([]fixtureFile{{int64(len(pad)), []string{".pad", "0"}, "p"}}, files[1:]...)...)
	}
	info, err := bencode.EncodeBytes(map[string]any{
		"name": "bundle", "piece length": pieceLength, "pieces": hashes,
		"files": files,
	})
	if err != nil {
		t.Fatal(err)
	}
	var peerPort atomic.Int32
	tracker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		port := uint16(peerPort.Load())
		compact := []byte{127, 0, 0, 1, 0, 0}
		binary.BigEndian.PutUint16(compact[4:], port)
		body, _ := bencode.EncodeBytes(map[string]any{"interval": int64(1), "peers": string(compact)})
		_, _ = w.Write(body)
	}))
	meta, err = bencode.EncodeBytes(struct {
		Announce string             `bencode:"announce"`
		Info     bencode.RawMessage `bencode:"info"`
	}{tracker.URL, info})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	cfg := torrent.DefaultConfig
	cfg.Database = filepath.Join(root, "seed.db")
	cfg.DataDir = root
	cfg.Host = "127.0.0.1"
	cfg.PortBegin, cfg.PortEnd = 0, 1
	cfg.DHTEnabled, cfg.PEXEnabled, cfg.RPCEnabled = false, false, false
	cfg.MaxOpenFiles = 0
	s, err := torrent.NewSession(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close(); tracker.Close() })
	seed, err := s.AddTorrent(bytes.NewReader(meta), &torrent.AddTorrentOptions{ID: "seed", Stopped: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []struct {
		name string
		data []byte
	}{{"first.bin", a}, {"middle.bin", middle}, {"last.bin", c}} {
		path := filepath.Join(root, "seed", "bundle", file.name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, file.data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := seed.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-seed.NotifyComplete():
	case err := <-seed.NotifyStop():
		t.Fatalf("seeder stopped: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("seeder failed to verify")
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		port := seed.Stats().Port
		if port > 0 {
			if conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)), 100*time.Millisecond); err == nil {
				_ = conn.Close()
				peerPort.Store(int32(port))
				return meta, middle, func() int64 { return seed.Stats().Bytes.Uploaded }
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("seeder has no peer port")
	return nil, nil, nil
}

func selectionConfig(t *testing.T, meta []byte) Config {
	t.Helper()
	state, output := t.TempDir(), t.TempDir()
	id := "selection-test"
	if err := os.MkdirAll(filepath.Join(state, "torrent"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SnapshotPath(state, id), meta, 0600); err != nil {
		t.Fatal(err)
	}
	return Config{ID: id, Source: filepath.Join(t.TempDir(), "original.torrent"), Dir: output, StateDir: state, DisableDHT: true, SelectedFiles: []string{"bundle/middle.bin"}}
}

func TestPreviewMagnetDownloadsOnlyMetadata(t *testing.T) {
	meta, _, uploaded := localSelectionSeeder(t)
	local, err := PreviewBytes(meta)
	if err != nil {
		t.Fatal(err)
	}
	// The local fixture advertises its peer through its HTTP tracker.
	var envelope struct {
		Announce string `bencode:"announce"`
	}
	if err := bencode.DecodeBytes(meta, &envelope); err != nil {
		t.Fatal(err)
	}
	magnet := "magnet:?xt=urn:btih:" + hex.EncodeToString(mustHash(t, local.InfoHash)) + "&tr=" + url.QueryEscape(envelope.Announce)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	before := uploaded()
	preview, discovered, err := PreviewMagnet(ctx, magnet)
	if err != nil {
		t.Fatal(err)
	}
	if preview.InfoHash != local.InfoHash || len(preview.Files) != 3 {
		t.Fatalf("preview = %+v", preview)
	}
	if len(discovered) == 0 || len(discovered) > MaxTorrentFile {
		t.Fatalf("metadata length = %d", len(discovered))
	}
	if after := uploaded(); after != before {
		t.Fatalf("preview downloaded payload: uploaded %d → %d", before, after)
	}
}

func TestPreviewMagnetHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err := PreviewMagnet(ctx, "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("preview cancellation: %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("preview cleanup took too long: %s", time.Since(start))
	}
}

func mustHash(t *testing.T, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func TestSelectiveLocalTorrentExactBytes(t *testing.T) {
	meta, want, uploaded := localSelectionSeeder(t)
	cfg := selectionConfig(t, meta)
	var sawTotal bool
	cfg.OnProgress = func(done, total int64) {
		if total != int64(len(want)) || done < 0 || done > total {
			t.Errorf("selected-byte progress = %d/%d, want total %d", done, total, len(want))
		}
		sawTotal = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	files, err := Run(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || filepath.Base(files[0]) != "middle.bin" {
		t.Fatalf("selected files: %v", files)
	}
	if !sawTotal {
		t.Fatal("selected-byte progress was never reported")
	}
	got, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("selected file bytes differ")
	}
	for _, name := range []string{"first.bin", "last.bin"} {
		if _, err := os.Stat(filepath.Join(cfg.Dir, cfg.ID, "bundle", name)); !os.IsNotExist(err) {
			t.Fatalf("unselected %s is visible: %v", name, err)
		}
	}
	if _, err := os.Stat(scratchPath(cfg.StateDir, cfg.ID)); !os.IsNotExist(err) {
		t.Fatalf("scratch survived completion: %v", err)
	}
	for _, marker := range []string{ownerStatePath(cfg.StateDir, cfg.ID), ownerOutputPath(filepath.Join(cfg.Dir, cfg.ID), cfg.ID)} {
		if _, err := os.Lstat(marker); !os.IsNotExist(err) {
			t.Fatalf("ownership marker survived completion %s: %v", marker, err)
		}
	}
	if sent := uploaded(); sent > 3*(16<<10) {
		t.Fatalf("seeder uploaded %d bytes; selection needs only three pieces", sent)
	}
}

func TestSelectiveTorrentWithPaddingPreviewAndResume(t *testing.T) {
	meta, want, uploaded := localSelectionSeederWithPadding(t, true)
	preview, err := PreviewBytes(meta)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Files) != 3 || preview.Files[1].Path != "bundle/middle.bin" {
		t.Fatalf("padding file leaked into preview: %+v", preview.Files)
	}
	cfg := selectionConfig(t, meta)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	first, cancelFirst := context.WithCancel(ctx)
	cfg.DownloadKBps = 16
	cfg.OnProgress = func(done, total int64) {
		if total != int64(len(want)) || done < 0 || done > total {
			t.Errorf("padding selection progress = %d/%d", done, total)
		}
		if done > 0 && done < total {
			cancelFirst()
		}
	}
	if _, err := Run(first, cfg); !errors.Is(err, context.Canceled) {
		t.Fatalf("first run: %v", err)
	}
	cfg.DownloadKBps = 0
	files, err := Run(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || filepath.Base(files[0]) != "middle.bin" {
		t.Fatalf("selected files: %v", files)
	}
	got, err := os.ReadFile(files[0])
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("resumed selected bytes differ: %v", err)
	}
	for _, name := range []string{"first.bin", "last.bin"} {
		if _, err := os.Stat(filepath.Join(cfg.Dir, cfg.ID, "bundle", name)); !os.IsNotExist(err) {
			t.Fatalf("unselected %s is visible: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(cfg.Dir, cfg.ID, "bundle", ".pad")); !os.IsNotExist(err) {
		t.Fatalf("padding directory is visible: %v", err)
	}
	if sent := uploaded(); sent > 3*(16<<10) {
		t.Fatalf("padding selection fetched unrelated pieces: %d bytes", sent)
	}
}

func TestPreviewLocalIsBoundedAndMatchesSelectionPaths(t *testing.T) {
	meta, middle, _ := localSelectionSeeder(t)
	path := filepath.Join(t.TempDir(), "sample.torrent")
	if err := os.WriteFile(path, meta, 0600); err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewLocal(path)
	if err != nil {
		t.Fatal(err)
	}
	if preview.InfoHash == "" || preview.PieceLength != 16<<10 || len(preview.Files) != 3 ||
		preview.Files[1].Path != "bundle/middle.bin" || preview.Files[1].Length != int64(len(middle)) {
		t.Fatalf("incorrect offline preview: %+v", preview)
	}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"empty", nil}, {"malformed", []byte("not bencode")}, {"oversized", make([]byte, MaxTorrentFile+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := PreviewLocal(path); err == nil {
				t.Fatal("invalid metadata accepted")
			}
		})
	}
}

func TestSelectiveResumeAndCancelCleanup(t *testing.T) {
	meta, want, _ := localSelectionSeeder(t)
	cfg := selectionConfig(t, meta)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	first, cancelFirst := context.WithCancel(ctx)
	cfg.DownloadKBps = 16
	cfg.OnProgress = func(done, total int64) {
		if done > 0 && done < total {
			cancelFirst()
		}
	}
	_, err := Run(first, cfg)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("first run: %v", err)
	}
	if _, err := os.Stat(selectionPath(cfg.StateDir, cfg.ID)); err != nil {
		t.Fatalf("selection state lost: %v", err)
	}
	cfg.DownloadKBps = 0
	cfg.OnProgress = nil
	wrong := cfg
	wrong.SelectedFiles = []string{"bundle/first.bin"}
	if _, err := Run(ctx, wrong); err == nil {
		t.Fatal("changed selection accepted on resume")
	}
	files, err := Run(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(files[0])
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("resumed bytes differ: %v", err)
	}
	Cleanup(cfg.StateDir, cfg.ID, cfg.Dir)
	for _, file := range []string{databasePath(cfg.StateDir, cfg.ID), selectionPath(cfg.StateDir, cfg.ID), scratchPath(cfg.StateDir, cfg.ID)} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("metadata cleanup kept %s: %v", file, err)
		}
	}
	if data, err := os.ReadFile(files[0]); err != nil || !bytes.Equal(data, want) {
		t.Fatalf("metadata cleanup removed completed output: %v", err)
	}
}

func TestSelectiveCancelRemovesPartialState(t *testing.T) {
	meta, _, _ := localSelectionSeeder(t)
	cfg := selectionConfig(t, meta)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cfg.DownloadKBps = 16
	cfg.OnProgress = func(done, total int64) {
		if done > 0 && done < total {
			cancel()
		}
	}
	if _, err := Run(ctx, cfg); !errors.Is(err, context.Canceled) {
		t.Fatalf("partial run: %v", err)
	}
	if _, err := os.Stat(scratchPath(cfg.StateDir, cfg.ID)); err != nil {
		t.Fatalf("partial scratch missing: %v", err)
	}
	Cleanup(cfg.StateDir, cfg.ID, cfg.Dir)
	for _, file := range []string{databasePath(cfg.StateDir, cfg.ID), selectionPath(cfg.StateDir, cfg.ID), scratchPath(cfg.StateDir, cfg.ID), filepath.Join(cfg.Dir, cfg.ID)} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("cancel cleanup kept %s: %v", file, err)
		}
	}
}

func TestSelectiveRejectsPreexistingSymlinkOutput(t *testing.T) {
	for _, padded := range []bool{false, true} {
		name := "ordinary"
		if padded {
			name = "with padding"
		}
		t.Run(name, func(t *testing.T) {
			meta, _, _ := localSelectionSeederWithPadding(t, padded)
			cfg := selectionConfig(t, meta)
			outside := t.TempDir()
			if err := os.MkdirAll(filepath.Join(cfg.Dir, cfg.ID), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(cfg.Dir, cfg.ID, "bundle")); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if _, err := Run(ctx, cfg); err == nil {
				t.Fatal("selected path through symlink was accepted")
			}
			entries, err := os.ReadDir(outside)
			if err != nil || len(entries) != 0 {
				t.Fatalf("outside destination changed: %v, %v", entries, err)
			}
		})
	}
}
