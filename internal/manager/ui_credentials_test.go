package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/secretref"
)

func credentialRequest(body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, uiCredentialOrigin+"/v1/ui/credentials/basic", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:49321"
	r.Header.Set("Origin", uiCredentialOrigin)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer test-token")
	return r
}

func TestUICredentialCaptureRequiresBearerOriginHostAndLoopback(t *testing.T) {
	vault := &memoryVault{values: map[secretref.Ref][]byte{}}
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.secrets = secretref.NewStore(vault)
	valid := `{"username":"alice","password":"private-password"}`
	for name, change := range map[string]func(*http.Request){
		"bearer":         func(r *http.Request) { r.Header.Del("Authorization") },
		"origin":         func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") },
		"missing origin": func(r *http.Request) { r.Header.Del("Origin") },
		"host":           func(r *http.Request) { r.Host = "evil.example" },
		"peer":           func(r *http.Request) { r.RemoteAddr = "192.0.2.5:1234" },
		"content type":   func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
	} {
		t.Run(name, func(t *testing.T) {
			r := credentialRequest(valid)
			change(r)
			w := httptest.NewRecorder()
			Handler(m, "test-token").ServeHTTP(w, r)
			if w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
				t.Fatalf("status %d", w.Code)
			}
			if strings.Contains(w.Body.String(), "private-password") {
				t.Fatal("secret in error")
			}
		})
	}
	vault.mu.Lock()
	count := len(vault.values)
	vault.mu.Unlock()
	if count != 0 {
		t.Fatalf("captured %d rejected credentials", count)
	}
}

func TestUICredentialCaptureBoundsAndRedacts(t *testing.T) {
	vault := &memoryVault{values: map[secretref.Ref][]byte{}}
	m, _ := Open(t.TempDir())
	m.secrets = secretref.NewStore(vault)
	for _, body := range []string{`{"username":"a","password":""}`, `{"username":"a","password":"b","extra":1}`, strings.Repeat("x", 4097), `{"username":"a","password":"b"} {}`} {
		w := httptest.NewRecorder()
		Handler(m, "test-token").ServeHTTP(w, credentialRequest(body))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("accepted invalid input: %d", w.Code)
		}
		if strings.Contains(w.Body.String(), "password") {
			t.Fatal("error echoed input")
		}
	}
	w := httptest.NewRecorder()
	Handler(m, "test-token").ServeHTTP(w, credentialRequest(`{"username":"alice","password":"private-password"}`))
	if w.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("credential response can be cached")
	}
	if strings.Contains(w.Body.String(), "alice") || strings.Contains(w.Body.String(), "private-password") {
		t.Fatal("credential response leaked input")
	}
	var result map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("response fields: %v", result)
	}
	ref, err := secretref.Parse(result["secret_ref"])
	if err != nil {
		t.Fatal(err)
	}
	stored, err := m.secrets.Get(context.Background(), ref)
	if err != nil || !bytes.Contains(stored, []byte("private-password")) {
		t.Fatal("vault item missing")
	}
	clear(stored)
}

func TestUICredentialCaptureCleansFailedEnqueueButKeepsCommittedReference(t *testing.T) {
	vault := &memoryVault{values: map[secretref.Ref][]byte{}}
	dir := t.TempDir()
	m, _ := Open(dir)
	m.secrets = secretref.NewStore(vault)
	h := Handler(m, "test-token")
	capture := func() string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, credentialRequest(`{"username":"alice","password":"private-password"}`))
		if w.Code != http.StatusCreated {
			t.Fatalf("capture status %d", w.Code)
		}
		var result map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result["secret_ref"]
	}
	add := func(ref, output string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"type": "file", "url": "https://example.com/file", "output": output, "parts": 1, "secret_ref": ref})
		r := httptest.NewRequest(http.MethodPost, uiCredentialOrigin+"/v1/jobs", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer test-token")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	failedRef := capture()
	if w := add(failedRef, filepath.Join(dir, "missing", "file")); w.Code != http.StatusBadRequest {
		t.Fatalf("failed enqueue status %d", w.Code)
	}
	if _, err := m.secrets.Get(context.Background(), secretref.Ref(failedRef)); err == nil {
		t.Fatal("failed enqueue left orphaned vault item")
	}
	if w := add(failedRef, filepath.Join(dir, "stale")); w.Code != http.StatusBadRequest {
		t.Fatal("revoked reference was reused")
	}
	validRef := capture()
	w := add(validRef, filepath.Join(dir, "good"))
	if w.Code != http.StatusCreated {
		t.Fatalf("enqueue status %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), validRef) || strings.Contains(w.Body.String(), "private-password") {
		t.Fatal("job response leaked credential")
	}
	if w := add(validRef, filepath.Join(dir, "second")); w.Code != http.StatusCreated {
		t.Fatalf("reused vault item rejected: %d", w.Code)
	}
	stored, err := os.ReadFile(filepath.Join(dir, "jobs.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "private-password") || strings.Contains(string(stored), failedRef) || !strings.Contains(string(stored), validRef) {
		t.Fatal("job storage contains secret or wrong reference")
	}
	if _, err := m.secrets.Get(context.Background(), secretref.Ref(validRef)); err != nil {
		t.Fatal("committed vault item was deleted")
	}
}

func TestAbandonedUICredentialExpiresAndCannotBeReused(t *testing.T) {
	vault := &memoryVault{values: map[secretref.Ref][]byte{}}
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.secrets = secretref.NewStore(vault)
	m.pendingCredentialTTL = 25 * time.Millisecond
	w := httptest.NewRecorder()
	Handler(m, "test-token").ServeHTTP(w, credentialRequest(`{"username":"alice","password":"private-password"}`))
	if w.Code != http.StatusCreated {
		t.Fatalf("capture status %d", w.Code)
	}
	var result map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	ref := secretref.Ref(result["secret_ref"])
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := m.secrets.Get(context.Background(), ref); err == secretref.ErrNotFound {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := m.secrets.Get(context.Background(), ref); err != secretref.ErrNotFound {
		t.Fatalf("abandoned item remains in vault: %v", err)
	}
	// Even if a vault implementation later returns the old item, the in-memory
	// tombstone prevents a request already in flight from committing it.
	data, _ := EncodeBasicCredential("alice", "private-password")
	if err := vault.Put(context.Background(), ref, data); err != nil {
		t.Fatal(err)
	}
	clear(data)
	if _, err := m.addFileWithAuthAt("https://example.com/file", filepath.Join(t.TempDir(), "out"), 1, "", 0, "", "", nil, nil, string(ref)); err == nil {
		t.Fatal("expired reference was accepted")
	}
}

func TestCommittedUICredentialSurvivesOldExpiryTimer(t *testing.T) {
	vault := &memoryVault{values: map[secretref.Ref][]byte{}}
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.secrets = secretref.NewStore(vault)
	m.pendingCredentialTTL = 200 * time.Millisecond
	w := httptest.NewRecorder()
	Handler(m, "test-token").ServeHTTP(w, credentialRequest(`{"username":"alice","password":"private-password"}`))
	if w.Code != http.StatusCreated {
		t.Fatalf("capture status %d", w.Code)
	}
	var result map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	ref := secretref.Ref(result["secret_ref"])
	job, err := m.addFileWithAuthAt("https://example.com/file", filepath.Join(t.TempDir(), "out"), 1, "", 0, "", "", nil, nil, string(ref))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(250 * time.Millisecond)
	if _, err := m.secrets.Get(context.Background(), ref); err != nil {
		t.Fatalf("committed credential was deleted: %v", err)
	}
	if stored, err := m.Get(job.ID); err != nil || stored.State != Queued {
		t.Fatalf("job changed after timer: %v, %v", stored, err)
	}
}
