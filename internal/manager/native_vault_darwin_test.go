//go:build darwin

package manager

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/GetDexo/dexo/internal/ftp"
	"github.com/GetDexo/dexo/internal/secretref"
)

// This opt-in test creates a disposable keychain under t.TempDir. The adapter
// explicitly scopes every Security.framework operation to that keychain and
// forbids authentication UI. It never changes a user's keychain preferences.
func TestMacCredentialJobsDisposableKeychainRestart(t *testing.T) {
	if os.Getenv("DEXO_TEST_DISPOSABLE_MAC_KEYCHAIN") != "1" {
		t.Skip("set DEXO_TEST_DISPOSABLE_MAC_KEYCHAIN=1 for an isolated macOS Keychain test")
	}
	const secret = "private-disposable-keychain-password"
	dir := t.TempDir()
	keychainPath := filepath.Join(dir, "dexo-test.keychain-db")
	randomPassword := make([]byte, 32)
	if _, err := rand.Read(randomPassword); err != nil {
		t.Fatal(err)
	}
	keychainPassword := make([]byte, base64.RawURLEncoding.EncodedLen(len(randomPassword)))
	base64.RawURLEncoding.Encode(keychainPassword, randomPassword)
	clear(randomPassword)
	store, err := secretref.CreateMacKeychainStore(keychainPath, keychainPassword)
	if err != nil {
		if strings.Contains(err.Error(), "OSStatus -50") {
			t.Skipf("host rejected private SecKeychainCreate with OSStatus -50; no user keychain was touched: %v", err)
		}
		t.Fatal(err)
	}
	encoded, err := EncodeBasicCredential("alice", secret)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put(context.Background(), encoded)
	clear(encoded)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := secretref.SetMacKeychainLocked(keychainPath, false, keychainPassword); err == nil {
			if err := store.Delete(context.Background(), ref); err != nil && !errors.Is(err, secretref.ErrNotFound) {
				t.Errorf("delete temporary credential: %v", err)
			}
		}
		clear(keychainPassword)
	})

	state := filepath.Join(dir, "state")
	output := filepath.Join(dir, "output.bin")
	initial, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	initial.secrets = store
	job, err := initial.addFTPWithAuthAt("ftpes://example.com/file.bin", output, "", nil, string(ref))
	if err != nil {
		t.Fatal(err)
	}
	if err := secretref.SetMacKeychainLocked(keychainPath, true, nil); err != nil {
		t.Fatal(err)
	}
	lockedStore, err := secretref.OpenMacKeychainStore(keychainPath)
	if err != nil {
		t.Fatal(err)
	}
	locked, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	locked.secrets = lockedStore
	var attempted atomic.Bool
	locked.ftpRun = func(context.Context, ftp.Config) error { attempted.Store(true); return nil }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { locked.Run(ctx); close(done) }()
	waitForState(t, locked, job.ID, Failed)
	failed, err := locked.Get(job.ID)
	if err != nil || failed.Error != "credential unavailable in native vault" || attempted.Load() {
		t.Fatalf("locked job = %+v, FTP attempted = %t, error = %v", failed, attempted.Load(), err)
	}
	cancel()
	<-done
	if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("output published while keychain locked: %v", err)
	}
	if err := secretref.SetMacKeychainLocked(keychainPath, false, keychainPassword); err != nil {
		t.Fatal(err)
	}
	recoveredStore, err := secretref.OpenMacKeychainStore(keychainPath)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	recovered.secrets = recoveredStore
	recovered.ftpRun = func(_ context.Context, cfg ftp.Config) error {
		if cfg.Username != "alice" || cfg.Password != secret || cfg.URL != job.URL {
			return errors.New("recovered FTPES credential mismatch")
		}
		return os.WriteFile(cfg.Output, []byte("recovered"), 0600)
	}
	if current, err := recovered.Get(job.ID); err != nil || current.State != Failed {
		t.Fatalf("failed state did not persist: %+v, %v", current, err)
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
	if err != nil || !bytes.Contains(stored, []byte(ref)) || bytes.Contains(stored, []byte(secret)) {
		t.Fatalf("queue lost reference or exposed credential: %v", err)
	}
	visible, _ := json.Marshal(failed)
	if bytes.Contains(visible, []byte(ref)) || bytes.Contains(visible, []byte(secret)) {
		t.Fatal("job API exposed native vault data")
	}
}
