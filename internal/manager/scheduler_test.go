package manager

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/metalink"
	"github.com/GetDexo/dexo/internal/site"
)

func receiveStart(t *testing.T, started <-chan string) string {
	t.Helper()
	select {
	case url := <-started:
		return url
	case <-time.After(2 * time.Second):
		t.Fatal("queued job did not start")
		return ""
	}
}

func TestSchedulerRetriesAfterTransientJobStoreFailure(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	job, err := m.AddSite("https://example.com/video", t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	m.siteRun = func(ctx context.Context, _ site.Config) ([]string, error) {
		started <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	goodPath := m.path
	m.path = filepath.Join(dir, "unavailable", "jobs.json")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("scheduler did not stop")
		}
	}()
	select {
	case <-done:
		t.Fatal("scheduler stopped after a transient job-store failure")
	case <-started:
		t.Fatal("job started before its running state was saved")
	case <-time.After(150 * time.Millisecond):
	}
	queued, err := m.Get(job.ID)
	if err != nil || queued.State != Queued {
		t.Fatalf("job after failed save = %s, %v; want queued", queued.State, err)
	}
	m.mu.Lock()
	m.path = goodPath
	m.mu.Unlock()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("queued job did not start after storage recovered")
	}
	running, err := m.Get(job.ID)
	if err != nil || running.State != Running {
		t.Fatalf("job after retry = %s, %v; want running", running.State, err)
	}
}

func TestSchedulerSkipsBusyHostAndCapsConcurrency(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetSettings(Settings{MaxConcurrent: 2, PerHost: 1}); err != nil {
		t.Fatal(err)
	}
	started := make(chan string, 4)
	releaseA := make(chan struct{})
	var active, peak atomic.Int32
	m.siteRun = func(ctx context.Context, cfg site.Config) ([]string, error) {
		count := active.Add(1)
		for {
			old := peak.Load()
			if count <= old || peak.CompareAndSwap(old, count) {
				break
			}
		}
		defer active.Add(-1)
		started <- cfg.URL
		if cfg.URL == "https://a.example/one" {
			select {
			case <-releaseA:
				return nil, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	first, _ := m.AddSite("https://a.example/one", t.TempDir(), false)
	second, _ := m.AddSite("https://a.example/two", t.TempDir(), false)
	other, _ := m.AddSite("https://b.example/one", t.TempDir(), false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	got := map[string]bool{receiveStart(t, started): true, receiveStart(t, started): true}
	if !got[first.URL] || !got[other.URL] || got[second.URL] {
		t.Fatalf("first two starts = %v", got)
	}
	select {
	case extra := <-started:
		t.Fatalf("started third job while both slots occupied: %s", extra)
	case <-time.After(80 * time.Millisecond):
	}
	close(releaseA)
	if next := receiveStart(t, started); next != second.URL {
		t.Fatalf("next start = %s, want %s", next, second.URL)
	}
	if peak.Load() > 2 {
		t.Fatalf("peak active jobs = %d", peak.Load())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runner did not stop")
	}
}

func TestSchedulerRotatesHostsWithAvailableCapacity(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetSettings(Settings{MaxConcurrent: 2, PerHost: 2}); err != nil {
		t.Fatal(err)
	}
	started := make(chan string, 3)
	m.siteRun = func(ctx context.Context, cfg site.Config) ([]string, error) {
		started <- cfg.URL
		<-ctx.Done()
		return nil, ctx.Err()
	}
	a1, _ := m.AddSite("https://a.example/one", t.TempDir(), false)
	_, _ = m.AddSite("https://a.example/two", t.TempDir(), false)
	b1, _ := m.AddSite("https://b.example/one", t.TempDir(), false)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	got := map[string]bool{receiveStart(t, started): true, receiveStart(t, started): true}
	if !got[a1.URL] || !got[b1.URL] {
		t.Fatalf("host rotation started %v", got)
	}
	cancel()
	<-done
}

func TestSchedulerSettingsChangeWakesQueueAndDrainsExistingJobs(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetSettings(Settings{MaxConcurrent: 1, PerHost: 1}); err != nil {
		t.Fatal(err)
	}
	started := make(chan string, 3)
	releases := map[string]chan struct{}{
		"https://a.example/one": make(chan struct{}),
		"https://b.example/one": make(chan struct{}),
		"https://c.example/one": make(chan struct{}),
	}
	m.siteRun = func(ctx context.Context, cfg site.Config) ([]string, error) {
		started <- cfg.URL
		select {
		case <-releases[cfg.URL]:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	_, _ = m.AddSite("https://a.example/one", t.TempDir(), false)
	_, _ = m.AddSite("https://b.example/one", t.TempDir(), false)
	_, _ = m.AddSite("https://c.example/one", t.TempDir(), false)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	if got := receiveStart(t, started); got != "https://a.example/one" {
		t.Fatalf("first start = %s", got)
	}
	if err := m.SetSettings(Settings{MaxConcurrent: 2, PerHost: 1}); err != nil {
		t.Fatal(err)
	}
	if got := receiveStart(t, started); got != "https://b.example/one" {
		t.Fatalf("second start = %s", got)
	}
	if err := m.SetSettings(Settings{MaxConcurrent: 1, PerHost: 1}); err != nil {
		t.Fatal(err)
	}
	close(releases["https://a.example/one"])
	select {
	case got := <-started:
		t.Fatalf("started %s before active jobs drained below new cap", got)
	case <-time.After(80 * time.Millisecond):
	}
	close(releases["https://b.example/one"])
	if got := receiveStart(t, started); got != "https://c.example/one" {
		t.Fatalf("third start = %s", got)
	}
	cancel()
	<-done
}

func TestSchedulerPauseResumeWaitsForOldWorker(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetSettings(Settings{MaxConcurrent: 1, PerHost: 1}); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 2)
	var calls atomic.Int32
	m.siteRun = func(ctx context.Context, cfg site.Config) ([]string, error) {
		calls.Add(1)
		started <- struct{}{}
		if calls.Load() == 1 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return []string{"done"}, nil
	}
	job, _ := m.AddSite("https://a.example/video", t.TempDir(), false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first attempt did not start")
	}
	if _, err := m.Action(job.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Action(job.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, job.ID, Completed)
	if calls.Load() != 2 {
		t.Fatalf("job ran %d times, want two sequential attempts", calls.Load())
	}
}

func TestPausedAndCanceledQueuedJobsStayOutOfScheduler(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetSettings(Settings{MaxConcurrent: 1, PerHost: 1}); err != nil {
		t.Fatal(err)
	}
	started := make(chan string, 3)
	release := make(chan struct{})
	m.siteRun = func(ctx context.Context, cfg site.Config) ([]string, error) {
		started <- cfg.URL
		if cfg.URL == "https://a.example/one" {
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return nil, nil
	}
	a, _ := m.AddSite("https://a.example/one", t.TempDir(), false)
	b, _ := m.AddSite("https://b.example/one", t.TempDir(), false)
	c, _ := m.AddSite("https://c.example/one", t.TempDir(), false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	if got := receiveStart(t, started); got != a.URL {
		t.Fatalf("first start = %s", got)
	}
	if _, err := m.Action(b.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Action(c.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	close(release)
	waitForState(t, m, a.ID, Completed)
	select {
	case got := <-started:
		t.Fatalf("started paused or canceled job: %s", got)
	case <-time.After(80 * time.Millisecond):
	}
	if _, err := m.Action(b.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	if got := receiveStart(t, started); got != b.URL {
		t.Fatalf("resumed start = %s", got)
	}
	waitForState(t, m, b.ID, Completed)
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := reopened.Get(c.ID)
	if err != nil || stored.State != Canceled {
		t.Fatalf("canceled state after restart = %+v, %v", stored, err)
	}
}

func TestSchedulerSettingsAPIAndPersistence(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.GetSettings(); got != (Settings{MaxConcurrent: 4, PerHost: 2}) {
		t.Fatalf("defaults = %+v", got)
	}
	h := Handler(m, "secret")
	call := func(method, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/v1/settings", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret")
		response := httptest.NewRecorder()
		h.ServeHTTP(response, req)
		return response
	}
	if got := call(http.MethodPut, `{"max_concurrent":3,"per_host":1}`); got.Code != http.StatusOK {
		t.Fatalf("PUT settings = %d %s", got.Code, got.Body.String())
	}
	if got := call(http.MethodPut, `{"max_concurrent":0,"per_host":1}`); got.Code != http.StatusBadRequest {
		t.Fatalf("invalid settings = %d", got.Code)
	}
	if got := call(http.MethodPut, `{"max_concurrent":3,"per_host":1,"unknown":true}`); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown setting = %d", got.Code)
	}
	response := call(http.MethodGet, "")
	var settings Settings
	if err := json.Unmarshal(response.Body.Bytes(), &settings); err != nil || settings != (Settings{MaxConcurrent: 3, PerHost: 1}) {
		t.Fatalf("GET settings = %+v, %v", settings, err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.GetSettings() != settings {
		t.Fatalf("persistent settings = %+v", reopened.GetSettings())
	}
}

func TestJobHostsIncludeAllMetalinkMirrors(t *testing.T) {
	jobs := []Job{
		{Type: "file", URL: "https://A.EXAMPLE/file"},
		{Type: "ftp", URL: "ftp://a.example/file"},
		{Type: "site", URL: "https://a.example/video"},
	}
	for _, job := range jobs {
		if got := jobHosts(&job); !reflect.DeepEqual(got, []string{"a.example"}) {
			t.Fatalf("%s hosts = %v", job.Type, got)
		}
	}
	metal := Job{Type: "metalink", URL: "https://manifest.example/meta4", Metalink: []metalink.File{{Mirrors: []metalink.Mirror{{URL: "https://A.EXAMPLE/file"}, {URL: "https://b.example/file"}, {URL: "https://a.example/other"}}}}}
	if got := jobHosts(&metal); !reflect.DeepEqual(got, []string{"a.example", "b.example"}) {
		t.Fatalf("Metalink hosts = %v", got)
	}
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetSettings(Settings{MaxConcurrent: 2, PerHost: 1}); err != nil {
		t.Fatal(err)
	}
	metal.ID, metal.State = "metal", Running
	m.jobs[metal.ID] = &metal
	m.cancel[metal.ID] = func() {}
	queued := Job{ID: "queued", Type: "ftp", URL: "ftp://b.example/file", State: Queued, CreatedAt: time.Now()}
	m.jobs[queued.ID] = &queued
	if next, _ := m.nextEligibleLocked(""); next != nil {
		t.Fatalf("scheduled job sharing Metalink fallback host: %s", next.ID)
	}
}
