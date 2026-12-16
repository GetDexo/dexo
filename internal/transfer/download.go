package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Config struct {
	URL        string
	Output     string
	Parts      int
	Client     *http.Client
	ResumePath string // durable partial file path; empty keeps one-shot behavior
}

type resource struct {
	size      int64
	validator string
	key       string
	finalURL  string
}

func Download(ctx context.Context, cfg Config) error {
	u, err := url.Parse(cfg.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("URL must be an absolute HTTP or HTTPS URL")
	}
	if cfg.Output == "" || cfg.Parts < 1 || cfg.Parts > 32 {
		return errors.New("output is required and parts must be between 1 and 32")
	}
	if _, err := os.Stat(cfg.Output); err == nil {
		return fmt.Errorf("destination already exists: %s", cfg.Output)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	client := cfg.Client
	if client == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.ResponseHeaderTimeout = 30 * time.Second
		client = &http.Client{Transport: transport}
	}
	meta, err := probe(ctx, client, cfg.URL)
	if err != nil {
		return err
	}
	if cfg.ResumePath != "" && meta.size > 1 && meta.validator != "" && cfg.Parts > 1 {
		return downloadResumable(ctx, cfg, client, meta)
	}
	if cfg.ResumePath != "" {
		_ = os.Remove(cfg.ResumePath)
		_ = os.Remove(cfg.ResumePath + ".json")
	}
	tmp, err := os.CreateTemp(filepath.Dir(cfg.Output), ".dexo-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if meta.size > 1 && meta.validator != "" && cfg.Parts > 1 {
		if err = parallel(ctx, client, cfg.URL, tmp, meta, cfg.Parts); err != nil {
			return err
		}
	} else {
		if err = single(ctx, client, cfg.URL, tmp); err != nil {
			return err
		}
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Both paths are in the same directory. Link publishes the complete inode
	// without replacing a destination created while the transfer was running.
	if err := os.Link(tmp.Name(), cfg.Output); err != nil {
		return fmt.Errorf("publish download: %w", err)
	}
	return nil
}

func newRequest(ctx context.Context, rawURL string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err == nil {
		req.Header.Set("Accept-Encoding", "identity")
	}
	return req, err
}

func probe(ctx context.Context, client *http.Client, rawURL string) (resource, error) {
	req, err := newRequest(ctx, rawURL)
	if err != nil {
		return resource{}, err
	}
	req.Header.Set("Range", "bytes=0-0")
	resp, err := client.Do(req)
	if err != nil {
		return resource{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return resource{}, nil
	}
	if resp.StatusCode != http.StatusPartialContent {
		return resource{}, fmt.Errorf("probe returned %s", resp.Status)
	}
	start, end, size, err := parseContentRange(resp.Header.Get("Content-Range"))
	if err != nil || start != 0 || end != 0 || size < 1 {
		return resource{}, errors.New("invalid probe Content-Range")
	}
	meta := resource{size: size, finalURL: rawURL}
	if resp.Request != nil && resp.Request.URL != nil {
		meta.finalURL = resp.Request.URL.String()
	}
	if etag := resp.Header.Get("ETag"); etag != "" && !strings.HasPrefix(etag, "W/") {
		meta.validator, meta.key = etag, "ETag"
	} else if date := resp.Header.Get("Last-Modified"); date != "" {
		meta.validator, meta.key = date, "Last-Modified"
	}
	return meta, nil
}

func parseContentRange(v string) (int64, int64, int64, error) {
	if !strings.HasPrefix(v, "bytes ") {
		return 0, 0, 0, errors.New("missing byte range")
	}
	parts := strings.Split(strings.TrimPrefix(v, "bytes "), "/")
	if len(parts) != 2 {
		return 0, 0, 0, errors.New("invalid range")
	}
	bounds := strings.Split(parts[0], "-")
	if len(bounds) != 2 {
		return 0, 0, 0, errors.New("invalid bounds")
	}
	start, e1 := strconv.ParseInt(bounds[0], 10, 64)
	end, e2 := strconv.ParseInt(bounds[1], 10, 64)
	size, e3 := strconv.ParseInt(parts[1], 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || start < 0 || end < start || size <= end {
		return 0, 0, 0, errors.New("invalid content range")
	}
	return start, end, size, nil
}

func parallel(parent context.Context, client *http.Client, rawURL string, file *os.File, meta resource, parts int) error {
	if int64(parts) > meta.size {
		parts = int(meta.size)
	}
	if err := file.Truncate(meta.size); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	errs := make(chan error, parts)
	var wg sync.WaitGroup
	for i := 0; i < parts; i++ {
		start := meta.size * int64(i) / int64(parts)
		end := meta.size*int64(i+1)/int64(parts) - 1
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := fetchPart(ctx, client, rawURL, file, meta, start, end); err != nil {
				errs <- err
				cancel()
			}
		}()
	}
	wg.Wait()
	close(errs)
	if err, ok := <-errs; ok {
		return err
	}
	return parent.Err()
}

func fetchPart(ctx context.Context, client *http.Client, rawURL string, file *os.File, meta resource, start, end int64) error {
	req, err := newRequest(ctx, rawURL)
	if err != nil {
		return err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	req.Header.Set("If-Range", meta.validator)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("range %d-%d returned %s", start, end, resp.Status)
	}
	a, b, total, err := parseContentRange(resp.Header.Get("Content-Range"))
	if err != nil || a != start || b != end || total != meta.size || resp.Header.Get(meta.key) != meta.validator {
		return fmt.Errorf("range %d-%d changed or returned invalid metadata", start, end)
	}
	if _, err := io.CopyN(io.NewOffsetWriter(file, start), resp.Body, end-start+1); err != nil {
		return err
	}
	var extra [1]byte
	if n, err := resp.Body.Read(extra[:]); n != 0 || (err != nil && !errors.Is(err, io.EOF)) {
		return fmt.Errorf("range %d-%d returned extra data", start, end)
	}
	return nil
}

func single(ctx context.Context, client *http.Client, rawURL string, file *os.File) error {
	req, err := newRequest(ctx, rawURL)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned %s", resp.Status)
	}
	_, err = io.Copy(file, resp.Body)
	return err
}
