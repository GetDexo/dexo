package bridge

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func frame(data []byte) []byte {
	buf := make([]byte, 4+len(data))
	binary.LittleEndian.PutUint32(buf[:4], uint32(len(data)))
	copy(buf[4:], data)
	return buf
}

func TestNativeFrameAndPing(t *testing.T) {
	var output bytes.Buffer
	if err := Run(context.Background(), bytes.NewReader(frame([]byte(`{"type":"ping"}`))), &output, Config{}); err != nil {
		t.Fatal(err)
	}
	message, err := readFrame(&output)
	if err != nil {
		t.Fatal(err)
	}
	var reply Reply
	if err := json.Unmarshal(message, &reply); err != nil || !reply.OK {
		t.Fatalf("reply = %+v, error = %v", reply, err)
	}
	oversized := make([]byte, 4)
	binary.LittleEndian.PutUint32(oversized, MaxMessageSize+1)
	if _, err := readFrame(bytes.NewReader(oversized)); err == nil {
		t.Fatal("oversized frame accepted")
	}
}

func TestEnqueueUsesLocalServiceAndSafeOutput(t *testing.T) {
	state := t.TempDir()
	downloads := filepath.Join(t.TempDir(), "Downloads")
	var gotOutput string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.Host != "127.0.0.1:39009" || r.URL.Path != "/v1/jobs" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Error("missing token")
		}
		var body struct {
			Type   string `json:"type"`
			URL    string `json:"url"`
			Output string `json:"output"`
			Parts  int    `json:"parts"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Type != "file" || body.URL != "https://example.com/a%3Cb%3E.zip" || body.Parts != 4 {
			t.Errorf("body = %+v", body)
		}
		gotOutput = body.Output
		response, _ := json.Marshal(map[string]string{"id": "abcdef123456", "state": "queued", "output": body.Output})
		return &http.Response{StatusCode: 201, Body: io.NopCloser(bytes.NewReader(response)), Header: make(http.Header)}, nil
	})}
	reply := Handle(context.Background(), Config{StateDir: state, DownloadDir: downloads, Client: client}, Message{Type: "enqueue", URL: "https://example.com/a%3Cb%3E.zip"})
	if !reply.OK || reply.JobID != "abcdef123456" {
		t.Fatalf("reply = %+v", reply)
	}
	if filepath.Dir(gotOutput) != downloads || strings.ContainsAny(filepath.Base(gotOutput), "<>") || !strings.HasSuffix(gotOutput, ".zip") {
		t.Fatalf("unsafe output: %s", gotOutput)
	}
	if _, err := os.Stat(filepath.Join(state, "token")); err != nil {
		t.Fatal(err)
	}
}

func TestEnqueueFTPLinksUseExistingProtocolJobs(t *testing.T) {
	for _, scheme := range []string{"ftp", "ftps", "ftpes"} {
		t.Run(scheme, func(t *testing.T) {
			url := scheme + "://example.com/pub/archive.tar.gz"
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				var body struct {
					Type   string `json:"type"`
					URL    string `json:"url"`
					Output string `json:"output"`
					Parts  int    `json:"parts"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.Type != scheme || body.URL != url || body.Parts != 1 || !strings.HasPrefix(filepath.Base(body.Output), "archive.tar-dexo-") || !strings.HasSuffix(body.Output, ".gz") {
					t.Errorf("FTP queue body = %+v", body)
				}
				return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"id":"abcdef123456","state":"queued"}`)), Header: make(http.Header)}, nil
			})}
			reply := Handle(context.Background(), Config{StateDir: t.TempDir(), DownloadDir: t.TempDir(), Client: client}, Message{Type: "enqueue", URL: url})
			if !reply.OK || reply.JobID != "abcdef123456" {
				t.Fatalf("FTP reply = %+v", reply)
			}
		})
	}
	for _, bad := range []string{"ftp://user:secret@example.com/a", "ftps://example.com/dir/", "ftpes://example.com/a?q=1", "ftp://example.com/a#part"} {
		if got := Handle(context.Background(), Config{}, Message{Type: "enqueue", URL: bad}); got.OK {
			t.Fatalf("accepted invalid FTP URL %q", bad)
		}
	}
	if got := Handle(context.Background(), Config{}, Message{Type: "enqueue_site", URL: "ftp://example.com/a"}); got.OK {
		t.Fatal("accepted FTP link as a site-media job")
	}
}

func TestEnqueueSiteUsesSharedSiteQueue(t *testing.T) {
	state := t.TempDir()
	downloads := filepath.Join(t.TempDir(), "Downloads")
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.Path != "/v1/jobs" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		var body struct {
			Type     string `json:"type"`
			URL      string `json:"url"`
			Dir      string `json:"dir"`
			Playlist bool   `json:"playlist"`
			Output   string `json:"output"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Type != "site" || body.URL != "https://example.com/watch?v=1" || body.Dir != downloads || body.Playlist || body.Output != "" {
			t.Errorf("site payload = %+v", body)
		}
		response, _ := json.Marshal(map[string]string{"id": "abcdef123456", "state": "queued", "output": downloads})
		return &http.Response{StatusCode: 201, Body: io.NopCloser(bytes.NewReader(response)), Header: make(http.Header)}, nil
	})}
	reply := Handle(context.Background(), Config{StateDir: state, DownloadDir: downloads, Client: client, CheckSiteTool: func() error { return nil }}, Message{Type: "enqueue_site", URL: "https://example.com/watch?v=1"})
	if !reply.OK || reply.JobID != "abcdef123456" || reply.Output != downloads {
		t.Fatalf("site reply = %+v", reply)
	}
	missing := Handle(context.Background(), Config{StateDir: state, DownloadDir: downloads, Client: client, CheckSiteTool: func() error { return errors.New("not found") }}, Message{Type: "enqueue_site", URL: "https://example.com/watch"})
	if missing.OK || !strings.Contains(missing.Error, "yt-dlp") {
		t.Fatalf("missing yt-dlp reply = %+v", missing)
	}
}

func TestEnqueueMagnetUsesSharedTorrentQueue(t *testing.T) {
	const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Dexo"
	downloads := filepath.Join(t.TempDir(), "Downloads")
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Type   string `json:"type"`
			URL    string `json:"url"`
			Dir    string `json:"dir"`
			Output string `json:"output"`
		}
		if r.Method != "POST" || r.URL.Path != "/v1/jobs" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Type != "torrent" || body.URL != magnet || body.Dir != downloads || body.Output != "" {
			t.Errorf("torrent payload = %+v", body)
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"id":"abcdef123456","state":"queued"}`)), Header: make(http.Header)}, nil
	})}
	reply := Handle(context.Background(), Config{StateDir: t.TempDir(), DownloadDir: downloads, Client: client}, Message{Type: "enqueue_torrent", URL: magnet})
	if !reply.OK || reply.JobID != "abcdef123456" {
		t.Fatalf("torrent reply = %+v", reply)
	}
	for _, bad := range []string{"magnet:?dn=missing-hash", "magnet:?xt=urn:btih:bogus", "https://example.com/file"} {
		if got := Handle(context.Background(), Config{}, Message{Type: "enqueue_torrent", URL: bad}); got.OK {
			t.Fatalf("accepted invalid magnet %q", bad)
		}
	}
}

func TestRejectsUnsafeMessage(t *testing.T) {
	for _, url := range []string{"file:///etc/passwd", "https://user:pass@example.com/x", "javascript:alert(1)", "https://"} {
		reply := Handle(context.Background(), Config{}, Message{Type: "enqueue", URL: url})
		if reply.OK {
			t.Fatalf("accepted %q", url)
		}
	}
	if reply := Handle(context.Background(), Config{}, Message{Type: "status", ID: "../../secret"}); reply.OK {
		t.Fatal("accepted unsafe ID")
	}
}

func TestNativeFramesEnqueueStatusAndRejectedQueue(t *testing.T) {
	const jobID = "abcdef123456"
	var posts, statuses int
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Error("missing service token")
		}
		var body string
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/jobs":
			posts++
			var request struct {
				Type string `json:"type"`
				URL  string `json:"url"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			if request.Type != "file" || request.URL != "https://example.com/archive.zip" {
				t.Errorf("unexpected queue body: %+v", request)
			}
			if posts == 1 {
				body = `{"id":"abcdef123456","state":"queued"}`
			} else {
				// A successful HTTP status without a valid job is not a confirmed handoff.
				body = `{"id":"","state":"queued"}`
			}
		case r.Method == "GET" && r.URL.Path == "/v1/jobs/"+jobID:
			statuses++
			if statuses == 1 {
				body = `{"id":"abcdef123456","state":"running"}`
			} else {
				body = `{"id":"000000000000","state":"running"}`
			}
		default:
			t.Errorf("unexpected service request: %s %s", r.Method, r.URL)
			body = `{}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}

	var input, output bytes.Buffer
	for _, message := range []string{
		`{"type":"enqueue","url":"https://example.com/archive.zip"}`,
		`{"type":"status","id":"abcdef123456"}`,
		`{"type":"enqueue","url":"https://example.com/archive.zip"}`,
		`{"type":"status","id":"abcdef123456"}`,
	} {
		input.Write(frame([]byte(message)))
	}
	if err := Run(context.Background(), &input, &output, Config{
		StateDir: t.TempDir(), DownloadDir: t.TempDir(), Client: client,
	}); err != nil {
		t.Fatal(err)
	}
	for index, expected := range []struct {
		ok, state string
	}{
		{"true", "queued"}, {"true", "running"}, {"false", ""}, {"false", ""},
	} {
		message, err := readFrame(&output)
		if err != nil {
			t.Fatal(err)
		}
		var reply Reply
		if err := json.Unmarshal(message, &reply); err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(reply.OK) != expected.ok || reply.State != expected.state {
			t.Fatalf("reply %d = %+v", index, reply)
		}
		if index >= 2 && reply.Error == "" {
			t.Fatal("malformed service response was not explained")
		}
	}
	if output.Len() != 0 {
		t.Fatal("unexpected extra native message")
	}
}
