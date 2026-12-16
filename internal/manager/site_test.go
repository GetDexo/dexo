package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/site"
)

func TestSiteJobPauseResumeAndPersistence(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	var attempts atomic.Int32
	m.siteRun = func(ctx context.Context, c site.Config) ([]string, error) {
		if c.URL != "https://example.com/watch" || c.Dir != dir || !c.Playlist {
			t.Errorf("unexpected site config: %+v", c)
		}
		if attempts.Add(1) == 1 {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return []string{filepath.Join(dir, "one.mp4"), filepath.Join(dir, "two.mp4")}, nil
	}
	j, err := m.AddSite("https://example.com/watch", dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if j.Type != "site" || j.Output != dir || !j.Playlist {
		t.Fatalf("new site job = %+v", j)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("site job did not start")
	}
	if _, err := m.Action(j.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, j.ID, Paused)
	if _, err := m.Action(j.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, j.ID, Completed)
	got, err := m.Get(j.ID)
	if err != nil || len(got.Files) != 2 || got.Files[0] != filepath.Join(dir, "one.mp4") {
		t.Fatalf("completed site job = %+v, %v", got, err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := reopened.Get(j.ID)
	if err != nil || stored.Type != "site" || len(stored.Files) != 2 {
		t.Fatalf("stored site job = %+v, %v", stored, err)
	}
}

func TestSiteJobReportsMissingYtDlp(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	j, err := m.AddSite("https://example.com/watch", dir, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, j.ID, Failed)
	got, err := m.Get(j.ID)
	if err != nil || !strings.Contains(got.Error, "yt-dlp is not installed") {
		t.Fatalf("failed job = %+v, %v", got, err)
	}
}

func TestPostSiteJobThroughAPI(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	input, err := json.Marshal(map[string]any{"type": "site", "url": "https://example.com/watch", "dir": dir, "playlist": true})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/v1/jobs", bytes.NewReader(input))
	req.Header.Set("Authorization", "Bearer secret")
	res := httptest.NewRecorder()
	Handler(m, "secret").ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", res.Code, res.Body.String())
	}
	var j Job
	if err := json.Unmarshal(res.Body.Bytes(), &j); err != nil {
		t.Fatal(err)
	}
	if j.Type != "site" || !j.Playlist {
		t.Fatalf("API job = %+v", j)
	}
}
