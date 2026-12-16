package manager

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
