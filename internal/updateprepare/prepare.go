// Package updateprepare downloads and safely unpacks a public Dexo release.
// Its SHA256SUMS check detects corrupt assets; it is not a publisher signature.
package updateprepare

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/GetDexo/dexo/internal/updatecheck"
)

const maxArchive = 128 << 20
const maxExpanded = 512 << 20
const maxEntries = 4096

type Prepared struct {
	Version   string
	Directory string
	Installer string
}

// Client follows only HTTPS redirects to GitHub release asset hosts.
func Client() *http.Client {
	return &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 || req.URL.Scheme != "https" {
			return errors.New("unsafe release asset redirect")
		}
		switch strings.ToLower(req.URL.Hostname()) {
		case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
			return nil
		default:
			return errors.New("release asset redirected outside GitHub")
		}
	}}
}

// Prepare uses fixed public GitHub URLs and returns a new external directory
// containing the release installer. It never changes the installed copy.
func Prepare(ctx context.Context, version, outputParent string, client *http.Client) (result Prepared, err error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if !updatecheck.ValidReleaseVersion(version) {
		return result, errors.New("invalid release version")
	}
	if client == nil {
		client = Client()
	}
	if outputParent == "" {
		outputParent, err = os.UserCacheDir()
		if err != nil {
			return result, err
		}
		outputParent = filepath.Join(outputParent, "dexo", "updates")
	}
	outputParent, err = filepath.Abs(outputParent)
	if err != nil {
		return result, err
	}
	if err = os.MkdirAll(outputParent, 0700); err != nil {
		return result, err
	}
	stage, err := os.MkdirTemp(outputParent, ".dexo-update-*")
	if err != nil {
		return result, err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(stage)
		}
	}()
	base := "dexo-" + version + "-" + runtime.GOOS + "-" + runtime.GOARCH
	archiveName := base + ".tar.gz"
	installerName := "dexo-install"
	if runtime.GOOS == "windows" {
		archiveName = base + ".zip"
		installerName += ".exe"
	}
	if !supportedTarget(runtime.GOOS, runtime.GOARCH) {
		return result, fmt.Errorf("no Dexo release for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	baseURL := "https://github.com/GetDexo/dexo/releases/download/" + url.PathEscape(version) + "/"
	sums, err := download(ctx, client, baseURL+"SHA256SUMS", 64<<10)
	if err != nil {
		return result, fmt.Errorf("download SHA256SUMS: %w", err)
	}
	want, err := checksumFor(sums, archiveName)
	if err != nil {
		return result, err
	}
	archive, err := download(ctx, client, baseURL+archiveName, maxArchive)
	if err != nil {
		return result, fmt.Errorf("download archive: %w", err)
	}
	got := sha256.Sum256(archive)
	if got != want {
		return result, errors.New("release archive SHA-256 mismatch")
	}
	if err := os.WriteFile(filepath.Join(stage, "SHA256SUMS"), sums, 0600); err != nil {
		return result, err
	}
	if err := os.WriteFile(filepath.Join(stage, archiveName), archive, 0600); err != nil {
		return result, err
	}
	releaseDir := filepath.Join(stage, base)
	if strings.HasSuffix(archiveName, ".zip") {
		err = extractZip(filepath.Join(stage, archiveName), stage, base)
	} else {
		err = extractTarGz(filepath.Join(stage, archiveName), stage, base)
	}
	if err != nil {
		return result, err
	}
	installer := filepath.Join(releaseDir, installerName)
	if info, statErr := os.Stat(installer); statErr != nil || !info.Mode().IsRegular() {
		return result, errors.New("release archive is missing its installer")
	}
	return Prepared{Version: version, Directory: releaseDir, Installer: installer}, nil
}

func supportedTarget(goos, goarch string) bool {
	switch goos {
	case "darwin", "linux", "windows":
		return goarch == "amd64" || goarch == "arm64"
	}
	return false
}

func download(ctx context.Context, client *http.Client, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Dexo-update-prepare")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Request.URL.Scheme != "https" {
		return nil, fmt.Errorf("release asset returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("release asset too large")
	}
	return data, nil
}

func checksumFor(data []byte, name string) ([32]byte, error) {
	var result [32]byte
	found := false
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if len(line) < 67 || line[64:66] != "  " || strings.ContainsAny(line, "\r\x00") {
			return result, errors.New("malformed SHA256SUMS")
		}
		raw := line[66:]
		if raw != name {
			continue
		}
		if found {
			return result, errors.New("duplicate archive checksum")
		}
		blob, err := hex.DecodeString(line[:64])
		if err != nil || len(blob) != 32 {
			return result, errors.New("invalid archive checksum")
		}
		copy(result[:], blob)
		found = true
	}
	if !found {
		return result, errors.New("archive missing from SHA256SUMS")
	}
	return result, nil
}

func safePath(name, root string) (string, error) {
	if strings.ContainsAny(name, "\\\x00") || strings.HasPrefix(name, "/") || path.Clean(name) != name || !strings.HasPrefix(name, root+"/") {
		return "", errors.New("unsafe release archive path")
	}
	rel := strings.TrimPrefix(name, root+"/")
	if rel == "" || rel == "." || strings.HasPrefix(rel, "../") {
		return "", errors.New("unsafe release archive path")
	}
	return rel, nil
}

func writeEntry(stage, root, name string, mode os.FileMode, src io.Reader, size int64, seen map[string]bool, total *int64) error {
	rel, err := safePath(name, root)
	if err != nil {
		return err
	}
	if seen[rel] || len(seen) >= maxEntries || size < 0 || size > maxExpanded || *total+size > maxExpanded {
		return errors.New("duplicate or oversized release archive entry")
	}
	seen[rel] = true
	*total += size
	target := filepath.Join(stage, root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	permissions := os.FileMode(0600)
	if mode&0111 != 0 {
		permissions = 0700
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, permissions)
	if err != nil {
		return err
	}
	_, copyErr := io.CopyN(f, src, size)
	if copyErr == nil {
		var extra [1]byte
		if n, readErr := src.Read(extra[:]); n != 0 || !errors.Is(readErr, io.EOF) {
			copyErr = errors.New("release archive entry has unexpected trailing data")
		}
	}
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func extractTarGz(archive, stage, root string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	seen := map[string]bool{}
	var total int64
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			return errors.New("non-regular release archive entry")
		}
		if err := writeEntry(stage, root, h.Name, os.FileMode(h.Mode), tr, h.Size, seen, &total); err != nil {
			return err
		}
	}
	return nil
}

func extractZip(archive, stage, root string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	seen := map[string]bool{}
	var total int64
	for _, entry := range zr.File {
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > maxExpanded {
			return errors.New("non-regular or oversized release archive entry")
		}
		r, err := entry.Open()
		if err != nil {
			return err
		}
		err = writeEntry(stage, root, entry.Name, entry.Mode(), r, int64(entry.UncompressedSize64), seen, &total)
		closeErr := r.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
