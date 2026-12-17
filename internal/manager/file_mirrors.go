package manager

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"github.com/GetDexo/dexo/internal/transfer"
)

const maxFileMirrors = 8

func validateFileMirrors(primary string, mirrors []string) error {
	if len(mirrors) > maxFileMirrors {
		return fmt.Errorf("mirrors may contain at most %d URLs", maxFileMirrors)
	}
	seen := map[string]bool{primary: true}
	for _, raw := range mirrors {
		if len(raw) == 0 || len(raw) > 4096 {
			return errors.New("mirror URL must be between 1 and 4096 characters")
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return errors.New("mirrors must be absolute HTTP or HTTPS URLs without credentials or fragments")
		}
		if seen[raw] {
			return errors.New("mirrors must be distinct from the primary URL and each other")
		}
		seen[raw] = true
	}
	return nil
}

func fileMirrorPartialPath(j Job, index int) string {
	if index == 0 {
		return partialPath(j)
	}
	return partialPath(j) + ".mirror-" + strconv.Itoa(index)
}

func removeFileMirrorPartial(j Job, index int) {
	path := fileMirrorPartialPath(j, index)
	_ = os.Remove(path)
	_ = os.Remove(path + ".json")
}

func (m *Manager) runFile(ctx context.Context, j Job, client *http.Client) error {
	authClient := client
	if j.SecretRef != "" {
		var cleanup func()
		var err error
		authClient, cleanup, err = m.authenticatedFileClient(ctx, client, j.URL, j.SecretRef)
		if err != nil {
			return err
		}
		defer cleanup()
	}
	sources := make([]string, 0, 1+len(j.Mirrors))
	sources = append(sources, j.URL)
	sources = append(sources, j.Mirrors...)
	var multiErr error
	// The digest authenticates the assembled file across independent origins.
	// Without it, even identical ETags cannot prove two URLs serve the same bytes.
	if j.SHA256 != "" && j.SecretRef == "" && len(sources) > 1 && j.Parts > 1 {
		err := transfer.DownloadMirrors(ctx, transfer.Config{
			URL: j.URL, Output: j.Output, Parts: j.Parts, Client: client,
			ResumePath: partialPath(j) + ".multi", ExpectedSHA256: j.SHA256,
			BandwidthLimit: j.BandwidthLimit, GlobalLimiter: m.globalLimiter,
			OnProgress: func(p transfer.Progress) {
				m.mu.Lock()
				if current := m.jobs[j.ID]; current != nil && (current.State == Running || current.State == Paused) {
					current.BytesDone, current.TotalBytes = p.Done, p.Total
				}
				m.mu.Unlock()
			},
		}, sources)
		if err == nil {
			m.removeJobPartials(j)
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !errors.Is(err, transfer.ErrMultiSourceUnavailable) {
			multiErr = fmt.Errorf("concurrent mirrors: %w", err)
		}
		// A digest mismatch or exhausted source set still gets a chance to
		// complete from one intact source; a pause retains the multi partial.
	}
	var failures []error
	if multiErr != nil {
		failures = append(failures, multiErr)
	}
	for index, source := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Each source has its own durable partial. A source switch cannot reuse
		// pieces from a different URL, even if servers share an ETag or size.
		m.mu.Lock()
		if current := m.jobs[j.ID]; current != nil && current.State == Running {
			current.BytesDone, current.TotalBytes = 0, 0
		}
		m.mu.Unlock()
		sourceClient := client
		if index == 0 {
			sourceClient = authClient
		}
		err := transfer.Download(ctx, transfer.Config{
			URL: source, Output: j.Output, Parts: j.Parts, Client: sourceClient,
			ResumePath: fileMirrorPartialPath(j, index), ExpectedSHA256: j.SHA256,
			BandwidthLimit: j.BandwidthLimit, GlobalLimiter: m.globalLimiter, OnProgress: func(p transfer.Progress) {
				m.mu.Lock()
				if current := m.jobs[j.ID]; current != nil && (current.State == Running || current.State == Paused) {
					current.BytesDone, current.TotalBytes = p.Done, p.Total
				}
				m.mu.Unlock()
			},
		})
		if err == nil {
			m.removeJobPartials(j)
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		failures = append(failures, fmt.Errorf("%s: %w", source, err))
	}
	return fmt.Errorf("all file sources failed: %w", errors.Join(failures...))
}
