package manager

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/secretref"
)

type memoryVault struct {
	mu          sync.Mutex
	values      map[secretref.Ref][]byte
	unavailable bool
	failure     error
}

func (v *memoryVault) Put(_ context.Context, ref secretref.Ref, b []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.values[ref] = append([]byte(nil), b...)
	return nil
}
func (v *memoryVault) Get(_ context.Context, ref secretref.Ref) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.unavailable {
		return nil, secretref.ErrUnavailable
	}
	if v.failure != nil {
		return nil, v.failure
	}
	b, ok := v.values[ref]
	if !ok {
		return nil, secretref.ErrNotFound
	}
	return append([]byte(nil), b...), nil
}
func (v *memoryVault) Delete(_ context.Context, ref secretref.Ref) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.values, ref)
	return nil
}

func testCredential(t *testing.T) (*secretref.Store, secretref.Ref) {
	t.Helper()
	store := secretref.NewStore(&memoryVault{values: map[secretref.Ref][]byte{}})
	data, err := EncodeBasicCredential("alice", "private-password")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put(context.Background(), data)
	clear(data)
	if err != nil {
		t.Fatal(err)
	}
	return store, ref
}

func trustedTestClient(servers ...*httptest.Server) *http.Client {
	roots := x509.NewCertPool()
	for _, server := range servers {
		roots.AddCert(server.Certificate())
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}}
}

func TestAuthenticatedFilePersistsReferenceAndResumes(t *testing.T) {
	store, ref := testCredential(t)
	var downloads atomic.Int32
	started := make(chan struct{})
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Basic YWxpY2U6cHJpdmF0ZS1wYXNzd29yZA==" {
			t.Errorf("missing origin auth")
		}
		if r.Header.Get("Range") != "" {
			return &http.Response{StatusCode: 200, Status: "200 OK", Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		if downloads.Add(1) == 1 {
			close(started)
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		return &http.Response{StatusCode: 200, Status: "200 OK", Header: make(http.Header), Body: io.NopCloser(strings.NewReader("downloaded"))}, nil
	})}
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.secrets = store
	m.client = client
	job, err := m.addFileWithAuthAt("https://example.com/file", filepath.Join(dir, "result"), 1, "", 0, "", "", nil, nil, string(ref))
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(filepath.Join(dir, "jobs.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stored), string(ref)) || strings.Contains(string(stored), "private-password") {
		t.Fatal("job persistence must contain only an opaque reference")
	}
	visible, _ := json.Marshal(job)
	if strings.Contains(string(visible), string(ref)) || strings.Contains(string(visible), "private-password") {
		t.Fatal("API job leaks credential reference or secret")
	}
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		m.Run(ctx)
		close(runDone)
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("job did not start")
	}
	if _, err := m.Action(job.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, job.ID, Paused)
	cancel()
	select {
	case <-runDone:
	case <-time.After(3 * time.Second):
		t.Fatal("first scheduler did not stop before reopening the queue")
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	reopened.secrets = store
	reopened.client = client
	if _, err := reopened.Action(job.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	go reopened.Run(ctx2)
	waitForState(t, reopened, job.ID, Completed)
	data, err := os.ReadFile(filepath.Join(dir, "result"))
	if err != nil || string(data) != "downloaded" {
		t.Fatalf("output %q: %v", data, err)
	}
}

func TestAuthenticatedFileLockedVaultAcrossRestartAndRecovery(t *testing.T) {
	vault := &memoryVault{values: map[secretref.Ref][]byte{}}
	store := secretref.NewStore(vault)
	encoded, err := EncodeBasicCredential("alice", "private-password")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put(context.Background(), encoded)
	clear(encoded)
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(t.TempDir(), "state")
	output := filepath.Join(t.TempDir(), "download.bin")
	initial, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	initial.secrets = store
	job, err := initial.addFileWithAuthAt("https://example.com/file", output, 1, "", 0, "", "", nil, nil, string(ref))
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a locked native vault before the service first starts. The
	// persisted job has a reference, but no usable credential in this session.
	vault.mu.Lock()
	vault.unavailable = true
	vault.mu.Unlock()
	locked, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	locked.secrets = store
	var requests atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Basic YWxpY2U6cHJpdmF0ZS1wYXNzd29yZA==" {
			t.Error("recovered request lacked the vault credential")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("recovered"))}, nil
	})}
	locked.client = client
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { locked.Run(ctx); close(done) }()
	waitForState(t, locked, job.ID, Failed)
	failed, err := locked.Get(job.ID)
	if err != nil || failed.Error != "credential unavailable in native vault" || requests.Load() != 0 {
		t.Fatalf("locked job = %+v, requests = %d, error = %v", failed, requests.Load(), err)
	}
	if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("locked job published output: %v", err)
	}
	cancel()
	<-done

	// A second service start sees the same failed job. Unlocking the vault and
	// resuming it must fetch with auth and publish the expected bytes.
	vault.mu.Lock()
	vault.unavailable = false
	vault.mu.Unlock()
	recovered, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	recovered.secrets = store
	recovered.client = client
	if persisted, err := recovered.Get(job.ID); err != nil || persisted.State != Failed {
		t.Fatalf("failed state did not survive restart: %+v, %v", persisted, err)
	}
	if _, err := recovered.Action(job.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	go recovered.Run(ctx2)
	waitForState(t, recovered, job.ID, Completed)
	data, err := os.ReadFile(output)
	if err != nil || string(data) != "recovered" || requests.Load() == 0 {
		t.Fatalf("recovered output = %q, requests = %d, error = %v", data, requests.Load(), err)
	}
	persisted, err := os.ReadFile(filepath.Join(state, "jobs.json"))
	if err != nil || !bytes.Contains(persisted, []byte(ref)) || bytes.Contains(persisted, []byte("private-password")) {
		t.Fatalf("queue exposed or lost credential reference: %v", err)
	}
}

func TestAuthenticatedFileRedirectAndMirrorIsolation(t *testing.T) {
	store, ref := testCredential(t)
	var redirectLeak, mirrorLeak atomic.Bool
	redirect := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			redirectLeak.Store(true)
		}
		w.Write([]byte("redirected"))
	}))
	defer redirect.Close()
	primary := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("primary lacked auth")
		}
		http.Redirect(w, r, redirect.URL+"/file", http.StatusFound)
	}))
	defer primary.Close()
	dir := t.TempDir()
	m, _ := Open(dir)
	m.secrets = store
	m.client = trustedTestClient(primary, redirect)
	job, err := m.addFileWithAuthAt(primary.URL+"/file", filepath.Join(dir, "out"), 1, "", 0, "", "", nil, nil, string(ref))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, job.ID, Completed)
	if redirectLeak.Load() {
		t.Fatal("authorization leaked across origin")
	}

	mirror := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			mirrorLeak.Store(true)
		}
		w.Write([]byte("mirror"))
	}))
	defer mirror.Close()
	failing := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("primary lacked auth")
		}
		http.Error(w, "fail", 500)
	}))
	defer failing.Close()
	m2, _ := Open(t.TempDir())
	m2.secrets = store
	m2.client = trustedTestClient(failing, mirror)
	job2, err := m2.addFileWithAuthAt(failing.URL+"/file", filepath.Join(t.TempDir(), "mirror-out"), 1, "", 0, "", "", nil, []string{mirror.URL + "/file"}, string(ref))
	if err != nil {
		t.Fatal(err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	go m2.Run(ctx2)
	waitForState(t, m2, job2.ID, Completed)
	if mirrorLeak.Load() {
		t.Fatal("authorization leaked to mirror")
	}
}

func TestAuthenticatedFileSameOriginRedirectKeepsAuth(t *testing.T) {
	store, ref := testCredential(t)
	var finalCalls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		if r.Header.Get("Authorization") == "" {
			t.Error("same-origin redirect lost auth")
		}
		finalCalls.Add(1)
		_, _ = w.Write([]byte("okay"))
	}))
	defer server.Close()
	m, _ := Open(t.TempDir())
	m.secrets, m.client = store, server.Client()
	job, err := m.addFileWithAuthAt(server.URL+"/start", filepath.Join(t.TempDir(), "out"), 1, "", 0, "", "", nil, nil, string(ref))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, job.ID, Completed)
	if finalCalls.Load() < 2 {
		t.Fatal("redirected probe and body did not reach final URL")
	}
}

func TestAuthenticatedFileAPIHidesReference(t *testing.T) {
	store, ref := testCredential(t)
	m, _ := Open(t.TempDir())
	m.secrets = store
	input, _ := json.Marshal(map[string]any{"type": "file", "url": "https://example.com/file", "output": filepath.Join(t.TempDir(), "out"), "parts": 1, "secret_ref": string(ref)})
	req := httptest.NewRequest(http.MethodPost, "/v1/jobs", bytes.NewReader(input))
	req.Header.Set("Authorization", "Bearer token")
	res := httptest.NewRecorder()
	Handler(m, "token").ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", res.Code, res.Body.String())
	}
	if strings.Contains(res.Body.String(), string(ref)) || strings.Contains(res.Body.String(), "private-password") {
		t.Fatal("API response leaked credential")
	}
}

func TestAuthenticatedFileUnavailableVaultFailsClosed(t *testing.T) {
	store, ref := testCredential(t)
	dir := t.TempDir()
	m, _ := Open(dir)
	m.secrets = secretref.NewStore(nil)
	if _, err := m.addFileWithAuthAt("https://example.com/file", filepath.Join(dir, "file"), 1, "", 0, "", "", nil, nil, string(ref)); err == nil {
		t.Fatal("accepted unavailable credential")
	}
	m.secrets = store
	job, err := m.addFileWithAuthAt("https://example.com/file", filepath.Join(dir, "file"), 1, "", 0, "", "", nil, nil, string(ref))
	if err != nil {
		t.Fatal(err)
	}
	clientCalls := atomic.Int32{}
	m.client = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { clientCalls.Add(1); return nil, errors.New("unexpected") })}
	m.secrets = secretref.NewStore(&memoryVault{failure: errors.New("locked vault private-password")})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, job.ID, Failed)
	if clientCalls.Load() != 0 {
		t.Fatal("network contacted without vault credential")
	}
	visible, _ := m.Get(job.ID)
	if strings.Contains(visible.Error, "private-password") || strings.Contains(visible.Error, string(ref)) {
		t.Fatal("credential leaked in error")
	}
}
