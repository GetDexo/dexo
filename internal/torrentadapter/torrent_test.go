package torrentadapter

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cenkalti/rain/v2/torrent"
)

func TestValidateMagnet(t *testing.T) {
	good := []string{
		"magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567",
		"magnet:?xt=urn:btih:ABCDEFGHIJKLMNOPQRSTUVWXYZ234567",
	}
	for _, s := range good {
		if err := ValidateMagnet(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	bad := []string{"magnet:?xt=urn:btmh:123", "magnet:?xt=urn:btih:xyz", "https://example.com/file.torrent", "magnet:?dn=nohash"}
	for _, s := range bad {
		if err := ValidateMagnet(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestResumeRejectsChangedMagnetInfoHash(t *testing.T) {
	meta, _, _ := localSelectionSeeder(t)
	state, output := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(state, "torrent"), 0700); err != nil {
		t.Fatal(err)
	}
	c := torrent.DefaultConfig
	c.Database = databasePath(state, "mismatch")
	c.DataDir = output
	c.PortBegin, c.PortEnd = 0, 1
	c.DHTEnabled, c.RPCEnabled, c.ResumeOnStartup = false, false, false
	c.MaxOpenFiles = 0
	s, err := torrent.NewSession(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTorrent(bytes.NewReader(meta), &torrent.AddTorrentOptions{ID: "mismatch", Stopped: true}); err != nil {
		_ = s.Close()
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// A resumed Rain session has both its private output root and ownership
	// markers before the source hash is compared.
	root := filepath.Join(output, "mismatch")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := createOwnership(state, root, "mismatch"); err != nil {
		t.Fatal(err)
	}

	_, err = Run(context.Background(), Config{
		ID: "mismatch", Source: "magnet:?xt=urn:btih:" + strings.Repeat("0", 40),
		Dir: output, StateDir: state, DisableDHT: true,
	})
	if err == nil || !strings.Contains(err.Error(), "does not match magnet info hash") {
		t.Fatalf("resume with changed magnet hash = %v", err)
	}
}

func TestLegacyUnmarkedTorrentResumeFailsClosed(t *testing.T) {
	state, output := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(state, "torrent"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(databasePath(state, "legacy"), []byte("old Rain session"), 0600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(output, "legacy")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(foreign, []byte("user data"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := Run(context.Background(), Config{ID: "legacy", Source: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567", Dir: output, StateDir: state})
	if err == nil || !strings.Contains(err.Error(), "ownership cannot be verified") {
		t.Fatalf("unmarked legacy resume = %v", err)
	}
	if data, err := os.ReadFile(foreign); err != nil || string(data) != "user data" {
		t.Fatalf("unmarked legacy resume changed output: %q, %v", data, err)
	}
	if _, err := os.Stat(databasePath(state, "legacy")); err != nil {
		t.Fatalf("unmarked legacy resume changed Rain database: %v", err)
	}
}

func TestRunCanceledBeforeStartingSession(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	state := t.TempDir()
	_, err := Run(ctx, Config{ID: "a", Source: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567", Dir: t.TempDir(), StateDir: state})
	if err != context.Canceled {
		t.Fatalf("error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(state, "torrent")); !os.IsNotExist(err) {
		t.Fatalf("session started despite cancellation: %v", err)
	}
}

func TestUnselectedTorrentRejectsPreexistingOutput(t *testing.T) {
	state, output := t.TempDir(), t.TempDir()
	foreign := filepath.Join(output, "job1")
	if err := os.Mkdir(foreign, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(foreign, "keep.txt")
	if err := os.WriteFile(marker, []byte("user data"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := Run(context.Background(), Config{ID: "job1", Source: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567", Dir: output, StateDir: state})
	if err == nil {
		t.Fatal("unselected torrent accepted a preexisting output directory")
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "user data" {
		t.Fatalf("preexisting output changed: %q, %v", data, err)
	}
}

func TestCleanupIsJobScoped(t *testing.T) {
	state, out := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(state, "torrent"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(out, "job1"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(out, "job2"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{SnapshotPath(state, "job1"), databasePath(state, "job1"), SnapshotPath(state, "job2")} {
		if err := os.WriteFile(p, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	Cleanup(state, "job1", out)
	for _, p := range []string{SnapshotPath(state, "job1"), databasePath(state, "job1")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("left %s: %v", p, err)
		}
	}
	for _, p := range []string{SnapshotPath(state, "job2"), filepath.Join(out, "job1"), filepath.Join(out, "job2")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("removed %s: %v", p, err)
		}
	}
}

func TestCleanupPreservesReplacedOutputDespiteDatabase(t *testing.T) {
	state, output := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(state, "torrent"), 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(output, "job1")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := createOwnership(state, root, "job1"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(databasePath(state, "job1"), []byte("Rain started"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(root, root+"-moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(marker, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	Cleanup(state, "job1", output)
	if data, err := os.ReadFile(marker); err != nil || string(data) != "foreign" {
		t.Fatalf("cleanup removed replaced output: %q, %v", data, err)
	}
	if _, err := os.Stat(databasePath(state, "job1")); !os.IsNotExist(err) {
		t.Fatalf("cleanup kept Rain database: %v", err)
	}
}

func TestCleanupPreservesOutputWithSymlinkedOwnerMarker(t *testing.T) {
	state, output := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(state, "torrent"), 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(output, "job1")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := createOwnership(state, root, "job1"); err != nil {
		t.Fatal(err)
	}
	marker := ownerOutputPath(root, "job1")
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(ownerStatePath(state, "job1"), marker); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	file := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(file, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	Cleanup(state, "job1", output)
	if data, err := os.ReadFile(file); err != nil || string(data) != "foreign" {
		t.Fatalf("cleanup followed symlinked marker: %q, %v", data, err)
	}
}

func TestUnselectedResumeRejectsSymlinkedOutput(t *testing.T) {
	state, output, foreign := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(state, "torrent"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(databasePath(state, "job1"), []byte("Rain started"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreign, filepath.Join(output, "job1")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	_, err := Run(context.Background(), Config{ID: "job1", Source: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567", Dir: output, StateDir: state})
	if err == nil || !strings.Contains(err.Error(), "private real output directory") {
		t.Fatalf("unselected resume with linked output = %v", err)
	}
}

func TestReleaseHistoryOwnershipKeepsOutput(t *testing.T) {
	state, output := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(state, "torrent"), 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(output, "job1")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := createOwnership(state, root, "job1"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "partial.bin")
	if err := os.WriteFile(file, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	ReleaseHistoryOwnership(state, "job1", output)
	if data, err := os.ReadFile(file); err != nil || string(data) != "partial" {
		t.Fatalf("history deletion removed output: %q, %v", data, err)
	}
	for _, marker := range []string{ownerStatePath(state, "job1"), ownerOutputPath(root, "job1")} {
		if _, err := os.Lstat(marker); !os.IsNotExist(err) {
			t.Fatalf("history deletion kept ownership marker %s: %v", marker, err)
		}
	}
}
