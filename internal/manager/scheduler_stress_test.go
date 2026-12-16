package manager

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/site"
)

func TestOpenDoesNotRewriteUnchangedQueue(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		if _, err := m.AddSite(fmt.Sprintf("https://host-%02d.example/video", i), dir, false); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "jobs.json")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(reopened.List(true)); got != 30 {
		t.Fatalf("reopened jobs = %d", got)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Fatal("opening an unchanged queue rewrote its durable snapshot")
	}
}

// Exercises scheduler state transitions against a queue large enough to make
// host rotation and repeated durable snapshots observable.
func TestLargeMixedHostQueueSurvivesControlsAndRestart(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetSettings(Settings{MaxConcurrent: 6, PerHost: 1}); err != nil {
		t.Fatal(err)
	}
	const count = 120
	jobs := make([]Job, 0, count)
	idsByURL := make(map[string]string, count)
	for i := 0; i < count; i++ {
		job, err := m.AddSite(fmt.Sprintf("https://host-%02d.example/video-%03d", i%12, i), dir, false)
		if err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, job)
		idsByURL[job.URL] = job.ID
	}
	paused, canceled := jobs[100], jobs[101]
	if _, err := m.Action(paused.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Action(canceled.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	started := make(chan string, count)
	m.siteRun = func(ctx context.Context, cfg site.Config) ([]string, error) {
		started <- cfg.URL
		<-ctx.Done()
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	firstHosts := map[string]bool{}
	firstURLs := make([]string, 0, 6)
	for i := 0; i < 6; i++ {
		select {
		case u := <-started:
			firstURLs = append(firstURLs, u)
			firstHosts[u[:len("https://host-00.example")]] = true
		case <-time.After(5 * time.Second):
			t.Fatal("scheduler did not fill six slots")
		}
	}
	if len(firstHosts) != 6 {
		t.Fatalf("per-host=1 started duplicate hosts: %v", firstHosts)
	}
	activePaused, activeCanceled := idsByURL[firstURLs[0]], idsByURL[firstURLs[1]]
	if _, err := m.Action(activePaused, "pause"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Action(activeCanceled, "cancel"); err != nil {
		t.Fatal(err)
	}
	updated := Settings{MaxConcurrent: 8, PerHost: 2}
	if err := m.SetSettings(updated); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("settings update did not fill new slots")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("scheduler deadlocked while draining canceled workers")
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.GetSettings(); got != updated {
		t.Fatalf("settings after restart = %+v", got)
	}
	if got := reopened.List(true); len(got) != count {
		t.Fatalf("jobs after restart = %d, want %d", len(got), count)
	}
	for _, original := range jobs {
		job, err := reopened.Get(original.ID)
		if err != nil {
			t.Fatal(err)
		}
		want := Queued
		if original.ID == paused.ID || original.ID == activePaused {
			want = Paused
		}
		if original.ID == canceled.ID || original.ID == activeCanceled {
			want = Canceled
		}
		if job.State != want {
			t.Fatalf("job %s after restart = %s, want %s", job.ID, job.State, want)
		}
	}
	if _, err := reopened.Action(paused.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Action(activePaused, "resume"); err != nil {
		t.Fatal(err)
	}
	reopened.siteRun = func(context.Context, site.Config) ([]string, error) { return nil, nil }
	finishCtx, finishCancel := context.WithCancel(context.Background())
	finishDone := make(chan struct{})
	go func() { reopened.Run(finishCtx); close(finishDone) }()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		allDone := true
		for _, job := range reopened.List(true) {
			if job.ID != canceled.ID && job.ID != activeCanceled && job.State != Completed {
				allDone = false
				break
			}
		}
		if allDone {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	finishCancel()
	select {
	case <-finishDone:
	case <-time.After(10 * time.Second):
		t.Fatal("scheduler did not stop after queue completed")
	}
	for _, original := range jobs {
		job, err := reopened.Get(original.ID)
		if err != nil {
			t.Fatal(err)
		}
		want := Completed
		if original.ID == canceled.ID || original.ID == activeCanceled {
			want = Canceled
		}
		if job.State != want {
			t.Fatalf("job %s final state = %s, want %s", job.ID, job.State, want)
		}
	}
}
