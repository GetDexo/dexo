package manager

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func waitForState(t *testing.T, m *Manager, id string, state State) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		job, err := m.Get(id)
		if err == nil && job.State == state {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	job, _ := m.Get(id)
	t.Fatalf("job state = %s, want %s", job.State, state)
}

func TestFileWithoutOutputUsesUniqueDownloadsPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := m.Add("https://example.com/reports/file%3Aname.zip?token=secret", "", 4)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Add("https://example.com/reports/file%3Aname.zip?token=secret", "", 4)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "Downloads")
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("Downloads directory: %v, %v", info, err)
	}
	for _, job := range []Job{first, second} {
		if filepath.Dir(job.Output) != dir || !strings.HasPrefix(filepath.Base(job.Output), "file_name-dexo-") || filepath.Ext(job.Output) != ".zip" {
			t.Fatalf("unsafe or unexpected output path: %q", job.Output)
		}
		if strings.Contains(job.Output, "secret") {
			t.Fatalf("URL query leaked into filename: %q", job.Output)
		}
	}
	if first.Output == second.Output {
		t.Fatalf("duplicate URL produced same output: %q", first.Output)
	}
}

func TestPauseResumeAndPersistence(t *testing.T) {
	var downloads atomic.Int32
	started := make(chan struct{})
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Range") != "" {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		}
		if downloads.Add(1) == 1 {
			close(started)
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("downloaded")), Header: make(http.Header)}, nil
	})}
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = client
	output := filepath.Join(dir, "result.bin")
	job, err := m.Add("https://example.com/result.bin", output, 4)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("download did not start")
	}
	if _, err := m.Action(job.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, job.ID, Paused)
	if _, err := m.Action(job.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, job.ID, Completed)
	data, err := os.ReadFile(output)
	if err != nil || string(data) != "downloaded" {
		t.Fatalf("output = %q, error = %v", data, err)
	}
	if downloads.Load() != 2 {
		t.Fatalf("download attempts = %d, want 2", downloads.Load())
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := reopened.Get(job.ID)
	if err != nil || stored.State != Completed {
		t.Fatalf("stored job = %+v, error = %v", stored, err)
	}
}

func TestFailedJobRetriesAfterSourceRecovers(t *testing.T) {
	var healthy atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !healthy.Load() {
			http.Error(w, "unavailable", http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("recovered file"))
	}))
	defer server.Close()

	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "recovered.bin")
	job, err := m.Add(server.URL+"/file", output, 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, job.ID, Failed)
	healthy.Store(true)
	if _, err := m.Action(job.ID, "retry"); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, job.ID, Completed)
	data, err := os.ReadFile(output)
	if err != nil || string(data) != "recovered file" {
		t.Fatalf("retried output = %q, error = %v", data, err)
	}
	if _, err := m.Action(job.ID, "retry"); err == nil {
		t.Fatal("completed job was retried")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRecoveryAndHTTPAuth(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	job, err := m.Add("https://example.com/file", filepath.Join(dir, "file"), 1)
	if err != nil {
		t.Fatal(err)
	}
	m.jobs[job.ID].State = Running
	if err := m.saveLocked(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := reopened.Get(job.ID)
	if err != nil || recovered.State != Queued {
		t.Fatalf("recovered job = %+v, error = %v", recovered, err)
	}
	h := Handler(reopened, "secret")
	unauthorized := httptest.NewRecorder()
	h.ServeHTTP(unauthorized, httptest.NewRequest("GET", "/v1/jobs", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", unauthorized.Code)
	}
	req := httptest.NewRequest("GET", "/v1/jobs/"+job.ID, nil)
	req.Header.Set("Authorization", "Bearer secret")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("authorized status = %d", response.Code)
	}
	if _, err := reopened.Action(job.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Action(job.ID, "resume"); err == nil {
		t.Fatal("canceled job resumed")
	}
	if _, err := reopened.Get("missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing job error = %v", err)
	}
}
