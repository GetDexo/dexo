package torrentadapter

import (
	"context"
	"os"
	"path/filepath"
	"testing"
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
	for _, p := range []string{SnapshotPath(state, "job1"), databasePath(state, "job1"), filepath.Join(out, "job1")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("left %s: %v", p, err)
		}
	}
	for _, p := range []string{SnapshotPath(state, "job2"), filepath.Join(out, "job2")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("removed %s: %v", p, err)
		}
	}
}
