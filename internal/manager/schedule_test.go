package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/site"
)

func TestNotBeforeValidationAndUTCNormalization(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	for _, raw := range []string{"yesterday", "2026-12-16T11:59:59Z", "2027-12-17T12:00:00Z"} {
		if _, err := parseNotBefore(raw, now); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	if at, err := parseNotBefore("", now); err != nil || at != nil {
		t.Fatalf("empty = %v, %v", at, err)
	}
	at, err := parseNotBefore("2026-12-16T18:00:01+05:30", now)
	if err != nil || at.Location() != time.UTC || at.Format(time.RFC3339) != "2026-12-16T12:30:01Z" {
		t.Fatalf("normalized = %v, %v", at, err)
	}
}

func TestScheduledJobsRespectClockAndState(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	a := now.Add(time.Hour)
	b := now.Add(2 * time.Hour)
	first, err := m.addSiteWithFormatAt("https://a.example/first", t.TempDir(), false, "", "", &a)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.addSiteWithFormatAt("https://b.example/second", t.TempDir(), false, "", "", &b)
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	if job, _ := m.nextEligibleLockedAt("", now); job != nil {
		t.Fatalf("early job = %+v", job)
	}
	if due, ok := m.nextDueLocked(now); !ok || !due.Equal(a) {
		t.Fatalf("next due = %v, %v", due, ok)
	}
	if job, _ := m.nextEligibleLockedAt("", a); job == nil || job.ID != first.ID {
		t.Fatalf("first due job = %+v", job)
	}
	m.mu.Unlock()
	if _, err := m.Action(first.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	if due, ok := m.nextDueLocked(now); !ok || !due.Equal(b) {
		t.Fatalf("paused next due = %v, %v", due, ok)
	}
	m.mu.Unlock()
	if _, err := m.Action(first.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Action(second.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	if due, ok := m.nextDueLocked(now); !ok || !due.Equal(a) {
		t.Fatalf("resumed next due = %v, %v", due, ok)
	}
	m.mu.Unlock()
}

func TestScheduledStartPersistsAndWakesWithoutQueueEvents(t *testing.T) {
	state, output := t.TempDir(), t.TempDir()
	m, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().UTC().Add(450 * time.Millisecond)
	job, err := m.addSiteWithFormatAt("https://a.example/video", output, false, "", "", &due)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := reopened.Get(job.ID)
	if got.NotBefore == nil || !got.NotBefore.Equal(due) {
		t.Fatalf("stored schedule = %+v", got.NotBefore)
	}
	started := make(chan time.Time, 1)
	reopened.siteRun = func(ctx context.Context, cfg site.Config) ([]string, error) {
		started <- time.Now()
		return []string{filepath.Join(output, "video.mp4")}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { reopened.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	select {
	case at := <-started:
		t.Fatalf("started early at %s", at)
	case <-time.After(100 * time.Millisecond):
	}
	select {
	case at := <-started:
		if at.Before(due) {
			t.Fatalf("started %s before %s", at, due)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("scheduled timer did not wake the queue")
	}
	waitForState(t, reopened, job.ID, Completed)
}

func TestScheduledPauseThenResumeAfterDue(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().UTC().Add(180 * time.Millisecond)
	job, err := m.addSiteWithFormatAt("https://a.example/video", t.TempDir(), false, "", "", &due)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	m.siteRun = func(ctx context.Context, cfg site.Config) ([]string, error) { started <- struct{}{}; return nil, nil }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	if _, err := m.Action(job.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
		t.Fatal("paused job started")
	case <-time.After(300 * time.Millisecond):
	}
	if _, err := m.Action(job.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("resumed due job did not start")
	}
	waitForState(t, m, job.ID, Completed)
}

func TestScheduledStartAPI(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := Handler(m, "secret")
	due := time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339)
	for _, tc := range []struct {
		at     string
		status int
	}{{due, http.StatusCreated}, {"2025-01-01T00:00:00Z", http.StatusBadRequest}, {"bad", http.StatusBadRequest}} {
		body, err := json.Marshal(map[string]any{"type": "site", "url": "https://example.com/video", "dir": t.TempDir(), "category": "Work", "not_before": tc.at})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/v1/jobs", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret")
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		if res.Code != tc.status {
			t.Fatalf("status = %d, body = %s", res.Code, res.Body.String())
		}
		if tc.status == http.StatusCreated {
			var job Job
			if err := json.Unmarshal(res.Body.Bytes(), &job); err != nil {
				t.Fatal(err)
			}
			if job.NotBefore == nil || job.NotBefore.Format(time.RFC3339) != due || job.Category != "Work" {
				t.Fatalf("API schedule/category = %+v", job)
			}
		} else if !strings.Contains(res.Body.String(), "not_before") {
			t.Fatalf("validation = %s", res.Body.String())
		}
	}
}
