package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/manager"
)

func postShutdown(t *testing.T, baseURL, token string, want int) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, baseURL+"/v1/shutdown", nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != want {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("shutdown status=%d body=%s", resp.StatusCode, body)
	}
}

func startTestService(t *testing.T, dir string) (string, <-chan error) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	baseURL := "http://" + listener.Addr().String()
	done := make(chan error, 1)
	go func() { done <- serveOnListener(context.Background(), dir, listener) }()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := (&http.Client{Timeout: 100 * time.Millisecond}).Get(baseURL + "/v1/jobs")
		if err == nil {
			resp.Body.Close()
			return baseURL, done
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("service did not start")
	return "", nil
}

func TestShutdownPersistsPartialAndRestartsQueue(t *testing.T) {
	content := bytes.Repeat([]byte("Dexo shutdown range test"), 4096)
	half := len(content) / 2
	var firstRangeCalls atomic.Int32
	var allowSecond atomic.Bool
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"stable"`)
		var start, end int
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil || start < 0 || end < start || end >= len(content) {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if r.URL.Path == "/first" && start == 0 && end == half-1 {
			firstRangeCalls.Add(1)
		}
		if r.URL.Path == "/first" && start == half && !allowSecond.Load() {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(content)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(content[start : end+1])
	}))
	defer origin.Close()
	dir := t.TempDir()
	token, err := manager.Token(dir)
	if err != nil {
		t.Fatal(err)
	}
	m, err := manager.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetSettings(manager.Settings{MaxConcurrent: 1, PerHost: 1}); err != nil {
		t.Fatal(err)
	}
	firstOutput := filepath.Join(t.TempDir(), "first.bin")
	secondOutput := filepath.Join(t.TempDir(), "second.bin")
	first, err := m.Add(origin.URL+"/first", firstOutput, 2)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Add(origin.URL+"/second", secondOutput, 2)
	if err != nil {
		t.Fatal(err)
	}
	baseURL, done := startTestService(t, dir)
	partialManifest := filepath.Join(filepath.Dir(firstOutput), ".dexo-"+first.ID+".part.json")
	deadline := time.Now().Add(3 * time.Second)
	firstSaved := false
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(partialManifest)
		if err == nil {
			var manifest struct {
				Parts []struct {
					Done bool `json:"done"`
				} `json:"parts"`
			}
			if json.Unmarshal(data, &manifest) == nil && len(manifest.Parts) == 2 && manifest.Parts[0].Done {
				firstSaved = true
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	data, err := os.ReadFile(partialManifest)
	if err != nil || !firstSaved {
		t.Fatalf("first range was not saved before shutdown: %s, %v", data, err)
	}
	postShutdown(t, baseURL, "", http.StatusUnauthorized)
	postShutdown(t, baseURL, token, http.StatusOK)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(7 * time.Second):
		t.Fatal("service did not stop")
	}
	reopened, err := manager.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{first.ID, second.ID} {
		job, err := reopened.Get(id)
		if err != nil || job.State != manager.Queued {
			t.Fatalf("job %s after shutdown = %+v, %v", id, job, err)
		}
	}
	if _, err := os.Stat(firstOutput); !os.IsNotExist(err) {
		t.Fatalf("unfinished output was published: %v", err)
	}
	allowSecond.Store(true)
	baseURL, done = startTestService(t, dir)
	completed := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		one, e1 := os.ReadFile(firstOutput)
		two, e2 := os.ReadFile(secondOutput)
		if e1 == nil && e2 == nil {
			if !bytes.Equal(one, content) || !bytes.Equal(two, content) {
				t.Fatal("restart produced wrong output bytes")
			}
			completed = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !completed {
		t.Fatal("queued downloads did not finish after restart")
	}
	if firstRangeCalls.Load() != 1 {
		t.Fatalf("first verified range downloaded %d times", firstRangeCalls.Load())
	}
	postShutdown(t, baseURL, token, http.StatusOK)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(7 * time.Second):
		t.Fatal("restarted service did not stop")
	}
}

func TestShutdownDoesNotStartMissingService(t *testing.T) {
	dir := t.TempDir()
	if err := shutdownService(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("shutdown absent service = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "token")); !os.IsNotExist(err) {
		t.Fatalf("shutdown created token: %v", err)
	}
}
