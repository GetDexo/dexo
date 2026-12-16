package proxyhttp

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParseRejectsCredentialsAndMalformedURLs(t *testing.T) {
	for _, raw := range []string{
		"http://user:secret@proxy.example:8080", "https://user@proxy.example", "socks5://proxy.example:1080",
		"http://proxy.example/path", "http://proxy.example?secret=x", "http://proxy.example#fragment", "http://proxy.example#",
		"http://proxy.example:0", "http://proxy.example:65536", "http://proxy.example:", "proxy.example:8080",
	} {
		if _, err := Parse(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, raw := range []string{"", "http://proxy.example:8080", "https://[::1]:443"} {
		if _, err := Parse(raw); err != nil {
			t.Errorf("rejected %q: %v", raw, err)
		}
	}
}

func TestHTTPSProxyTransport(t *testing.T) {
	t.Setenv("NO_PROXY", "unreachable.invalid")
	var requests atomic.Int32
	proxy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.String() != "http://unreachable.invalid/file" {
			t.Errorf("proxy received URL %q", r.URL)
		}
		_, _ = io.WriteString(w, "through TLS proxy")
	}))
	defer proxy.Close()
	client, closeClient, err := Client(proxy.Client(), proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	resp, err := client.Get("http://unreachable.invalid/file")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || string(data) != "through TLS proxy" || requests.Load() != 1 {
		t.Fatalf("proxy response = %q, calls=%d, err=%v", data, requests.Load(), err)
	}
}

func TestHTTPSOriginUsesCONNECT(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "secure file")
	}))
	defer origin.Close()
	var connects atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT required", http.StatusMethodNotAllowed)
			return
		}
		connects.Add(1)
		upstream, err := net.Dial("tcp", r.Host)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		clientConn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			upstream.Close()
			return
		}
		_, _ = io.WriteString(clientConn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		go func() { _, _ = io.Copy(upstream, clientConn); upstream.Close() }()
		_, _ = io.Copy(clientConn, upstream)
		clientConn.Close()
	}))
	defer proxy.Close()
	client, closeClient, err := Client(origin.Client(), proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	resp, err := client.Get(origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || !strings.Contains(string(data), "secure file") || connects.Load() != 1 {
		t.Fatalf("CONNECT response = %q, connects=%d, err=%v", data, connects.Load(), err)
	}
}
