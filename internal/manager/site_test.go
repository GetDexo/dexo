package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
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
	lateProgress := make(chan struct{})
	var attempts atomic.Int32
	m.siteRun = func(ctx context.Context, c site.Config) ([]string, error) {
		if c.URL != "https://example.com/watch" || c.Dir != dir || !c.Playlist || c.Format != "18" || c.AudioFormat != "mp3" || c.SubtitleLang != "en-US" || c.SubtitleFormat != "srt" || !c.AutoSubtitles {
			t.Errorf("unexpected site config: %+v", c)
		}
		if attempts.Add(1) == 1 {
			c.OnProgress(site.Progress{Done: 25, Total: 100})
			close(started)
			<-ctx.Done()
			c.OnProgress(site.Progress{Done: 99, Total: 100}) // A late callback must not update a paused job.
			close(lateProgress)
			return nil, ctx.Err()
		}
		c.OnProgress(site.Progress{Done: 100, Total: 100})
		return []string{filepath.Join(dir, "one.mp4"), filepath.Join(dir, "two.mp4")}, nil
	}
	j, err := m.addSiteWithSubtitlesAt("https://example.com/watch", dir, true, "18", "mp3", "en-US", "srt", true, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if j.Type != "site" || j.Output != dir || !j.Playlist || j.Format != "18" || j.AudioFormat != "mp3" || j.SubtitleLang != "en-US" || j.SubtitleFormat != "srt" || !j.AutoSubtitles {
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
	progress, err := m.Get(j.ID)
	if err != nil || progress.BytesDone != 25 || progress.TotalBytes != 100 {
		t.Fatalf("live progress = %+v, %v", progress, err)
	}
	if _, err := m.Action(j.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, j.ID, Paused)
	select {
	case <-lateProgress:
	case <-time.After(3 * time.Second):
		t.Fatal("site callback did not finish")
	}
	paused, err := m.Get(j.ID)
	if err != nil || paused.BytesDone != 25 {
		t.Fatalf("paused progress = %+v, %v", paused, err)
	}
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
	if err != nil || stored.Type != "site" || stored.Format != "18" || stored.AudioFormat != "mp3" || stored.SubtitleLang != "en-US" || stored.SubtitleFormat != "srt" || !stored.AutoSubtitles || len(stored.Files) != 2 {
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

func TestAudioSiteJobReportsMissingFFmpegInQueue(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte("#!/bin/sh\necho unexpected-extractor-run >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	j, err := m.addSiteWithOptionsAt("https://example.com/watch", dir, false, "", "mp3", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, j.ID, Failed)
	got, err := m.Get(j.ID)
	if err != nil || !strings.Contains(got.Error, "ffmpeg and ffprobe") || strings.Contains(got.Error, "unexpected-extractor-run") {
		t.Fatalf("failed audio job = %+v, %v", got, err)
	}
}

func TestSiteJobFailsWhenExtractorProducesNoFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	job, err := m.AddSite("https://example.com/empty-playlist", dir, true)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, job.ID, Failed)
	got, err := m.Get(job.ID)
	if err != nil || !strings.Contains(got.Error, "no downloaded files") || len(got.Files) != 0 {
		t.Fatalf("empty site result = %+v, %v", got, err)
	}
}

func TestPostSiteJobThroughAPI(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	input, err := json.Marshal(map[string]any{"type": "site", "url": "https://example.com/watch", "dir": dir, "playlist": true, "format": "18", "audio_format": "mp3", "subtitle_lang": "en-US", "subtitle_format": "srt", "auto_subtitles": true, "cookies_from_browser": "firefox"})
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
	if j.Type != "site" || !j.Playlist || j.Format != "18" || j.AudioFormat != "mp3" || j.SubtitleLang != "en-US" || j.SubtitleFormat != "srt" || !j.AutoSubtitles || j.CookieBrowser != "firefox" {
		t.Fatalf("API job = %+v", j)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := reopened.Get(j.ID)
	if err != nil || stored.Format != "18" || stored.AudioFormat != "mp3" || stored.SubtitleLang != "en-US" || stored.SubtitleFormat != "srt" || !stored.AutoSubtitles || stored.CookieBrowser != "firefox" {
		t.Fatalf("stored site format = %+v, %v", stored, err)
	}
}

func TestSiteBrowserCookiesDispatchAfterRestart(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	job, err := m.addSiteWithBrowserAt("https://example.com/watch", dir, false, "", "", "", "", false, false, "chrome", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(chan string, 1)
	reopened.siteRun = func(_ context.Context, config site.Config) ([]string, error) {
		seen <- config.CookieBrowser
		return []string{filepath.Join(dir, "video.mp4")}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go reopened.Run(ctx)
	waitForState(t, reopened, job.ID, Completed)
	select {
	case got := <-seen:
		if got != "chrome" {
			t.Fatalf("dispatched browser = %q", got)
		}
	default:
		t.Fatal("site runner was not called")
	}
	data, err := os.ReadFile(filepath.Join(dir, "jobs.json"))
	if err != nil || !bytes.Contains(data, []byte(`"cookies_from_browser": "chrome"`)) {
		t.Fatalf("stored browser selection = %q, %v", data, err)
	}
}

func TestSiteBrowserCookiesRejectOtherJobTypesAndSelectors(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"type":"file","url":"https://example.com/file","output":"file.bin","cookies_from_browser":"chrome"}`,
		`{"type":"site","url":"https://example.com/watch","dir":".","cookies_from_browser":"chrome:Profile 1"}`,
	} {
		req := httptest.NewRequest("POST", "/v1/jobs", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret")
		res := httptest.NewRecorder()
		Handler(m, "secret").ServeHTTP(res, req)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("accepted %s: %d %s", body, res.Code, res.Body.String())
		}
	}
}

func TestAudioFormatRejectsUnsupportedJobs(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/v1/jobs", strings.NewReader(`{"type":"file","url":"https://example.com/archive.zip","output":"/tmp/archive.zip","audio_format":"mp3"}`))
	req.Header.Set("Authorization", "Bearer secret")
	res := httptest.NewRecorder()
	Handler(m, "secret").ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "site jobs only") {
		t.Fatalf("status = %d: %s", res.Code, res.Body.String())
	}
}

func TestSubtitleOptionsRejectInvalidJobs(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"type":"file","url":"https://example.com/archive.zip","output":"/tmp/archive.zip","subtitle_lang":"en"}`,
		`{"type":"site","url":"https://example.com/watch","dir":".","subtitle_format":"srt"}`,
		`{"type":"site","url":"https://example.com/watch","dir":".","subtitle_lang":"en,ja"}`,
	} {
		req := httptest.NewRequest("POST", "/v1/jobs", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret")
		res := httptest.NewRecorder()
		Handler(m, "secret").ServeHTTP(res, req)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("body %s: status = %d: %s", body, res.Code, res.Body.String())
		}
	}
}

func TestMetadataOnlyJobCompletesAndPersists(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "result.info.json")
	m.siteRun = func(_ context.Context, c site.Config) ([]string, error) {
		if !c.MetadataOnly || c.Format != "" || c.AudioFormat != "" || c.Playlist {
			t.Errorf("metadata config = %+v", c)
		}
		return []string{output}, nil
	}
	j, err := m.addSiteWithMetadataAt("https://example.com/watch", dir, false, "", "", "", "", false, true, "", nil)
	if err != nil || !j.MetadataOnly {
		t.Fatalf("metadata job = %+v, %v", j, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, j.ID, Completed)
	got, err := m.Get(j.ID)
	if err != nil || len(got.Files) != 1 || got.Files[0] != output {
		t.Fatalf("completed metadata = %+v, %v", got, err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := reopened.Get(j.ID)
	if err != nil || !stored.MetadataOnly || len(stored.Files) != 1 || stored.Files[0] != output {
		t.Fatalf("stored metadata = %+v, %v", stored, err)
	}
}

func TestMetadataOnlyAPIValidation(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler(m, "secret")
	for _, tc := range []struct {
		body string
		code int
	}{
		{`{"type":"site","url":"https://example.com/watch","dir":".","metadata_only":true}`, http.StatusCreated},
		{`{"type":"site","url":"https://example.com/watch","dir":".","metadata_only":true,"format":"18"}`, http.StatusBadRequest},
		{`{"type":"file","url":"https://example.com/archive.zip","output":"file.zip","metadata_only":true}`, http.StatusBadRequest},
	} {
		req := httptest.NewRequest("POST", "/v1/jobs", strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer secret")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tc.code {
			t.Fatalf("body %s: status = %d, want %d: %s", tc.body, res.Code, tc.code, res.Body.String())
		}
		if tc.code == http.StatusCreated {
			var job Job
			if err := json.Unmarshal(res.Body.Bytes(), &job); err != nil || !job.MetadataOnly {
				t.Fatalf("API metadata job = %+v, %v", job, err)
			}
		}
	}
}

func TestFormatDiscoveryRequiresAuth(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/v1/site/formats?url=https%3A%2F%2Fexample.com%2Fwatch", nil)
	res := httptest.NewRecorder()
	Handler(m, "secret").ServeHTTP(res, req)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", res.Code)
	}
}

func TestFormatDiscoveryReturnsTable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test fixture")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte("#!/bin/sh\nprintf '%s\\n' 'ID EXT RESOLUTION' '18 mp4 360p'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/v1/site/formats?url=https%3A%2F%2Fexample.com%2Fwatch", nil)
	req.Header.Set("Authorization", "Bearer secret")
	res := httptest.NewRecorder()
	Handler(m, "secret").ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", res.Code, res.Body.String())
	}
	var result struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || !strings.Contains(result.Text, "18 mp4 360p") {
		t.Fatalf("format result = %+v, %v", result, err)
	}
}
