//go:build windows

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

	"github.com/GetDexo/dexo/internal/secretref"
)

// This integration test touches only a randomly named credential created by
// this test. CI opts in on its disposable hosted Windows runner.
func TestWindowsCredentialJobNativeVaultRestart(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("DEXO_TEST_NATIVE_VAULT") != "1" {
		t.Skip("requires DEXO_TEST_NATIVE_VAULT=1 on a hosted Windows CI runner")
	}
	const password = "dexo-windows-native-vault-test-password"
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
		if err := store.Delete(context.Background(), ref); err != nil && !errors.Is(err, secretref.ErrNotFound) {
			t.Errorf("remove test Credential Manager item: %v", err)
		}
	})

	state := filepath.Join(t.TempDir(), "state")
	output := filepath.Join(t.TempDir(), "download.bin")
	initial, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	job, err := initial.addFileWithAuthAt("https://example.com/file.bin", output, 1, "", 0, "", "", nil, nil, string(ref))
	if err != nil {
		t.Fatal(err)
	}
	assertWindowsCredentialJobSecrecy(t, state, job, ref, password)

	// Deny reads for this test reference only. This models an unavailable vault
	// without locking, modifying, or clearing the runner's actual vault.
	outage := &windowsTestVaultOutage{store: store}
	outage.unavailable.Store(true)
	locked, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	locked.secrets = secretref.NewStore(outage)
	var requests atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		username, gotPassword, ok := r.BasicAuth()
		if !ok || username != "alice" || gotPassword != password {
			return nil, errors.New("Windows Credential Manager credential was not resolved")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader([]byte("recovered")))}, nil
	})}
	locked.client = client
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { locked.Run(ctx); close(done) }()
	waitForState(t, locked, job.ID, Failed)
	cancel()
	<-done
	failed, err := locked.Get(job.ID)
	if err != nil || failed.Error != "credential unavailable in native vault" || requests.Load() != 0 {
		t.Fatalf("outage state = %s, job error = %q, requests = %d, get error = %v", failed.State, failed.Error, requests.Load(), err)
	}
	if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outage published output: %v", err)
	}
	assertWindowsCredentialJobSecrecy(t, state, failed, ref, password)

	// Reopen with the real native store, so recovery reads the credential from
	// Windows Credential Manager rather than from the outage wrapper.
	recovered, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	recovered.client = client
	if current, err := recovered.Get(job.ID); err != nil || current.State != Failed {
		t.Fatalf("failed state after restart = %s, get error = %v", current.State, err)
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
	if err != nil || string(data) != "recovered" || requests.Load() == 0 {
		t.Fatalf("recovered output = %q, requests = %d, error = %v", data, requests.Load(), err)
	}
	completed, err := recovered.Get(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertWindowsCredentialJobSecrecy(t, state, completed, ref, password)
}

type windowsTestVaultOutage struct {
	store       *secretref.Store
	unavailable atomic.Bool
}

func (v *windowsTestVaultOutage) Put(ctx context.Context, _ secretref.Ref, _ []byte) error {
	return secretref.ErrUnavailable
}

func (v *windowsTestVaultOutage) Get(ctx context.Context, ref secretref.Ref) ([]byte, error) {
	if v.unavailable.Load() {
		return nil, secretref.ErrUnavailable
	}
	return v.store.Get(ctx, ref)
}

func (v *windowsTestVaultOutage) Delete(ctx context.Context, ref secretref.Ref) error {
	return v.store.Delete(ctx, ref)
}

func assertWindowsCredentialJobSecrecy(t *testing.T, state string, job Job, ref secretref.Ref, password string) {
	t.Helper()
	stored, err := os.ReadFile(filepath.Join(state, "jobs.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(stored, []byte(ref)) || bytes.Contains(stored, []byte(password)) {
		t.Fatal("persisted job lost its secret reference or exposed the password")
	}
	visible, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(visible, []byte(ref)) || bytes.Contains(visible, []byte(password)) {
		t.Fatal("job API exposed the secret reference or password")
	}
}
