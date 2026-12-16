package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFileJobRedirectAndRetryStayOnProxy(t *testing.T) {
	var redirects, fileRequests atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.String() {
		case "http://unreachable.invalid/redirect":
			redirects.Add(1)
			http.Redirect(w, r, "http://unreachable.invalid/file", http.StatusFound)
		case "http://unreachable.invalid/file":
			if fileRequests.Add(1) == 1 {
				http.Error(w, "retry", http.StatusServiceUnavailable)
				return
			}
			_, _ = io.WriteString(w, "proxied download")
		default:
			t.Errorf("unexpected proxy URL %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer proxy.Close()
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "file.bin")
	job, err := m.AddFileWithProxy("http://unreachable.invalid/redirect", output, 2, "", 0, proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	m, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := m.Get(job.ID)
	if err != nil || stored.ProxyURL != proxy.URL {
		t.Fatalf("proxy was not persisted: %+v, %v", stored, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, job.ID, Completed)
	got, err := os.ReadFile(output)
	if err != nil || string(got) != "proxied download" || redirects.Load() == 0 || fileRequests.Load() < 3 {
		t.Fatalf("download=%q, redirects=%d, file requests=%d, err=%v", got, redirects.Load(), fileRequests.Load(), err)
	}
}

func TestMetalinkManifestAndMirrorUseProxy(t *testing.T) {
	var manifestCalls, mirrorCalls atomic.Int32
	manifest := `<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="release.txt"><size>6</size><url>http://mirror.invalid/release</url></file></metalink>`
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.String() {
		case "http://manifest.invalid/release.meta4":
			manifestCalls.Add(1)
			_, _ = io.WriteString(w, manifest)
		case "http://mirror.invalid/release":
			mirrorCalls.Add(1)
			_, _ = io.WriteString(w, "dexo!!")
		default:
			t.Errorf("unexpected proxy URL %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer proxy.Close()
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	job, err := m.AddMetalinkWithProxy(context.Background(), "http://manifest.invalid/release.meta4", dir, 1, 0, proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	m, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := m.Get(job.ID)
	if err != nil || stored.ProxyURL != proxy.URL {
		t.Fatalf("proxy was not persisted: %+v, %v", stored, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, job.ID, Completed)
	got, err := os.ReadFile(filepath.Join(dir, "release.txt"))
	if err != nil || string(got) != "dexo!!" || manifestCalls.Load() != 1 || mirrorCalls.Load() < 2 {
		t.Fatalf("download=%q, manifest=%d, mirrors=%d, err=%v", got, manifestCalls.Load(), mirrorCalls.Load(), err)
	}
}

func TestProxyValidationHappensBeforeEnqueue(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "file.bin")
	bad := "http://user:secret@proxy.invalid:8080"
	if _, err := m.AddFileWithProxy("http://example.com/file", output, 1, "", 0, bad); err == nil {
		t.Fatal("file job accepted proxy credentials")
	}
	if _, err := m.AddMetalinkWithProxy(context.Background(), "http://example.com/file.meta4", dir, 1, 0, bad); err == nil {
		t.Fatal("Metalink fetch accepted proxy credentials")
	}
	for _, typ := range []string{"file", "ftp", "sftp", "site"} {
		body, _ := json.Marshal(map[string]any{"type": typ, "url": "http://example.com/file", "output": output, "proxy_url": bad})
		req := httptest.NewRequest("POST", "/v1/jobs", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret")
		res := httptest.NewRecorder()
		Handler(m, "secret").ServeHTTP(res, req)
		if res.Code != http.StatusBadRequest {
			t.Errorf("%s status %d: %s", typ, res.Code, res.Body)
		}
	}
	if len(m.List(true)) != 0 {
		t.Fatal("invalid proxy job was queued")
	}
	valid := "http://proxy.invalid:8080"
	body, _ := json.Marshal(map[string]any{"type": "file", "url": "http://example.com/file", "output": output, "proxy_url": valid})
	req := httptest.NewRequest("POST", "/v1/jobs", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret")
	res := httptest.NewRecorder()
	Handler(m, "secret").ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("valid proxy API status %d: %s", res.Code, res.Body)
	}
	var created Job
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil || created.ProxyURL != valid {
		t.Fatalf("valid proxy API job %+v, err=%v", created, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "jobs.json"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "secret") {
		t.Fatal("proxy credentials were persisted")
	}
}
