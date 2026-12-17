package manager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/metalink"
	"github.com/GetDexo/dexo/internal/piecehash"
)

func metalinkResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Status: fmt.Sprintf("%d", status), Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestMetalinkMirrorFallbackAndPersistentSnapshot(t *testing.T) {
	dir := t.TempDir()
	want := "verified bytes"
	digest := sha256.Sum256([]byte(want))
	manifest := fmt.Sprintf(`<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="releases/app.bin"><size>%d</size><hash type="sha-256">%s</hash><url priority="1">https://bad.example/app</url><url priority="2">https://good.example/app</url></file><file name="notes.txt"><size>5</size><url>https://good.example/notes</url></file></metalink>`, len(want), hex.EncodeToString(digest[:]))
	var manifestCalls, badCalls, goodCalls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "manifest.example":
			manifestCalls.Add(1)
			return metalinkResponse(200, manifest), nil
		case "bad.example":
			badCalls.Add(1)
			return metalinkResponse(200, "corrupted data"), nil
		case "good.example":
			goodCalls.Add(1)
			if r.URL.Path == "/notes" {
				return metalinkResponse(200, "hello"), nil
			}
			return metalinkResponse(200, want), nil
		default:
			return metalinkResponse(404, ""), nil
		}
	})}
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = client
	job, err := m.AddMetalink(context.Background(), "https://manifest.example/release.meta4", dir, 4)
	if err != nil {
		t.Fatal(err)
	}
	if manifestCalls.Load() != 1 || len(job.Metalink) != 2 {
		t.Fatalf("snapshot = %+v, fetches = %d", job.Metalink, manifestCalls.Load())
	}
	job.Metalink[0].Mirrors[0].URL = "https://changed.example/app"
	storedBeforeRestart, _ := m.Get(job.ID)
	if storedBeforeRestart.Metalink[0].Mirrors[0].URL != "https://bad.example/app" {
		t.Fatal("caller mutated queued Metalink snapshot")
	}
	m, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = client
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, job.ID, Completed)
	if manifestCalls.Load() != 1 || badCalls.Load() == 0 || goodCalls.Load() == 0 {
		t.Fatalf("fetches: manifest=%d bad=%d good=%d", manifestCalls.Load(), badCalls.Load(), goodCalls.Load())
	}
	for path, expected := range map[string]string{"releases/app.bin": want, "notes.txt": "hello"} {
		got, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil || string(got) != expected {
			t.Fatalf("%s = %q, %v", path, got, err)
		}
	}
	stored, err := m.Get(job.ID)
	if err != nil || len(stored.Files) != 2 || stored.BytesDone != int64(len(want)+5) || stored.TotalBytes != int64(len(want)+5) {
		t.Fatalf("completed job = %+v, %v", stored, err)
	}
}

func TestMetalinkMirrorFallbackRetainsEachSourcePartialAcrossRetry(t *testing.T) {
	data := []byte("abcdefghijklmnop")
	dir := t.TempDir()
	var failPrimary atomic.Bool
	failPrimary.Store(true)
	var primaryFirstRanges atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primary := r.URL.Path == "/primary"
		w.Header().Set("ETag", `"stable"`)
		if r.Header.Get("Range") == "" {
			if !primary || failPrimary.Load() {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(data)
			return
		}
		var start, end int
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil || start < 0 || end < start || end >= len(data) {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if start >= len(data)/2 && r.Header.Get("Range") != "bytes=0-0" {
			mirrorIndex := 0
			if !primary {
				mirrorIndex = 1
			}
			partial := filepath.Join(dir, ".dexo-aaaaaaaaaaaa-0.part")
			if mirrorIndex == 1 {
				partial += ".mirror-1"
			}
			// Wait for the other half's synced manifest, not just its HTTP
			// response, before failing this range.
			deadline := time.Now().Add(3 * time.Second)
			for {
				var manifest struct {
					Parts []struct {
						Done bool `json:"done"`
					} `json:"parts"`
				}
				raw, err := os.ReadFile(partial + ".json")
				if err == nil && json.Unmarshal(raw, &manifest) == nil && len(manifest.Parts) == 2 && manifest.Parts[0].Done {
					break
				}
				if time.Now().After(deadline) {
					http.Error(w, "first part was not saved", http.StatusInternalServerError)
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
			if !primary || failPrimary.Load() {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[start : end+1])
		if start == 0 && r.Header.Get("Range") != "bytes=0-0" {
			if primary {
				primaryFirstRanges.Add(1)
			}
		}
	}))
	defer server.Close()

	size := int64(len(data))
	job := Job{ID: "aaaaaaaaaaaa", Type: "metalink", Output: dir, Parts: 2, Metalink: []metalink.File{{
		Name: "file.bin", Size: &size,
		Mirrors: []metalink.Mirror{{URL: server.URL + "/primary"}, {URL: server.URL + "/secondary"}},
	}}}
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.runMetalink(context.Background(), job); err == nil {
		t.Fatal("both mirrors unexpectedly completed")
	}
	for mirrorIndex := range job.Metalink[0].Mirrors {
		path := metalinkMirrorPartialPath(job, 0, mirrorIndex)
		if info, err := os.Stat(path); err != nil || info.Size() != size {
			t.Fatalf("mirror %d partial = %+v, %v", mirrorIndex, info, err)
		}
	}
	before := primaryFirstRanges.Load()
	if before != 1 {
		t.Fatalf("primary first range fetched %d times before retry", before)
	}
	failPrimary.Store(false)
	if _, err := m.runMetalink(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if got := primaryFirstRanges.Load(); got != before {
		t.Fatalf("primary refetched saved first range: before=%d after=%d", before, got)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "file.bin")); err != nil || string(got) != string(data) {
		t.Fatalf("published output = %q, %v", got, err)
	}
	for mirrorIndex := range job.Metalink[0].Mirrors {
		path := metalinkMirrorPartialPath(job, 0, mirrorIndex)
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("mirror %d partial remained after success: %v", mirrorIndex, err)
		}
	}
}

func TestMetalinkPieceHashesRejectCorruptMirrorAndSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	first, last := sha256.Sum256([]byte("abc")), sha256.Sum256([]byte("de"))
	manifest := fmt.Sprintf(`<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="piece.bin"><pieces length="3" type="sha-256"><hash>%s</hash><hash>%s</hash></pieces><url priority="1">https://bad.example/file</url><url priority="2">https://good.example/file</url></file></metalink>`, hex.EncodeToString(first[:]), hex.EncodeToString(last[:]))
	var badCalls, goodCalls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "manifest.example":
			return metalinkResponse(200, manifest), nil
		case "bad.example":
			badCalls.Add(1)
			return metalinkResponse(200, "abcXX"), nil
		case "good.example":
			goodCalls.Add(1)
			return metalinkResponse(200, "abcde"), nil
		}
		return metalinkResponse(404, ""), nil
	})}
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = client
	job, err := m.AddMetalink(context.Background(), "https://manifest.example/file.meta4", dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	job.Metalink[0].Pieces.Hashes[0] = strings.Repeat("0", 64)
	stored, err := m.Get(job.ID)
	if err != nil || stored.Metalink[0].Pieces.Hashes[0] != hex.EncodeToString(first[:]) {
		t.Fatalf("caller mutated piece snapshot: %+v, %v", stored.Metalink, err)
	}
	m, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = client
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, job.ID, Completed)
	if badCalls.Load() == 0 || goodCalls.Load() == 0 {
		t.Fatalf("mirror calls: bad=%d good=%d", badCalls.Load(), goodCalls.Load())
	}
	got, err := os.ReadFile(filepath.Join(dir, "piece.bin"))
	if err != nil || string(got) != "abcde" {
		t.Fatalf("output %q, %v", got, err)
	}
}

func TestMetalinkPieceOnlyJobCombinesAndRepairsMirrors(t *testing.T) {
	data := []byte("abcdefghijkl")
	var hashes []string
	for i := 0; i < len(data); i += 3 {
		sum := sha256.Sum256(data[i : i+3])
		hashes = append(hashes, "<hash>"+hex.EncodeToString(sum[:])+"</hash>")
	}
	var badCalls, goodCalls atomic.Int32
	serve := func(tag string, calls *atomic.Int32, corrupt bool) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", tag)
			var start, end int
			if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil || start < 0 || end < start || end >= len(data) {
				http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
				return
			}
			if start != 0 || end != 0 {
				calls.Add(1)
			}
			body := append([]byte(nil), data[start:end+1]...)
			if corrupt && start == 0 && end != 0 {
				body[0] ^= 0xff
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(body)
		}))
	}
	bad := serve(`"bad"`, &badCalls, true)
	defer bad.Close()
	good := serve(`"good"`, &goodCalls, false)
	defer good.Close()
	doc := fmt.Sprintf(`<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="piece.bin"><pieces length="3" type="sha-256">%s</pieces><url priority="1">%s</url><url priority="2">%s</url></file></metalink>`, strings.Join(hashes, ""), bad.URL, good.URL)
	manifest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, doc) }))
	defer manifest.Close()
	dir := t.TempDir()
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	job, err := m.AddMetalink(context.Background(), manifest.URL, dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	runMirrorJob(t, m, job.ID)
	got, err := os.ReadFile(filepath.Join(dir, "piece.bin"))
	if err != nil || string(got) != string(data) {
		t.Fatalf("Metalink output = %q, %v", got, err)
	}
	if badCalls.Load() < 1 || goodCalls.Load() < 2 {
		t.Fatalf("piece job did not combine and repair: bad=%d good=%d", badCalls.Load(), goodCalls.Load())
	}
}

func TestMetalinkExistingFileChecksPieces(t *testing.T) {
	first, last := sha256.Sum256([]byte("abc")), sha256.Sum256([]byte("de"))
	file := metalink.File{Pieces: &piecehash.SHA256{Length: 3, Hashes: []string{hex.EncodeToString(first[:]), hex.EncodeToString(last[:])}}}
	path := filepath.Join(t.TempDir(), "existing.bin")
	if err := os.WriteFile(path, []byte("abcXX"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyMetalinkExisting(path, file); err == nil || !strings.Contains(err.Error(), "piece 1 mismatch") {
		t.Fatalf("corrupt existing file = %v", err)
	}
	if err := os.WriteFile(path, []byte("abcde"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyMetalinkExisting(path, file); err != nil {
		t.Fatal(err)
	}
}

func TestMetalinkSizeMismatchDoesNotPublish(t *testing.T) {
	dir := t.TempDir()
	manifest := `<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="file.bin"><size>9</size><url>https://mirror.example/file</url></file></metalink>`
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "manifest.example" {
			return metalinkResponse(200, manifest), nil
		}
		return metalinkResponse(200, "short"), nil
	})}
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = client
	job, err := m.AddMetalink(context.Background(), "https://manifest.example/file.meta4", dir, 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, job.ID, Failed)
	if _, err := os.Stat(filepath.Join(dir, "file.bin")); !os.IsNotExist(err) {
		t.Fatalf("invalid file was published: %v", err)
	}
	stored, _ := m.Get(job.ID)
	if !strings.Contains(stored.Error, "size mismatch") {
		t.Fatalf("failure did not report size mismatch: %s", stored.Error)
	}
}

func TestMetalinkRequiresVerificationMetadataAndRejectsSymlinkParent(t *testing.T) {
	dir := t.TempDir()
	manifest := `<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="nested/file.bin"><url>https://mirror.example/file</url></file></metalink>`
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) { return metalinkResponse(200, manifest), nil })}
	if _, err := m.AddMetalink(context.Background(), "https://manifest.example/file.meta4", dir, 1); err == nil || !strings.Contains(err.Error(), "needs a size") {
		t.Fatalf("accepted unverified manifest: %v", err)
	}
	manifest = strings.Replace(manifest, `<url>`, `<size>4</size><url>`, 1)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "nested")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	job, err := m.AddMetalink(context.Background(), "https://manifest.example/file.meta4", dir, 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, job.ID, Failed)
	if _, err := os.Stat(filepath.Join(outside, "file.bin")); !os.IsNotExist(err) {
		t.Fatalf("wrote through symlink: %v", err)
	}
}

func TestMetalinkAPIQueuesManifest(t *testing.T) {
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return metalinkResponse(200, `<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="app.bin"><size>3</size><url>https://mirror.example/app</url></file></metalink>`), nil
	})}
	body := fmt.Sprintf(`{"type":"metalink","url":"https://manifest.example/app.meta4","dir":%q,"parts":2}`, dir)
	req := httptest.NewRequest(http.MethodPost, "/v1/jobs", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret")
	recorder := httptest.NewRecorder()
	Handler(m, "secret").ServeHTTP(recorder, req)
	if recorder.Code != http.StatusCreated || !strings.Contains(recorder.Body.String(), `"type":"metalink"`) {
		t.Fatalf("POST Metalink: %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestMetalinkRetriesManifestAndMirrorTransientStatus(t *testing.T) {
	dir := t.TempDir()
	manifest := `<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="file.bin"><size>4</size><url>https://mirror.example/file</url></file></metalink>`
	var manifestCalls, mirrorCalls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "manifest.example" {
			if manifestCalls.Add(1) == 1 {
				return metalinkResponse(429, "busy"), nil
			}
			return metalinkResponse(200, manifest), nil
		}
		if mirrorCalls.Add(1) == 1 {
			return metalinkResponse(503, "busy"), nil
		}
		return metalinkResponse(200, "data"), nil
	})}
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.client = client
	job, err := m.AddMetalink(context.Background(), "https://manifest.example/file.meta4", dir, 1)
	if err != nil || manifestCalls.Load() != 2 {
		t.Fatalf("manifest enqueue error=%v attempts=%d", err, manifestCalls.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitForState(t, m, job.ID, Completed)
	got, err := os.ReadFile(filepath.Join(dir, "file.bin"))
	if err != nil || string(got) != "data" || mirrorCalls.Load() != 3 {
		t.Fatalf("output=%q error=%v mirror requests=%d", got, err, mirrorCalls.Load())
	}
}
