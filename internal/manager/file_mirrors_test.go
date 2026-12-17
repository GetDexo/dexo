package manager

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func mirrorServer(t *testing.T, data []byte, failSecondPart bool, firstPart *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"shared-but-untrustworthy"`)
		rangeHeader := r.Header.Get("Range")
		if rangeHeader == "" {
			_, _ = w.Write(data)
			return
		}
		var start, end int
		if _, err := fmt.Sscanf(rangeHeader, "bytes=%d-%d", &start, &end); err != nil || start < 0 || end < start || end >= len(data) {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if rangeHeader != "bytes=0-0" && start == 0 && firstPart != nil {
			firstPart.Add(1)
		}
		if failSecondPart && start >= len(data)/2 {
			http.Error(w, "failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[start : end+1])
	}))
}

func runMirrorJob(t *testing.T, m *Manager, id string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, id, Completed)
}

func TestFileMirrorsFallbackWithoutMixingSameETag(t *testing.T) {
	primaryData := bytes.Repeat([]byte("A"), 128<<10)
	mirrorData := bytes.Repeat([]byte("B"), len(primaryData))
	var mirrorFirstPart atomic.Int32
	primary := mirrorServer(t, primaryData, true, nil)
	defer primary.Close()
	mirror := mirrorServer(t, mirrorData, false, &mirrorFirstPart)
	defer mirror.Close()
	state := t.TempDir()
	m, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "file.bin")
	hash := sha256.Sum256(mirrorData)
	job, err := m.AddFileWithMirrors(primary.URL+"/file", output, 2, hex.EncodeToString(hash[:]), 0, "", "", []string{mirror.URL + "/file"})
	if err != nil {
		t.Fatal(err)
	}
	runMirrorJob(t, m, job.ID)
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, mirrorData) {
		t.Fatalf("output differs from complete mirror: %v", err)
	}
	if mirrorFirstPart.Load() == 0 {
		t.Fatal("mirror did not refetch first range; bytes may have crossed sources")
	}
	stored, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	remembered, _ := stored.Get(job.ID)
	if len(remembered.Mirrors) != 1 || remembered.Mirrors[0] != mirror.URL+"/file" {
		t.Fatalf("stored mirrors = %v", remembered.Mirrors)
	}
	for _, path := range []string{fileMirrorPartialPath(job, 0), fileMirrorPartialPath(job, 1)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("left partial %s: %v", path, err)
		}
	}
}

func TestFileMirrorsFallbackAfterWrongDigest(t *testing.T) {
	primaryData := bytes.Repeat([]byte("X"), 16<<10)
	mirrorData := bytes.Repeat([]byte("Y"), len(primaryData))
	primary := mirrorServer(t, primaryData, false, nil)
	defer primary.Close()
	mirror := mirrorServer(t, mirrorData, false, nil)
	defer mirror.Close()
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "file.bin")
	hash := sha256.Sum256(mirrorData)
	job, err := m.AddFileWithMirrors(primary.URL, output, 2, hex.EncodeToString(hash[:]), 0, "", "", []string{mirror.URL})
	if err != nil {
		t.Fatal(err)
	}
	runMirrorJob(t, m, job.ID)
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, mirrorData) {
		t.Fatalf("wrong source was published: %v", err)
	}
}

func TestFileMirrorsUseBothOriginsForVerifiedFile(t *testing.T) {
	data := bytes.Repeat([]byte("dexo-mirror-data"), 4096)
	var firstCalls, secondCalls atomic.Int32
	counting := func(etag string, calls *atomic.Int32) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", etag)
			var start, end int
			if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil || start < 0 || end < start || end >= len(data) {
				http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
				return
			}
			if start != 0 || end != 0 {
				calls.Add(1)
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[start : end+1])
		}))
	}
	first := counting(`"first"`, &firstCalls)
	defer first.Close()
	second := counting(`"second"`, &secondCalls)
	defer second.Close()
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "file.bin")
	hash := sha256.Sum256(data)
	job, err := m.AddFileWithMirrors(first.URL, output, 2, hex.EncodeToString(hash[:]), 0, "", "", []string{second.URL})
	if err != nil {
		t.Fatal(err)
	}
	runMirrorJob(t, m, job.ID)
	got, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("output mismatch: %v", err)
	}
	if firstCalls.Load() == 0 || secondCalls.Load() == 0 {
		t.Fatalf("verified file did not use both origins: first=%d second=%d", firstCalls.Load(), secondCalls.Load())
	}
}

func TestFileMirrorsDoNotFailOverAfterPause(t *testing.T) {
	started := make(chan struct{})
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			w.WriteHeader(http.StatusOK)
			return
		}
		close(started)
		<-r.Context().Done()
	}))
	defer primary.Close()
	var mirrorCalls atomic.Int32
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { mirrorCalls.Add(1); _, _ = w.Write([]byte("unexpected")) }))
	defer mirror.Close()
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	job, err := m.AddFileWithMirrors(primary.URL, filepath.Join(t.TempDir(), "out"), 2, "", 0, "", "", []string{mirror.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("primary did not start")
	}
	if _, err := m.Action(job.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, job.ID, Paused)
	time.Sleep(50 * time.Millisecond)
	if mirrorCalls.Load() != 0 {
		t.Fatalf("mirror called after pause: %d", mirrorCalls.Load())
	}
}

func TestFileMirrorValidationAndAPI(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "file.bin")
	primary := "https://source.example/file"
	for _, mirrors := range [][]string{{primary}, {"ftp://mirror.example/file"}, {"https://user:pass@mirror.example/file"}, {"https://mirror.example/file#frag"}, {""}, make([]string, maxFileMirrors+1)} {
		if _, err := m.AddFileWithMirrors(primary, output, 2, "", 0, "", "", mirrors); err == nil {
			t.Errorf("accepted mirrors %v", mirrors)
		}
	}
	input, _ := json.Marshal(map[string]any{"type": "file", "url": primary, "output": output, "mirrors": []string{"https://mirror.example/file"}})
	req := httptest.NewRequest(http.MethodPost, "/v1/jobs", bytes.NewReader(input))
	req.Header.Set("Authorization", "Bearer secret")
	res := httptest.NewRecorder()
	Handler(m, "secret").ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	var job Job
	if err := json.Unmarshal(res.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if len(job.Mirrors) != 1 || job.Mirrors[0] != "https://mirror.example/file" {
		t.Fatalf("API mirrors = %v", job.Mirrors)
	}
	copy := cloneJob(job)
	copy.Mirrors[0] = "https://changed.example/file"
	stored, _ := m.Get(job.ID)
	if stored.Mirrors[0] == copy.Mirrors[0] {
		t.Fatal("caller mutated stored mirrors")
	}
	for _, typeName := range []string{"site", "torrent"} {
		body := strings.NewReader(`{"type":"` + typeName + `","url":"https://example.com/file","dir":"` + t.TempDir() + `","mirrors":["https://mirror.example/file"]}`)
		req := httptest.NewRequest(http.MethodPost, "/v1/jobs", body)
		req.Header.Set("Authorization", "Bearer secret")
		res := httptest.NewRecorder()
		Handler(m, "secret").ServeHTTP(res, req)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d", typeName, res.Code)
		}
	}
	if hosts := jobHosts(&job); len(hosts) != 2 || hosts[0] != "source.example" || hosts[1] != "mirror.example" {
		t.Fatalf("hosts = %v", hosts)
	}
}
