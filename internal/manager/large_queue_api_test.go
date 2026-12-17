package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/site"
)

// Exercises a persisted queue larger than the regular scheduler stress test.
// Seeding one snapshot keeps the test focused on
// restart, scheduling, and the same authenticated API used by CLI and UI.
func TestMultiThousandJobQueueAPIAndRestart(t *testing.T) {
	const count = 2500
	const concurrent = 16
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	settings := Settings{MaxConcurrent: concurrent, PerHost: 1}
	if err := m.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC().Add(-time.Hour)
	idsByURL := make(map[string]string, count)
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("%012x", i+1)
		jobURL := fmt.Sprintf("https://host-%02d.example/video-%04d", i%64, i)
		created := base.Add(time.Duration(i) * time.Microsecond)
		m.jobs[id] = &Job{ID: id, Type: "site", URL: jobURL, Output: dir, Parts: 1,
			State: Queued, CreatedAt: created, UpdatedAt: created}
		idsByURL[jobURL] = id
	}
	if err := m.saveLocked(); err != nil {
		t.Fatal(err)
	}
	started := make(chan string, concurrent+2)
	m.siteRun = func(ctx context.Context, cfg site.Config) ([]string, error) {
		started <- cfg.URL
		<-ctx.Done()
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Error("large scheduler did not stop")
		}
	}()
	first := make([]string, 0, concurrent)
	hosts := make(map[string]bool, concurrent)
	for len(first) < concurrent {
		select {
		case jobURL := <-started:
			first = append(first, jobURL)
			parsed, err := url.Parse(jobURL)
			if err != nil {
				t.Fatal(err)
			}
			if hosts[parsed.Host] {
				t.Fatalf("per-host=1 started two jobs from %s", parsed.Host)
			}
			hosts[parsed.Host] = true
		case <-time.After(20 * time.Second):
			t.Fatal("scheduler did not fill 16 slots from the large queue")
		}
	}
	const token = "queue-scale-test-token"
	handler := Handler(m, token)
	action := func(id, verb string) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/v1/jobs/"+id+"/"+verb, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s returned %d: %s", verb, id, w.Code, w.Body.String())
		}
	}
	pausedID, canceledID := idsByURL[first[0]], idsByURL[first[1]]
	action(pausedID, "pause")
	action(canceledID, "cancel")
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(20 * time.Second):
			t.Fatal("scheduler did not replace paused and canceled jobs")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("scheduler did not drain active workers")
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.GetSettings(); got != settings {
		t.Fatalf("settings after restart = %+v", got)
	}
	r := httptest.NewRequest(http.MethodGet, "/v1/jobs?all=true", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	Handler(reopened, token).ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("list returned %d: %s", w.Code, w.Body.String())
	}
	var listed []Job
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed) != count {
		t.Fatalf("API listed %d jobs, want %d", len(listed), count)
	}
	seen := make(map[string]bool, count)
	for i, job := range listed {
		if seen[job.ID] {
			t.Fatalf("API listed duplicate job %s", job.ID)
		}
		seen[job.ID] = true
		if i > 0 && listed[i-1].CreatedAt.After(job.CreatedAt) {
			t.Fatal("API list is not sorted by creation time")
		}
		want := Queued
		if job.ID == pausedID {
			want = Paused
		}
		if job.ID == canceledID {
			want = Canceled
		}
		if job.State != want {
			t.Fatalf("job %s after restart = %s, want %s", job.ID, job.State, want)
		}
	}
	input, err := json.Marshal(map[string]any{
		"type": "site", "url": "https://host-64.example/new-video", "dir": dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	r = httptest.NewRequest(http.MethodPost, "/v1/jobs", bytes.NewReader(input))
	r.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	Handler(reopened, token).ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("add to large queue returned %d: %s", w.Code, w.Body.String())
	}
	var added Job
	if err := json.Unmarshal(w.Body.Bytes(), &added); err != nil {
		t.Fatal(err)
	}
	if added.State != Queued || added.URL != "https://host-64.example/new-video" || len(reopened.List(true)) != count+1 {
		t.Fatalf("add to large queue returned %+v; queue size = %d", added, len(reopened.List(true)))
	}
	r = httptest.NewRequest(http.MethodPost, "/v1/jobs/"+pausedID+"/resume", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	Handler(reopened, token).ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("resume after restart returned %d: %s", w.Code, w.Body.String())
	}
	if got, err := reopened.Get(pausedID); err != nil || got.State != Queued {
		t.Fatalf("resumed job after restart = %+v, %v", got, err)
	}
}

func TestQueueAPIStableOrderForSameCreationTime(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	created := time.Now().UTC()
	for i := 0; i < 200; i++ {
		id := fmt.Sprintf("%012x", i+1)
		m.jobs[id] = &Job{ID: id, Type: "file", URL: "https://example.com/file",
			Output: "/tmp/file", State: Completed, CreatedAt: created, UpdatedAt: created}
	}
	const token = "stable-order-test-token"
	handler := Handler(m, token)
	for attempt := 0; attempt < 10; attempt++ {
		r := httptest.NewRequest(http.MethodGet, "/v1/jobs?all=true", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("list returned %d: %s", w.Code, w.Body.String())
		}
		var jobs []Job
		if err := json.Unmarshal(w.Body.Bytes(), &jobs); err != nil {
			t.Fatal(err)
		}
		if len(jobs) != 200 {
			t.Fatalf("list returned %d jobs", len(jobs))
		}
		for i, job := range jobs {
			want := fmt.Sprintf("%012x", i+1)
			if job.ID != want {
				t.Fatalf("attempt %d position %d = %s, want %s", attempt, i, job.ID, want)
			}
		}
	}
}
