//go:build linux

package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/GetDexo/dexo/internal/ftp"
	"github.com/GetDexo/dexo/internal/secretref"
)

// Run only inside a disposable, unlocked Secret Service session. CI starts
// such a session with dbus-run-session and gnome-keyring-daemon.
func TestLinuxCredentialJobsNativeVaultRestart(t *testing.T) {
	if os.Getenv("DEXO_TEST_NATIVE_VAULT") != "1" {
		t.Skip("set DEXO_TEST_NATIVE_VAULT=1 inside an isolated unlocked Secret Service session")
	}
	const password = "private-native-vault-password"
	busAddress := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	store := secretref.NativeStore()
	encoded, err := EncodeBasicCredential("alice", password)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put(context.Background(), encoded)
	clear(encoded)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Setenv("DBUS_SESSION_BUS_ADDRESS", busAddress)
		if err := store.Delete(context.Background(), ref); err != nil && !errors.Is(err, secretref.ErrNotFound) {
			t.Errorf("remove isolated Secret Service item: %v", err)
		}
	})

	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	output := filepath.Join(dir, "file.bin")
	initial, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	job, err := initial.addFTPWithAuthAt("ftpes://example.com/file.bin", output, "", nil, string(ref))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/dexo-native-vault-test-bus"); err != nil {
		t.Fatal(err)
	}
	locked, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	var attempted atomic.Bool
	locked.ftpRun = func(context.Context, ftp.Config) error { attempted.Store(true); return nil }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { locked.Run(ctx); close(done) }()
	waitForState(t, locked, job.ID, Failed)
	failed, err := locked.Get(job.ID)
	if err != nil || failed.Error != "credential unavailable in native vault" || attempted.Load() {
		t.Fatalf("native vault failure state = %s, job error = %q, FTP attempted = %t, get error = %v", failed.State, failed.Error, attempted.Load(), err)
	}
	cancel()
	<-done
	if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("output published without native vault: %v", err)
	}
	if err := os.Setenv("DBUS_SESSION_BUS_ADDRESS", busAddress); err != nil {
		t.Fatal(err)
	}

	recovered, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	recovered.ftpRun = func(_ context.Context, cfg ftp.Config) error {
		if cfg.URL != job.URL || cfg.Username != "alice" || cfg.Password != password {
			return errors.New("native vault credential was not resolved")
		}
		return os.WriteFile(cfg.Output, []byte("recovered"), 0600)
	}
	if current, err := recovered.Get(job.ID); err != nil || current.State != Failed {
		t.Fatalf("state after native vault restart = %s, get error = %v", current.State, err)
	}
	if _, err := recovered.Action(job.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan struct{})
	go func() { recovered.Run(ctx2); close(done2) }()
	waitForState(t, recovered, job.ID, Completed)
	cancel2()
	<-done2
	data, err := os.ReadFile(output)
	if err != nil || string(data) != "recovered" {
		t.Fatalf("recovered output %q: %v", data, err)
	}
	stored, err := os.ReadFile(filepath.Join(state, "jobs.json"))
	if err != nil || !bytes.Contains(stored, []byte(ref)) || bytes.Contains(stored, []byte(password)) {
		t.Fatalf("queue lost reference or exposed password: %v", err)
	}
	visible, _ := json.Marshal(failed)
	if bytes.Contains(visible, []byte(ref)) || bytes.Contains(visible, []byte(password)) {
		t.Fatal("job API exposed native vault data")
	}

	// Reopen a separate HTTPS Basic queue against the same native vault item.
	// The manager must resolve it at execution time rather than persisting it.
	basicState := filepath.Join(dir, "basic-state")
	basicOutput := filepath.Join(dir, "basic.bin")
	basicInitial, err := Open(basicState)
	if err != nil {
		t.Fatal(err)
	}
	basicJob, err := basicInitial.addFileWithAuthAt("https://example.com/file.bin", basicOutput, 1, "", 0, "", "", nil, nil, string(ref))
	if err != nil {
		t.Fatal(err)
	}
	basicRecovered, err := Open(basicState)
	if err != nil {
		t.Fatal(err)
	}
	basicRecovered.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		username, gotPassword, ok := r.BasicAuth()
		if !ok || username != "alice" || gotPassword != password {
			return nil, errors.New("native vault HTTP Basic credential was not resolved")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader([]byte("basic-recovered")))}, nil
	})}
	ctx3, cancel3 := context.WithCancel(context.Background())
	done3 := make(chan struct{})
	go func() { basicRecovered.Run(ctx3); close(done3) }()
	waitForState(t, basicRecovered, basicJob.ID, Completed)
	cancel3()
	<-done3
	basicData, err := os.ReadFile(basicOutput)
	if err != nil || string(basicData) != "basic-recovered" {
		t.Fatalf("native vault HTTP Basic output %q: %v", basicData, err)
	}
	basicStored, err := os.ReadFile(filepath.Join(basicState, "jobs.json"))
	if err != nil || !bytes.Contains(basicStored, []byte(ref)) || bytes.Contains(basicStored, []byte(password)) {
		t.Fatalf("HTTP Basic queue lost reference or exposed password: %v", err)
	}
}
