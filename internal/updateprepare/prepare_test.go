package updateprepare

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPrepareVerifiedTarball(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("tarball target test runs on macOS and Linux")
	}
	root := "dexo-v1.2.3-" + runtime.GOOS + "-" + runtime.GOARCH
	archiveName := root + ".tar.gz"
	archive := tarball(t, root, map[string]string{"dexo-install": "new installer", "dxo": "new CLI"})
	sum := sha256.Sum256(archive)
	sums := []byte(fmt.Sprintf("%x  %s\n", sum, archiveName))
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var content []byte
		switch filepath.Base(r.URL.Path) {
		case "SHA256SUMS":
			content = sums
		case archiveName:
			content = archive
		default:
			t.Fatalf("unexpected URL %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(content)), Request: r}, nil
	})}
	prepared, err := Prepare(context.Background(), "v1.2.3", t.TempDir(), client)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(prepared.Installer)
	if err != nil || string(data) != "new installer" {
		t.Fatalf("installer = %q, %v", data, err)
	}
	if info, err := os.Stat(prepared.Installer); err != nil || info.Mode()&0111 == 0 {
		t.Fatalf("installer mode = %v, %v", info, err)
	}
	if prepared.Version != "v1.2.3" || !strings.HasSuffix(prepared.Directory, root) {
		t.Fatalf("prepared = %#v", prepared)
	}
}

func TestPrepareVerifiedZip(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("zip target test runs on Windows")
	}
	root := "dexo-v1.2.3-windows-" + runtime.GOARCH
	archiveName := root + ".zip"
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, file := range []string{"dexo-install.exe", "dxo.exe"} {
		h := &zip.FileHeader{Name: root + "/" + file}
		h.SetMode(0755)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(file)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	archive := buf.Bytes()
	sum := sha256.Sum256(archive)
	sums := []byte(fmt.Sprintf("%x  %s\n", sum, archiveName))
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		content := sums
		if filepath.Base(r.URL.Path) == archiveName {
			content = archive
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(content)), Request: r}, nil
	})}
	prepared, err := Prepare(context.Background(), "v1.2.3", t.TempDir(), client)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(prepared.Installer); err != nil || string(data) != "dexo-install.exe" {
		t.Fatalf("installer = %q, %v", data, err)
	}
}

func TestPrepareRejectsChecksumMismatchAndCleansStage(t *testing.T) {
	root := "dexo-v1.2.3-" + runtime.GOOS + "-" + runtime.GOARCH
	archiveName := root + ".tar.gz"
	if runtime.GOOS == "windows" {
		archiveName = root + ".zip"
	}
	sums := []byte(strings.Repeat("0", 64) + "  " + archiveName + "\n")
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		content := sums
		if filepath.Base(r.URL.Path) == archiveName {
			content = []byte("wrong")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(content)), Request: r}, nil
	})}
	dir := t.TempDir()
	if _, err := Prepare(context.Background(), "v1.2.3", dir, client); err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("expected checksum error, got %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed stage left %d entries: %v", len(entries), err)
	}
}

func TestArchiveRejectsTraversalAndLinks(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"dexo-v1/../escape", "dexo-v1/../../escape", "dexo-v1\\bad"} {
		archive := tarball(t, "", map[string]string{name: "bad"})
		file := filepath.Join(dir, "bad.tar.gz")
		if err := os.WriteFile(file, archive, 0600); err != nil {
			t.Fatal(err)
		}
		if err := extractTarGz(file, dir, "dexo-v1"); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	h := &zip.FileHeader{Name: "dexo-v1/link"}
	h.SetMode(os.ModeSymlink | 0777)
	if _, err := z.CreateHeader(h); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	zipFile := filepath.Join(dir, "bad.zip")
	if err := os.WriteFile(zipFile, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := extractZip(zipFile, dir, "dexo-v1"); err == nil {
		t.Fatal("accepted symlink")
	}
	var traversal bytes.Buffer
	zw := zip.NewWriter(&traversal)
	h = &zip.FileHeader{Name: "dexo-v1/../escape"}
	h.SetMode(0644)
	if _, err := zw.CreateHeader(h); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zipFile, traversal.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := extractZip(zipFile, dir, "dexo-v1"); err == nil {
		t.Fatal("accepted ZIP traversal")
	}
}

func TestChecksumFor(t *testing.T) {
	name := "dexo-v1.2.3-linux-amd64.tar.gz"
	want := sha256.Sum256([]byte("release"))
	sums := []byte(hex.EncodeToString(want[:]) + "  " + name + "\n")
	if got, err := checksumFor(sums, name); err != nil || got != want {
		t.Fatalf("checksum = %x, %v", got, err)
	}
	if _, err := checksumFor(append(sums, sums...), name); err == nil {
		t.Fatal("accepted duplicate")
	}
}

func tarball(t *testing.T, root string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		if root != "" {
			name = root + "/" + name
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
