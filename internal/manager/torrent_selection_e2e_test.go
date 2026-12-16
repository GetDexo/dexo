package manager

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/torrentadapter"
	"github.com/cenkalti/rain/v2/torrent"
	"github.com/zeebo/bencode"
)

func TestSelectedTorrentQueueRestartDownloadsOnlyWantedFile(t *testing.T) {
	runSelectedTorrentQueueRestart(t, false)
}

func TestSelectedMagnetQueueRestartDownloadsOnlyWantedFile(t *testing.T) {
	runSelectedTorrentQueueRestart(t, true)
}

func runSelectedTorrentQueueRestart(t *testing.T, magnet bool) {
	const pieceLength = 16 << 10
	first := bytes.Repeat([]byte("a"), 40<<10)
	wanted := bytes.Repeat([]byte("b"), 32<<10)
	last := bytes.Repeat([]byte("c"), 40<<10)
	payload := append(append(append([]byte{}, first...), wanted...), last...)
	var hashes []byte
	for off := 0; off < len(payload); off += pieceLength {
		hash := sha1.Sum(payload[off : off+pieceLength])
		hashes = append(hashes, hash[:]...)
	}
	info, err := bencode.EncodeBytes(map[string]any{"name": "bundle", "piece length": pieceLength, "pieces": hashes,
		"files": []struct {
			Length int64    `bencode:"length"`
			Path   []string `bencode:"path"`
		}{
			{int64(len(first)), []string{"first.bin"}}, {int64(len(wanted)), []string{"wanted.bin"}}, {int64(len(last)), []string{"last.bin"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var peerPort atomic.Int32
	tracker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		compact := []byte{127, 0, 0, 1, 0, 0}
		binary.BigEndian.PutUint16(compact[4:], uint16(peerPort.Load()))
		body, _ := bencode.EncodeBytes(map[string]any{"interval": int64(1), "peers": string(compact)})
		_, _ = w.Write(body)
	}))
	defer tracker.Close()
	meta, err := bencode.EncodeBytes(struct {
		Announce string             `bencode:"announce"`
		Info     bencode.RawMessage `bencode:"info"`
	}{tracker.URL, info})
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "bundle.torrent")
	if err := os.WriteFile(source, meta, 0600); err != nil {
		t.Fatal(err)
	}
	seedRoot := t.TempDir()
	seedCfg := torrent.DefaultConfig
	seedCfg.Database = filepath.Join(seedRoot, "seed.db")
	seedCfg.DataDir = seedRoot
	seedCfg.Host = "127.0.0.1"
	seedCfg.DHTEnabled, seedCfg.PEXEnabled, seedCfg.RPCEnabled = false, false, false
	seedCfg.MaxOpenFiles = 0
	seed, err := torrent.NewSession(seedCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = seed.Close() }()
	seedJob, err := seed.AddTorrent(bytes.NewReader(meta), &torrent.AddTorrentOptions{ID: "seed", Stopped: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []struct {
		name string
		data []byte
	}{{"first.bin", first}, {"wanted.bin", wanted}, {"last.bin", last}} {
		path := filepath.Join(seedRoot, "seed", "bundle", file.name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, file.data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := seedJob.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-seedJob.NotifyComplete():
	case err := <-seedJob.NotifyStop():
		t.Fatalf("seeder stopped: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("seeder did not verify")
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		port := seedJob.Stats().Port
		if port > 0 {
			if conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)), 100*time.Millisecond); err == nil {
				_ = conn.Close()
				peerPort.Store(int32(port))
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if peerPort.Load() == 0 {
		t.Fatal("seeder peer port unavailable")
	}
	state, output := t.TempDir(), t.TempDir()
	m, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	var preview torrentadapter.Preview
	var jobSource = source
	if magnet {
		hash := sha1.Sum(info)
		jobSource = "magnet:?xt=urn:btih:" + hex.EncodeToString(hash[:]) + "&tr=" + url.QueryEscape(tracker.URL)
		handler := Handler(m, "secret")
		request := httptest.NewRequest(http.MethodGet, "/v1/torrent/files?source="+url.QueryEscape(jobSource), nil)
		request.Header.Set("Authorization", "Bearer secret")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("magnet preview API: %d %s", response.Code, response.Body.String())
		}
		err = json.Unmarshal(response.Body.Bytes(), &preview)
	} else {
		preview, err = torrentadapter.PreviewLocal(source)
	}
	if err != nil {
		t.Fatal(err)
	}
	var j Job
	if magnet {
		body, _ := json.Marshal(map[string]any{"type": "torrent", "url": jobSource, "dir": output, "selected_files": []string{"bundle/wanted.bin"}, "info_hash": preview.InfoHash, "metadata_id": preview.MetadataID})
		request := httptest.NewRequest(http.MethodPost, "/v1/jobs", bytes.NewReader(body))
		request.Header.Set("Authorization", "Bearer secret")
		response := httptest.NewRecorder()
		Handler(m, "secret").ServeHTTP(response, request)
		if response.Code != http.StatusCreated {
			t.Fatalf("magnet queue API: %d %s", response.Code, response.Body.String())
		}
		err = json.Unmarshal(response.Body.Bytes(), &j)
	} else {
		j, err = m.AddTorrentSelected(source, output, []string{"bundle/wanted.bin"}, preview.InfoHash)
	}
	if err != nil {
		t.Fatal(err)
	}
	if magnet {
		if _, err := os.Stat(m.magnetPreviewPath(preview.MetadataID)); !os.IsNotExist(err) {
			t.Fatalf("preview cache was not consumed: %v", err)
		}
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(state)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	go restarted.Run(ctx)
	waitForState(t, restarted, j.ID, Completed)
	got, err := restarted.Get(j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.BytesDone != int64(len(wanted)) || got.TotalBytes != int64(len(wanted)) || len(got.Files) != 1 {
		t.Fatalf("selected result: %+v", got)
	}
	data, err := os.ReadFile(got.Files[0])
	if err != nil || !bytes.Equal(data, wanted) {
		t.Fatalf("wanted bytes differ: %v", err)
	}
	for _, name := range []string{"first.bin", "last.bin"} {
		if _, err := os.Stat(filepath.Join(output, j.ID, "bundle", name)); !os.IsNotExist(err) {
			t.Fatalf("unselected %s is visible: %v", name, err)
		}
	}
}
