package manager

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGlobalBandwidthLimitSharedAcrossFileAndMetalinkJobs(t *testing.T) {
	dir := t.TempDir()
	manifest := `<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="meta.bin"><size>1024</size><url>https://meta-data.example/file</url></file></metalink>`
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "manifest.example" {
			return metalinkResponse(200, manifest), nil
		}
		return &http.Response{StatusCode: 200, Status: "200 OK", Header: make(http.Header), ContentLength: 1024, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", 1024)))}, nil
	})}
	settings := Settings{MaxConcurrent: 2, PerHost: 1, GlobalBandwidthLimit: 1024}
	if err := m.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	file, err := m.Add("https://direct.example/file", filepath.Join(dir, "direct.bin"), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "metal"), 0700); err != nil {
		t.Fatal(err)
	}
	metal, err := m.AddMetalink(context.Background(), "https://manifest.example/file.meta4", filepath.Join(dir, "metal"), 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := time.Now()
	go m.Run(ctx)
	waitForState(t, m, file.ID, Completed)
	waitForState(t, m, metal.ID, Completed)
	if elapsed := time.Since(start); elapsed < 1200*time.Millisecond {
		t.Fatalf("2048 bytes across two jobs exceeded aggregate 1024 B/s cap: %s", elapsed)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "direct.bin")); err != nil || len(data) != 1024 {
		t.Fatalf("direct output: %d bytes, %v", len(data), err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "metal", "meta.bin")); err != nil || len(data) != 1024 {
		t.Fatalf("Metalink output: %d bytes, %v", len(data), err)
	}
}

func TestGlobalBandwidthSettingsPersistAndUpdateActiveLimiter(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	limiter := m.globalLimiter
	for _, rate := range []int64{1024, 0, 2048} {
		s := Settings{MaxConcurrent: 3, PerHost: 1, GlobalBandwidthLimit: rate}
		if err := m.SetSettings(s); err != nil {
			t.Fatal(err)
		}
		if m.globalLimiter != limiter {
			t.Fatal("active limiter was replaced")
		}
		if got := m.GetSettings(); got != s {
			t.Fatalf("settings = %+v, want %+v", got, s)
		}
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.GetSettings().GlobalBandwidthLimit; got != 2048 {
		t.Fatalf("persisted rate = %d", got)
	}
	if err := m.SetSettings(Settings{MaxConcurrent: 3, PerHost: 1, GlobalBandwidthLimit: -1}); err == nil {
		t.Fatal("negative rate accepted")
	}
	h := Handler(m, "secret")
	req := httptest.NewRequest(http.MethodPut, "/v1/settings", strings.NewReader(`{"max_concurrent":2,"per_host":1,"global_bandwidth_limit":4096}`))
	req.Header.Set("Authorization", "Bearer secret")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, req)
	if response.Code != http.StatusOK || m.GetSettings().GlobalBandwidthLimit != 4096 {
		t.Fatalf("settings API = %d %s", response.Code, response.Body.String())
	}
}

func TestBandwidthLimitAPIAndPersistence(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := Handler(m, "secret")
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/jobs", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret")
		recorder := httptest.NewRecorder()
		h.ServeHTTP(recorder, req)
		return recorder
	}
	body := fmt.Sprintf(`{"type":"file","url":"https://example.com/file","output":%q,"bandwidth_limit":2048}`, filepath.Join(dir, "file"))
	recorder := post(body)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("add limited file: %d %s", recorder.Code, recorder.Body.String())
	}
	var job Job
	if err := json.Unmarshal(recorder.Body.Bytes(), &job); err != nil || job.BandwidthLimit != 2048 {
		t.Fatalf("response = %+v, %v", job, err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := reopened.Get(job.ID)
	if err != nil || stored.BandwidthLimit != 2048 {
		t.Fatalf("stored limit = %d, %v", stored.BandwidthLimit, err)
	}
	negative := strings.Replace(body, "2048", "-1", 1)
	if got := post(negative); got.Code != http.StatusBadRequest {
		t.Fatalf("negative limit status = %d", got.Code)
	}
	if got := post(`{"type":"site","url":"https://example.com/video","bandwidth_limit":2048}`); got.Code != http.StatusBadRequest {
		t.Fatalf("site limit status = %d", got.Code)
	}
}

func TestMetalinkStoresBandwidthLimit(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return metalinkResponse(200, `<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="file"><size>3</size><url>https://mirror.example/file</url></file></metalink>`), nil
	})}
	job, err := m.AddMetalinkWithLimit(context.Background(), "https://example.com/file.meta4", dir, 2, 1024)
	if err != nil || job.BandwidthLimit != 1024 {
		t.Fatalf("limited Metalink = %+v, %v", job, err)
	}
}

func TestMetalinkFilesShareOneBandwidthLimit(t *testing.T) {
	dir := t.TempDir()
	manifest := `<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="first"><size>512</size><url>https://mirror.example/first</url></file><file name="second"><size>512</size><url>https://mirror.example/second</url></file></metalink>`
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "manifest.example" {
			return metalinkResponse(200, manifest), nil
		}
		return &http.Response{StatusCode: 200, Status: "200 OK", Header: make(http.Header), ContentLength: 512, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", 512)))}, nil
	})}
	job, err := m.AddMetalinkWithLimit(context.Background(), "https://manifest.example/file.meta4", dir, 1, 1024)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := time.Now()
	go m.Run(ctx)
	waitForState(t, m, job.ID, Completed)
	if elapsed := time.Since(start); elapsed < 600*time.Millisecond {
		t.Fatalf("Metalink files exceeded shared limit: completed in %s", elapsed)
	}
}
