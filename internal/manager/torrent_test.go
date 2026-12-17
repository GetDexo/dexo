package manager

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/torrentadapter"
	"github.com/zeebo/bencode"
)

const testMagnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"

func selectionTorrentFile(t *testing.T) string {
	t.Helper()
	payload := bytes.Repeat([]byte("a"), 40<<10)
	const pieceSize = 16 << 10
	var hashes []byte
	for off := 0; off < len(payload); off += pieceSize {
		end := off + pieceSize
		if end > len(payload) {
			end = len(payload)
		}
		h := sha1.Sum(payload[off:end])
		hashes = append(hashes, h[:]...)
	}
	info, err := bencode.EncodeBytes(map[string]any{"name": "bundle", "piece length": pieceSize, "pieces": hashes,
		"files": []struct {
			Length int64    `bencode:"length"`
			Path   []string `bencode:"path"`
		}{
			{8 << 10, []string{"first.bin"}}, {16 << 10, []string{"middle.bin"}}, {16 << 10, []string{"last.bin"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	meta, err := bencode.EncodeBytes(struct {
		Info bencode.RawMessage `bencode:"info"`
	}{Info: info})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bundle.torrent")
	if err := os.WriteFile(path, meta, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCancelQueuedTorrentPreservesUnownedOutputDirectory(t *testing.T) {
	state, output := t.TempDir(), t.TempDir()
	m, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	job, err := m.AddTorrent(selectionTorrentFile(t), output)
	if err != nil {
		t.Fatal(err)
	}
	// The service has not run this job. A same-named directory therefore does
	// not belong to Dexo, even though the job ID is now visible to the user.
	foreign := filepath.Join(output, job.ID)
	if err := os.Mkdir(foreign, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(foreign, "keep.txt")
	if err := os.WriteFile(marker, []byte("user data"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Action(job.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "user data" {
		t.Fatalf("queued cancel removed unrelated output: %q, %v", data, err)
	}
	if _, err := os.Stat(torrentadapter.SnapshotPath(state, job.ID)); !os.IsNotExist(err) {
		t.Fatalf("queued cancel kept owned snapshot: %v", err)
	}
}

func TestLegacyTorrentRecoveryRequiresExactPathAndPersistsNewDestination(t *testing.T) {
	state, oldParent, newParent := t.TempDir(), t.TempDir(), t.TempDir()
	canonicalNewParent, err := filepath.EvalSymlinks(newParent)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	j, err := m.AddTorrent(selectionTorrentFile(t), oldParent)
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.jobs[j.ID].State = Failed
	m.jobs[j.ID].Error = "torrent resume output ownership cannot be verified"
	if err := m.saveLocked(); err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	m.mu.Unlock()
	if err := os.WriteFile(filepath.Join(state, "torrent", j.ID+".db"), []byte("legacy-db"), 0600); err != nil {
		t.Fatal(err)
	}
	oldRoot := filepath.Join(oldParent, j.ID)
	if err := os.Mkdir(oldRoot, 0700); err != nil {
		t.Fatal(err)
	}
	oldFile := filepath.Join(oldRoot, "partial")
	if err := os.WriteFile(oldFile, []byte("keep original"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RecoverLegacyTorrent(context.Background(), j.ID, filepath.Join(oldParent, "other"), newParent); err == nil {
		t.Fatal("accepted wrong legacy root")
	}
	if _, err := os.Stat(filepath.Join(newParent, j.ID)); !os.IsNotExist(err) {
		t.Fatalf("wrong path created destination: %v", err)
	}
	input := []byte(fmt.Sprintf(`{"legacy_root":%q,"destination_dir":%q}`, oldRoot, newParent))
	req := httptest.NewRequest(http.MethodPost, "/v1/jobs/"+j.ID+"/recover", bytes.NewReader(input))
	req.Header.Set("Authorization", "Bearer secret")
	res := httptest.NewRecorder()
	Handler(m, "secret").ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("recover API: %d %s", res.Code, res.Body.String())
	}
	got, err := m.Get(j.ID)
	if err != nil || got.Output != canonicalNewParent || got.State != Paused {
		t.Fatalf("recovered job = %+v, %v", got, err)
	}
	reopened, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := reopened.Get(j.ID)
	if err != nil || stored.Output != canonicalNewParent {
		t.Fatalf("persisted output = %+v, %v", stored, err)
	}
	for _, path := range []string{oldFile, filepath.Join(newParent, j.ID, "partial")} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != "keep original" {
			t.Fatalf("%s = %q, %v", path, data, err)
		}
	}
}

func TestTorrentSelectedQueuePersistsAcrossManagerRestart(t *testing.T) {
	state, output := t.TempDir(), t.TempDir()
	source := selectionTorrentFile(t)
	preview, err := torrentadapter.PreviewLocal(source)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"bundle/middle.bin"}
	j, err := m.AddTorrentSelected(source, output, want, preview.InfoHash)
	if err != nil {
		t.Fatal(err)
	}
	if j.TotalBytes != 16<<10 || len(j.SelectedFiles) != 1 || j.SelectedFiles[0] != want[0] {
		t.Fatalf("queued job: %+v", j)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	reopened.torrentRun = func(ctx context.Context, cfg torrentadapter.Config) ([]string, error) {
		if len(cfg.SelectedFiles) != 1 || cfg.SelectedFiles[0] != want[0] {
			t.Errorf("resume lost selection: %+v", cfg)
		}
		if _, err := os.Stat(torrentadapter.SnapshotPath(state, cfg.ID)); err != nil {
			t.Errorf("snapshot missing: %v", err)
		}
		cfg.OnProgress(16<<10, 16<<10)
		return []string{filepath.Join(output, cfg.ID, "bundle", "middle.bin")}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go reopened.Run(ctx)
	waitForState(t, reopened, j.ID, Completed)
	got, err := reopened.Get(j.ID)
	if err != nil || got.BytesDone != 16<<10 || got.TotalBytes != 16<<10 || len(got.SelectedFiles) != 1 {
		t.Fatalf("completed selection: %+v, %v", got, err)
	}
	got.SelectedFiles[0] = "changed"
	again, _ := reopened.Get(j.ID)
	if again.SelectedFiles[0] != want[0] {
		t.Fatal("job selection slice leaked through Get")
	}
}

func TestTorrentSelectedAPIValidationAndPreview(t *testing.T) {
	state, output := t.TempDir(), t.TempDir()
	source := selectionTorrentFile(t)
	m, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	h := Handler(m, "secret")
	previewRequest := httptest.NewRequest("GET", "/v1/torrent/files?source="+url.QueryEscape(source), nil)
	previewRequest.Header.Set("Authorization", "Bearer secret")
	previewResponse := httptest.NewRecorder()
	h.ServeHTTP(previewResponse, previewRequest)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview torrentadapter.Preview
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Files) != 3 {
		t.Fatalf("preview: %+v", preview)
	}
	for _, tc := range []struct {
		name, source, hash string
		files              []string
		status             int
	}{
		{"valid", source, preview.InfoHash, []string{"bundle/middle.bin"}, http.StatusCreated},
		{"stale hash", source, strings.Repeat("0", 40), []string{"bundle/middle.bin"}, http.StatusBadRequest},
		{"missing hash", source, "", []string{"bundle/middle.bin"}, http.StatusBadRequest},
		{"missing file", source, preview.InfoHash, []string{"bundle/absent.bin"}, http.StatusBadRequest},
		{"empty selection", source, preview.InfoHash, []string{}, http.StatusBadRequest},
		{"magnet", testMagnet, preview.InfoHash, []string{"bundle/middle.bin"}, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{"type": "torrent", "url": tc.source, "dir": output, "selected_files": tc.files, "info_hash": tc.hash})
			req := httptest.NewRequest("POST", "/v1/jobs", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer secret")
			res := httptest.NewRecorder()
			h.ServeHTTP(res, req)
			if res.Code != tc.status {
				t.Fatalf("status %d, body %s", res.Code, res.Body.String())
			}
		})
	}
}

func TestSelectedMagnetBindsPreviewSnapshotAndHash(t *testing.T) {
	state, output := t.TempDir(), t.TempDir()
	m, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	source := selectionTorrentFile(t)
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := torrentadapter.PreviewBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	const id = "abcdef123456"
	if err := os.MkdirAll(filepath.Dir(m.magnetPreviewPath(id)), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.magnetPreviewPath(id), data, 0600); err != nil {
		t.Fatal(err)
	}
	badMagnet := "magnet:?xt=urn:btih:" + strings.Repeat("0", 40)
	if _, err := m.addTorrentAt(badMagnet, output, "", nil, []string{"bundle/middle.bin"}, preview.InfoHash, id); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("wrong magnet hash: %v", err)
	}
	if _, err := os.Stat(m.magnetPreviewPath(id)); err != nil {
		t.Fatalf("failed queue consumed preview: %v", err)
	}
	goodMagnet := "magnet:?xt=urn:btih:" + preview.InfoHash
	if _, err := m.addTorrentAt(goodMagnet, output, "", nil, []string{"bundle/absent.bin"}, preview.InfoHash, id); err == nil {
		t.Fatal("unknown selected path accepted")
	}
	if _, err := m.addTorrentAt(goodMagnet, output, "", nil, []string{"bundle/middle.bin"}, preview.InfoHash, "bad"); err == nil {
		t.Fatal("invalid metadata ID accepted")
	}
}

func TestTorrentQueuePauseResumeAndProgress(t *testing.T) {
	state, output := t.TempDir(), t.TempDir()
	m, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	attempts := 0
	m.torrentRun = func(ctx context.Context, c torrentadapter.Config) ([]string, error) {
		if c.Source != testMagnet || c.Dir != output || c.StateDir != state {
			t.Errorf("config = %+v", c)
		}
		attempts++
		if attempts == 1 {
			c.OnProgress(25, 100)
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		c.OnProgress(100, 100)
		return []string{filepath.Join(output, c.ID, "file.bin")}, nil
	}
	j, err := m.AddTorrent(testMagnet, output)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("job did not start")
	}
	got, _ := m.Get(j.ID)
	if got.BytesDone != 25 || got.TotalBytes != 100 {
		t.Fatalf("progress = %+v", got)
	}
	if _, err := m.Action(j.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, j.ID, Paused)
	if _, err := m.Action(j.ID, "resume"); err != nil {
		t.Fatal(err)
	}
	waitForState(t, m, j.ID, Completed)
	got, _ = m.Get(j.ID)
	if got.Type != "torrent" || len(got.Files) != 1 || got.BytesDone != 100 {
		t.Fatalf("completed = %+v", got)
	}
	reopened, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := reopened.Get(j.ID)
	if stored.State != Completed || len(stored.Files) != 1 {
		t.Fatalf("persisted = %+v", stored)
	}
}

func TestTorrentSnapshotAndCancel(t *testing.T) {
	state, output := t.TempDir(), t.TempDir()
	m, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "sample.torrent")
	if err := os.WriteFile(source, []byte("metainfo"), 0600); err != nil {
		t.Fatal(err)
	}
	j, err := m.AddTorrent(source, output)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(torrentadapter.SnapshotPath(state, j.ID))
	if err != nil || string(data) != "metainfo" {
		t.Fatalf("snapshot = %q, %v", data, err)
	}
	if _, err := m.Action(j.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(torrentadapter.SnapshotPath(state, j.ID)); !os.IsNotExist(err) {
		t.Fatalf("snapshot remains: %v", err)
	}
}

func TestTorrentAPI(t *testing.T) {
	state, output := t.TempDir(), t.TempDir()
	m, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		url    string
		status int
	}{
		{testMagnet, http.StatusCreated},
		{"magnet:?dn=bad", http.StatusBadRequest},
	} {
		body, err := json.Marshal(map[string]string{"type": "torrent", "url": tc.url, "dir": output})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/v1/jobs", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer secret")
		res := httptest.NewRecorder()
		Handler(m, "secret").ServeHTTP(res, req)
		if res.Code != tc.status {
			t.Fatalf("status = %d, body = %s", res.Code, res.Body.String())
		}
		if tc.status == http.StatusCreated {
			var j Job
			if err := json.Unmarshal(res.Body.Bytes(), &j); err != nil {
				t.Fatal(err)
			}
			if j.Type != "torrent" || j.Output != output {
				t.Fatalf("job = %+v", j)
			}
		}
	}
}
