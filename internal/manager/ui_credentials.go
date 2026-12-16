package manager

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"time"

	"github.com/GetDexo/dexo/internal/secretref"
)

const uiCredentialOrigin = "http://127.0.0.1:39009"
const pendingCredentialTTL = 5 * time.Minute

type pendingCredential struct {
	active    bool
	expiresAt time.Time
}

func credentialCaptureAllowed(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || !ip.IsLoopback() {
		return false
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && contentType == "application/json" && r.Host == "127.0.0.1:39009" && r.Header.Get("Origin") == uiCredentialOrigin
}

func (m *Manager) captureBasicCredential(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !credentialCaptureAllowed(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var input BasicCredential
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid credential input", http.StatusBadRequest)
		return
	}
	secret, err := EncodeBasicCredential(input.Username, input.Password)
	input.Username, input.Password = "", ""
	if err != nil {
		http.Error(w, "invalid credential input", http.StatusBadRequest)
		return
	}
	defer clear(secret)
	ref, err := m.secrets.Put(r.Context(), secret)
	if err != nil {
		http.Error(w, "native credential vault unavailable", http.StatusServiceUnavailable)
		return
	}
	m.mu.Lock()
	if m.stopping || len(m.pendingCredentials) >= 4096 {
		m.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = m.secrets.Delete(ctx, ref)
		cancel()
		http.Error(w, "credential capture unavailable", http.StatusServiceUnavailable)
		return
	}
	ttl := m.pendingCredentialTTL
	m.pendingCredentials[string(ref)] = pendingCredential{active: true, expiresAt: time.Now().Add(ttl)}
	m.mu.Unlock()
	time.AfterFunc(ttl, func() { m.expirePendingCredential(string(ref), time.Now()) })
	writeJSON(w, http.StatusCreated, map[string]string{"secret_ref": string(ref)})
}

// cleanupPendingCredential deletes only a reference minted by this service
// instance that has not been committed to any job. A tombstone prevents an
// in-flight enqueue from using it after deletion starts.
func (m *Manager) cleanupPendingCredential(raw string) {
	m.retirePendingCredential(raw, time.Now(), false)
}

func (m *Manager) expirePendingCredential(raw string, now time.Time) {
	m.retirePendingCredential(raw, now, true)
}

func (m *Manager) retirePendingCredential(raw string, now time.Time, requireExpiry bool) {
	m.mu.Lock()
	pending, known := m.pendingCredentials[raw]
	if !known || !pending.active || (requireExpiry && now.Before(pending.expiresAt)) {
		m.mu.Unlock()
		return
	}
	for _, j := range m.jobs {
		if j.SecretRef == raw {
			delete(m.pendingCredentials, raw)
			m.mu.Unlock()
			return
		}
	}
	pending.active = false
	m.pendingCredentials[raw] = pending
	m.mu.Unlock()
	m.deleteRetiredCredential(raw)
}

func (m *Manager) deleteRetiredCredential(raw string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.secrets.Delete(ctx, secretref.Ref(raw)); err != nil && !errors.Is(err, secretref.ErrNotFound) {
		time.AfterFunc(time.Minute, func() { m.deleteRetiredCredential(raw) })
	}
}
