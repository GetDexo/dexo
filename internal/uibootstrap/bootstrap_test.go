package uibootstrap

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testOrigin = "http://127.0.0.1:39009"
const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func call(t *testing.T, s *Service, path, body, authorization, origin, host, remote string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, testOrigin+path, strings.NewReader(body))
	r.Host = host
	r.RemoteAddr = remote
	r.Header.Set("Authorization", authorization)
	r.Header.Set("Origin", origin)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("bootstrap response is cacheable")
	}
	return w
}

func issue(t *testing.T, s *Service) string {
	t.Helper()
	w := call(t, s, "/v1/ui/bootstrap", "", "Bearer "+testToken, "", "127.0.0.1:39009", "127.0.0.1:12345")
	if w.Code != http.StatusOK {
		t.Fatalf("issue: %d %s", w.Code, w.Body.String())
	}
	var value struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &value); err != nil || len(value.Code) != 64 || value.Code == testToken {
		t.Fatalf("issue response: %+v, %v", value, err)
	}
	return value.Code
}

func TestCodeIsSingleUseAndRequiresExactLocalOrigin(t *testing.T) {
	s := New(testToken, testOrigin)
	if got := call(t, s, "/v1/ui/bootstrap", "", "", "", "127.0.0.1:39009", "127.0.0.1:12345").Code; got != http.StatusUnauthorized {
		t.Fatalf("unauthorized issue = %d", got)
	}
	code := issue(t, s)
	body := `{"code":"` + code + `"}`
	for _, check := range []struct{ origin, host, remote string }{
		{"https://evil.example", "127.0.0.1:39009", "127.0.0.1:12345"},
		{"", "127.0.0.1:39009", "127.0.0.1:12345"},
		{testOrigin, "evil.example", "127.0.0.1:12345"},
		{testOrigin, "127.0.0.1:39009", "192.0.2.1:12345"},
	} {
		if got := call(t, s, "/v1/ui/exchange", body, "", check.origin, check.host, check.remote).Code; got != http.StatusForbidden {
			t.Fatalf("cross-origin or remote exchange = %d", got)
		}
	}
	w := call(t, s, "/v1/ui/exchange", body, "", testOrigin, "127.0.0.1:39009", "127.0.0.1:12345")
	if w.Code != http.StatusOK {
		t.Fatalf("valid exchange = %d %s", w.Code, w.Body.String())
	}
	var value struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &value); err != nil || value.Token != testToken {
		t.Fatalf("exchange response = %+v, %v", value, err)
	}
	if got := call(t, s, "/v1/ui/exchange", body, "", testOrigin, "127.0.0.1:39009", "127.0.0.1:12345").Code; got != http.StatusUnauthorized {
		t.Fatalf("replayed code = %d", got)
	}
}

func TestCodeExpiresAndPendingCodesAreBounded(t *testing.T) {
	s := New(testToken, testOrigin)
	now := time.Now()
	s.now = func() time.Time { return now }
	code := issue(t, s)
	now = now.Add(lifetime)
	body := `{"code":"` + code + `"}`
	if got := call(t, s, "/v1/ui/exchange", body, "", testOrigin, "127.0.0.1:39009", "127.0.0.1:12345").Code; got != http.StatusUnauthorized {
		t.Fatalf("expired code = %d", got)
	}
	for i := 0; i < maxPending; i++ {
		issue(t, s)
	}
	if got := call(t, s, "/v1/ui/bootstrap", "", "Bearer "+testToken, "", "127.0.0.1:39009", "127.0.0.1:12345").Code; got != http.StatusTooManyRequests {
		t.Fatalf("pending limit = %d", got)
	}
	now = now.Add(lifetime)
	issue(t, s)
}

func TestConcurrentExchangeAllowsOneWinner(t *testing.T) {
	s := New(testToken, testOrigin)
	code := issue(t, s)
	body := `{"code":"` + code + `"}`
	var winners atomic.Int32
	var workers sync.WaitGroup
	for i := 0; i < 20; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			r := httptest.NewRequest(http.MethodPost, testOrigin+"/v1/ui/exchange", strings.NewReader(body))
			r.Host, r.RemoteAddr = "127.0.0.1:39009", "127.0.0.1:12345"
			r.Header.Set("Origin", testOrigin)
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code == http.StatusOK {
				winners.Add(1)
			}
		}()
	}
	workers.Wait()
	if got := winners.Load(); got != 1 {
		t.Fatalf("concurrent exchanges succeeded %d times", got)
	}
}

func TestBootstrapRejectsMalformedAndUnknownRequests(t *testing.T) {
	s := New(testToken, testOrigin)
	code := issue(t, s)
	for _, body := range []string{`{"code":"bad"}`, `{"code":"` + code + `","extra":1}`, `{"code":"` + code + `"}{}`} {
		if got := call(t, s, "/v1/ui/exchange", body, "", testOrigin, "127.0.0.1:39009", "127.0.0.1:12345").Code; got != http.StatusBadRequest {
			t.Fatalf("malformed body = %d", got)
		}
	}
	if got := call(t, s, "/v1/ui/other", "", "", testOrigin, "127.0.0.1:39009", "127.0.0.1:12345").Code; got != http.StatusNotFound {
		t.Fatalf("unknown route = %d", got)
	}
}
