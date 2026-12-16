package manager

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/torrentadapter"
)

const testMagnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"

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
