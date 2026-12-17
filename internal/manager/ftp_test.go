package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/ftp"
	"github.com/GetDexo/dexo/internal/secretref"
)

func TestFTPJobAPIAndCredentialBoundary(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "file.bin")
	if _, err := m.AddFTP("ftp://user:secret@example.com/file.bin", output); err == nil {
		t.Fatal("credential-bearing URL entered persistent queue")
	}
	request := func(rawURL string, parts int) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"type": "ftp", "url": rawURL, "output": output, "parts": parts})
		req := httptest.NewRequest("POST", "/v1/jobs", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret")
		res := httptest.NewRecorder()
		Handler(m, "secret").ServeHTTP(res, req)
		return res
	}
	if res := request("ftp://user:secret@example.com/file.bin", 1); res.Code != http.StatusBadRequest {
		t.Fatalf("credential URL status %d", res.Code)
	}
	if res := request("ftp://example.com/file.bin", 4); res.Code != http.StatusBadRequest {
		t.Fatalf("multi-part FTP status %d", res.Code)
	}
	res := request("ftp://example.com/file.bin", 1)
	if res.Code != http.StatusCreated {
		t.Fatalf("FTP enqueue status %d: %s", res.Code, res.Body)
	}
	var job Job
	if err := json.Unmarshal(res.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.Type != "ftp" || job.State != Queued || job.Parts != 1 {
		t.Fatalf("unexpected FTP job: %+v", job)
	}
	if _, err := m.Action(job.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Action(job.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	partial := partialPath(job)
	if err := os.WriteFile(partial, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partial+".json", []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Action(job.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(partial); !os.IsNotExist(err) {
		t.Fatalf("FTP partial survived cancel: %v", err)
	}
	if _, err := os.Stat(partial + ".json"); !os.IsNotExist(err) {
		t.Fatalf("FTP metadata survived cancel: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "state", "jobs.json"))
	if err != nil || strings.Contains(string(data), "secret") {
		t.Fatalf("persistent queue includes credentials or cannot be read: %v", err)
	}
}

func TestFTPSCredentialReferencePersistsAndFailsClosedWhenVaultUnavailable(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	m, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	store, ref := testCredential(t)
	m.secrets = store
	output := filepath.Join(dir, "file.bin")
	body, _ := json.Marshal(map[string]any{"type": "ftps", "url": "ftps://localhost:1/file.bin", "output": output, "parts": 1, "secret_ref": string(ref)})
	req := httptest.NewRequest("POST", "/v1/jobs", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret")
	res := httptest.NewRecorder()
	Handler(m, "secret").ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("FTPS enqueue: %d %s", res.Code, res.Body)
	}
	if strings.Contains(res.Body.String(), string(ref)) || strings.Contains(res.Body.String(), "private-password") {
		t.Fatal("API response leaked vault data")
	}
	var job Job
	if err := json.Unmarshal(res.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.Type != "ftps" {
		t.Fatalf("job type: %s", job.Type)
	}
	data, err := os.ReadFile(filepath.Join(state, "jobs.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), string(ref)) || strings.Contains(string(data), "private-password") {
		t.Fatal("queue must persist only opaque reference")
	}
	m2, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	m2.secrets = secretref.NewStore(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { m2.Run(ctx); close(done) }()
	deadline := time.After(3 * time.Second)
	for {
		current, _ := m2.Get(job.ID)
		if current.State == Failed {
			if current.Error != "credential unavailable in native vault" {
				t.Fatalf("unexpected failure: %q", current.Error)
			}
			break
		}
		select {
		case <-deadline:
			t.Fatal("vault failure did not fail job")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	<-done
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("output published after vault failure: %v", err)
	}
}

func TestFTPSRejectsUnavailableCredentialAtEnqueue(t *testing.T) {
	store, ref := testCredential(t)
	for _, scheme := range []string{"ftps", "ftpes"} {
		t.Run(scheme, func(t *testing.T) {
			dir := t.TempDir()
			m, err := Open(filepath.Join(dir, "state"))
			if err != nil {
				t.Fatal(err)
			}
			m.secrets = secretref.NewStore(nil)
			output := filepath.Join(dir, "result")
			if _, err := m.addFTPWithAuthAt(scheme+"://example.com/file", output, "", nil, string(ref)); err == nil || strings.Contains(err.Error(), string(ref)) {
				t.Fatalf("accepted or leaked unavailable credential: %v", err)
			}
			if jobs := m.List(true); len(jobs) != 0 {
				t.Fatalf("queued a job with an unavailable credential: %+v", jobs)
			}
			m.secrets = store
			if _, err := m.addFTPWithAuthAt(scheme+"://example.com/file", output, "", nil, string(ref)); err != nil {
				t.Fatalf("recovered vault credential could not be queued: %v", err)
			}
		})
	}
}

func TestFTPSAPIRejectsTypeSchemeMismatchAndPlainFTPReference(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, ref := testCredential(t)
	for _, tc := range []struct{ typ, raw string }{
		{"ftp", "ftp://localhost/file.bin"}, {"ftps", "ftp://localhost/file.bin"}, {"ftp", "ftps://localhost/file.bin"},
		{"ftpes", "ftp://localhost/file.bin"}, {"ftp", "ftpes://localhost/file.bin"}, {"ftps", "ftpes://localhost/file.bin"},
	} {
		body, _ := json.Marshal(map[string]any{"type": tc.typ, "url": tc.raw, "output": filepath.Join(t.TempDir(), "file.bin"), "parts": 1, "secret_ref": string(ref)})
		req := httptest.NewRequest("POST", "/v1/jobs", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret")
		res := httptest.NewRecorder()
		Handler(m, "secret").ServeHTTP(res, req)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("%s %s status %d", tc.typ, tc.raw, res.Code)
		}
	}
}

func TestFTPSWorkerResolvesCredentialOnlyAtRunTime(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	m, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	store, ref := testCredential(t)
	m.secrets = store
	job, err := m.addFTPWithAuthAt("ftpes://localhost/file.bin", filepath.Join(dir, "file.bin"), "", nil, string(ref))
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(filepath.Join(state, "jobs.json"))
	if err != nil || !strings.Contains(string(stored), string(ref)) || strings.Contains(string(stored), "private-password") {
		t.Fatalf("explicit FTPS job persisted secret rather than reference: %v", err)
	}
	m, err = Open(state)
	if err != nil {
		t.Fatal(err)
	}
	m.secrets = store
	configs := make(chan ftp.Config, 1)
	m.ftpRun = func(_ context.Context, cfg ftp.Config) error { configs <- cfg; return nil }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	select {
	case cfg := <-configs:
		if cfg.URL != job.URL || cfg.Username != "alice" || cfg.Password != "private-password" {
			t.Fatal("worker did not resolve vault credential")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("FTPS worker did not start")
	}
	cancel()
	<-done
}

func TestFTPSLockedVaultAcrossRestartAndRecovery(t *testing.T) {
	for _, scheme := range []string{"ftps", "ftpes"} {
		t.Run(scheme, func(t *testing.T) {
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
			dir := t.TempDir()
			state := filepath.Join(dir, "state")
			output := filepath.Join(dir, "file.bin")
			initial, err := Open(state)
			if err != nil {
				t.Fatal(err)
			}
			initial.secrets = store
			job, err := initial.addFTPWithAuthAt(scheme+"://example.com/file.bin", output, "", nil, string(ref))
			if err != nil {
				t.Fatal(err)
			}

			vault.mu.Lock()
			vault.unavailable = true
			vault.mu.Unlock()
			locked, err := Open(state)
			if err != nil {
				t.Fatal(err)
			}
			locked.secrets = store
			var attempted atomic.Bool
			locked.ftpRun = func(context.Context, ftp.Config) error { attempted.Store(true); return nil }
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { locked.Run(ctx); close(done) }()
			waitForState(t, locked, job.ID, Failed)
			failed, err := locked.Get(job.ID)
			if err != nil || failed.Error != "credential unavailable in native vault" || attempted.Load() {
				t.Fatalf("locked state = %s, job error = %q, FTP attempted = %t, get error = %v", failed.State, failed.Error, attempted.Load(), err)
			}
			if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Fatalf("locked job published output: %v", err)
			}
			cancel()
			<-done

			vault.mu.Lock()
			vault.unavailable = false
			vault.mu.Unlock()
			recovered, err := Open(state)
			if err != nil {
				t.Fatal(err)
			}
			recovered.secrets = store
			if persisted, err := recovered.Get(job.ID); err != nil || persisted.State != Failed {
				t.Fatalf("FTPS state after restart = %s, get error = %v", persisted.State, err)
			}
			recovered.ftpRun = func(_ context.Context, cfg ftp.Config) error {
				if cfg.URL != job.URL || cfg.Username != "alice" || cfg.Password != "private-password" {
					return errors.New("resolved FTP credential did not match vault item")
				}
				return os.WriteFile(cfg.Output, []byte("recovered"), 0600)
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
			if err != nil || !bytes.Contains(stored, []byte(ref)) || bytes.Contains(stored, []byte("private-password")) {
				t.Fatalf("persisted queue lost reference or exposed password: %v", err)
			}
			visible, _ := json.Marshal(failed)
			if bytes.Contains(visible, []byte(ref)) || bytes.Contains(visible, []byte("private-password")) {
				t.Fatal("failed job API representation exposed vault data")
			}
		})
	}
}

func TestFTPESAPIQueuesVaultReferenceWithoutExposure(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	store, ref := testCredential(t)
	m.secrets = store
	body, _ := json.Marshal(map[string]any{"type": "ftpes", "url": "ftpes://example.com/file.bin", "output": filepath.Join(dir, "file.bin"), "parts": 1, "secret_ref": string(ref)})
	req := httptest.NewRequest("POST", "/v1/jobs", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret")
	res := httptest.NewRecorder()
	Handler(m, "secret").ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("enqueue: %d %s", res.Code, res.Body)
	}
	if strings.Contains(res.Body.String(), string(ref)) {
		t.Fatal("API exposed vault reference")
	}
	var job Job
	if err := json.Unmarshal(res.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.Type != "ftpes" {
		t.Fatalf("type: %s", job.Type)
	}
}
