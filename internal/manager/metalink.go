package manager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/GetDexo/dexo/internal/metalink"
	"github.com/GetDexo/dexo/internal/proxyhttp"
	"github.com/GetDexo/dexo/internal/transfer"
)

// AddMetalink fetches and snapshots a Metalink v4 document before enqueuing it.
// Restarting the service therefore cannot silently switch to a changed manifest.
func (m *Manager) AddMetalink(ctx context.Context, rawURL, dir string, parts int) (Job, error) {
	return m.AddMetalinkWithLimit(ctx, rawURL, dir, parts, 0)
}

func (m *Manager) AddMetalinkWithLimit(ctx context.Context, rawURL, dir string, parts int, bandwidthLimit int64) (Job, error) {
	return m.AddMetalinkWithProxy(ctx, rawURL, dir, parts, bandwidthLimit, "")
}

func (m *Manager) AddMetalinkWithProxy(ctx context.Context, rawURL, dir string, parts int, bandwidthLimit int64, proxyURL string, category ...string) (Job, error) {
	return m.addMetalinkWithProxyAt(ctx, rawURL, dir, parts, bandwidthLimit, proxyURL, firstCategory(category), nil)
}

func (m *Manager) addMetalinkWithProxyAt(ctx context.Context, rawURL, dir string, parts int, bandwidthLimit int64, proxyURL, category string, notBefore *time.Time) (Job, error) {
	if err := ValidateCategory(category); err != nil {
		return Job{}, err
	}
	if _, err := proxyhttp.Parse(proxyURL); err != nil {
		return Job{}, err
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return Job{}, errors.New("Metalink URL must be an absolute HTTP or HTTPS URL")
	}
	if parts < 1 || parts > 32 {
		return Job{}, errors.New("parts must be between 1 and 32")
	}
	if _, err := transfer.NewBandwidthLimiter(bandwidthLimit); err != nil {
		return Job{}, err
	}
	if dir == "" {
		return Job{}, errors.New("output directory is required")
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return Job{}, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return Job{}, errors.New("output directory must exist and be a real directory")
	}
	client := m.client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	client, closeClient, err := proxyhttp.Client(client, proxyURL)
	if err != nil {
		return Job{}, err
	}
	defer closeClient()
	fetchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Job{}, err
	}
	req.Header.Set("Accept", "application/metalink4+xml, application/xml;q=0.9")
	resp, err := transfer.DoWithRetry(fetchCtx, client, req)
	if err != nil {
		return Job{}, fmt.Errorf("fetch Metalink: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Job{}, fmt.Errorf("fetch Metalink: %s", resp.Status)
	}
	doc, err := metalink.Parse(resp.Body)
	if err != nil {
		return Job{}, err
	}
	for _, file := range doc.Files {
		if file.Size == nil && file.SHA256 == "" && file.Pieces == nil {
			return Job{}, fmt.Errorf("Metalink file %q needs a size, SHA-256 hash, or SHA-256 pieces for safe verification", file.Name)
		}
		output := filepath.Join(dir, filepath.FromSlash(file.Name))
		if _, err := os.Lstat(output); err == nil {
			return Job{}, fmt.Errorf("destination already exists: %s", output)
		} else if !errors.Is(err, os.ErrNotExist) {
			return Job{}, err
		}
	}
	return m.enqueue(Job{Type: "metalink", URL: rawURL, Output: dir, Category: category, Parts: parts, Metalink: doc.Files, BandwidthLimit: bandwidthLimit, ProxyURL: proxyURL, NotBefore: notBefore})
}

func metalinkPartialPath(j Job, index int) string {
	return filepath.Join(j.Output, fmt.Sprintf(".dexo-%s-%d.part", j.ID, index))
}

// Preserve the historical primary partial path across upgrades. Other mirrors
// need independent partials because their validators cannot authenticate bytes
// already fetched from another URL.
func metalinkMirrorPartialPath(j Job, fileIndex, mirrorIndex int) string {
	path := metalinkPartialPath(j, fileIndex)
	if mirrorIndex == 0 {
		return path
	}
	return fmt.Sprintf("%s.mirror-%d", path, mirrorIndex)
}

func removeMetalinkFilePartials(j Job, fileIndex int) {
	path := metalinkPartialPath(j, fileIndex)
	for _, name := range []string{path + ".multi", path} {
		_ = os.Remove(name)
		_ = os.Remove(name + ".json")
	}
	for mirrorIndex := 1; mirrorIndex < len(j.Metalink[fileIndex].Mirrors); mirrorIndex++ {
		name := metalinkMirrorPartialPath(j, fileIndex, mirrorIndex)
		_ = os.Remove(name)
		_ = os.Remove(name + ".json")
	}
}

func (m *Manager) runMetalink(ctx context.Context, j Job) ([]string, error) {
	client, closeClient, err := proxyhttp.Client(m.client, j.ProxyURL)
	if err != nil {
		return nil, err
	}
	defer closeClient()
	limiter, err := transfer.NewBandwidthLimiter(j.BandwidthLimit)
	if err != nil {
		return nil, err
	}
	if len(j.Metalink) == 0 {
		return nil, errors.New("Metalink job has no files")
	}
	var total int64
	allKnown := true
	for _, file := range j.Metalink {
		if file.Size == nil {
			allKnown = false
		} else if *file.Size < 0 {
			return nil, fmt.Errorf("Metalink file %q has an invalid size", file.Name)
		} else if total > math.MaxInt64-*file.Size {
			allKnown = false
		} else {
			total += *file.Size
		}
	}
	if !allKnown {
		total = 0
	}
	var completed int64
	outputs := make([]string, 0, len(j.Metalink))
	for index, file := range j.Metalink {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := metalink.ValidateName(file.Name); err != nil {
			return nil, fmt.Errorf("unsafe Metalink file %q: %w", file.Name, err)
		}
		output, err := prepareMetalinkOutput(j.Output, file.Name)
		if err != nil {
			return nil, err
		}
		if len(file.Mirrors) == 0 {
			return nil, fmt.Errorf("Metalink file %q has no mirrors", file.Name)
		}
		if info, err := os.Lstat(output); err == nil {
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("destination is not a regular file: %s", output)
			}
			if err := verifyMetalinkExisting(output, file); err != nil {
				return nil, fmt.Errorf("destination already exists with different content: %w", err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		} else {
			var mirrorErrors []error
			if len(file.Mirrors) > 1 && j.Parts > 1 && (file.SHA256 != "" || file.Pieces != nil) {
				urls := make([]string, len(file.Mirrors))
				for i, mirror := range file.Mirrors {
					urls[i] = mirror.URL
				}
				err := transfer.DownloadMirrors(ctx, transfer.Config{
					URL: urls[0], Output: output, Parts: j.Parts, Client: client,
					ResumePath:     metalinkPartialPath(j, index) + ".multi",
					ExpectedSHA256: file.SHA256, ExpectedSize: file.Size, ExpectedPieces: file.Pieces,
					Limiter: limiter, GlobalLimiter: m.globalLimiter, OnProgress: func(p transfer.Progress) {
						m.mu.Lock()
						if current := m.jobs[j.ID]; current != nil && (current.State == Running || current.State == Paused) {
							current.BytesDone, current.TotalBytes = completed+p.Done, total
						}
						m.mu.Unlock()
					},
				}, urls)
				if err == nil {
					removeMetalinkFilePartials(j, index)
					outputs = append(outputs, output)
					if file.Size != nil {
						completed += *file.Size
					}
					m.mu.Lock()
					if current := m.jobs[j.ID]; current != nil && (current.State == Running || current.State == Paused) {
						current.BytesDone, current.TotalBytes = completed, total
					}
					m.mu.Unlock()
					continue
				}
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if !errors.Is(err, transfer.ErrMultiSourceUnavailable) {
					mirrorErrors = append(mirrorErrors, fmt.Errorf("concurrent mirrors: %w", err))
				}
			}
			for mirrorIndex, mirror := range file.Mirrors {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				err := transfer.Download(ctx, transfer.Config{
					URL: mirror.URL, Output: output, Parts: j.Parts, Client: client,
					ResumePath: metalinkMirrorPartialPath(j, index, mirrorIndex), ExpectedSHA256: file.SHA256,
					ExpectedSize: file.Size, ExpectedPieces: file.Pieces, Limiter: limiter, GlobalLimiter: m.globalLimiter, OnProgress: func(p transfer.Progress) {
						m.mu.Lock()
						if current := m.jobs[j.ID]; current != nil && (current.State == Running || current.State == Paused) {
							current.BytesDone = completed + p.Done
							current.TotalBytes = total
						}
						m.mu.Unlock()
					},
				})
				if err == nil {
					mirrorErrors = nil
					break
				}
				mirrorErrors = append(mirrorErrors, fmt.Errorf("%s: %w", mirror.URL, err))
			}
			if len(mirrorErrors) > 0 {
				return nil, fmt.Errorf("all mirrors failed for %q: %w", file.Name, errors.Join(mirrorErrors...))
			}
			removeMetalinkFilePartials(j, index)
		}
		outputs = append(outputs, output)
		if file.Size != nil {
			completed += *file.Size
		}
		m.mu.Lock()
		if current := m.jobs[j.ID]; current != nil && (current.State == Running || current.State == Paused) {
			current.BytesDone, current.TotalBytes = completed, total
		}
		m.mu.Unlock()
	}
	return outputs, nil
}

func prepareMetalinkOutput(root, name string) (string, error) {
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return "", errors.New("Metalink output directory is missing or is a symlink")
	}
	parts := strings.Split(name, "/")
	dir := root
	for _, part := range parts[:len(parts)-1] {
		dir = filepath.Join(dir, part)
		if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("Metalink output path contains a non-directory or symlink: %s", dir)
		}
	}
	return filepath.Join(dir, parts[len(parts)-1]), nil
}

func verifyMetalinkExisting(path string, file metalink.File) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if file.Size != nil && info.Size() != *file.Size {
		return fmt.Errorf("size mismatch: got %d, expected %d", info.Size(), *file.Size)
	}
	if file.SHA256 != "" {
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != file.SHA256 {
			return errors.New("SHA-256 mismatch")
		}
	}
	if err := file.Pieces.Verify(f); err != nil {
		return err
	}
	return nil
}
