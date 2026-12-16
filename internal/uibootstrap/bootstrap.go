// Package uibootstrap exchanges short-lived launch codes for the local API token.
package uibootstrap

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const lifetime = time.Minute
const maxPending = 16

type Service struct {
	mu     sync.Mutex
	token  string
	origin string
	host   string
	codes  map[string]time.Time
	now    func() time.Time
}

// New accepts only a loopback HTTP origin supplied by the local service.
func New(token, origin string) *Service {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		panic("UI bootstrap requires a 127.0.0.1 HTTP origin")
	}
	return &Service{token: token, origin: origin, host: u.Host, codes: make(map[string]time.Time), now: time.Now}
}

func (s *Service) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodPost || (r.URL.Path != "/v1/ui/bootstrap" && r.URL.Path != "/v1/ui/exchange") {
			http.NotFound(w, r)
			return
		}
		if r.Host != s.host || !loopbackPeer(r.RemoteAddr) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/v1/ui/bootstrap" {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.token)) != 1 {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			s.issue(w)
			return
		}
		if r.Header.Get("Origin") != s.origin {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var input struct {
			Code string `json:"code"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil || len(input.Code) != 64 {
			http.Error(w, "invalid code", http.StatusBadRequest)
			return
		}
		var extra any
		if decoder.Decode(&extra) != io.EOF {
			http.Error(w, "invalid code", http.StatusBadRequest)
			return
		}
		s.exchange(w, input.Code)
	})
}

func (s *Service) issue(w http.ResponseWriter) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		http.Error(w, "bootstrap unavailable", http.StatusInternalServerError)
		return
	}
	code := hex.EncodeToString(raw[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for key, deadline := range s.codes {
		if !now.Before(deadline) {
			delete(s.codes, key)
		}
	}
	if len(s.codes) >= maxPending {
		http.Error(w, "too many pending UI launches", http.StatusTooManyRequests)
		return
	}
	s.codes[code] = now.Add(lifetime)
	writeJSON(w, map[string]string{"code": code})
}

func (s *Service) exchange(w http.ResponseWriter, code string) {
	s.mu.Lock()
	deadline, ok := s.codes[code]
	delete(s.codes, code)
	valid := ok && s.now().Before(deadline)
	s.mu.Unlock()
	if !valid {
		http.Error(w, "code expired or already used", http.StatusUnauthorized)
		return
	}
	writeJSON(w, map[string]string{"token": s.token})
}

func loopbackPeer(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
