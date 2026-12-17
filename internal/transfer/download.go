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

	"github.com/GetDexo/dexo/internal/piecehash"
)

type Config struct {
	URL            string
	Output         string
	Parts          int
	Client         *http.Client
	ResumePath     string // durable partial file path; empty keeps one-shot behavior
	ExpectedSHA256 string
	ExpectedSize   *int64            // exact manifest size; nil when unspecified
	ExpectedPieces *piecehash.SHA256 // optional ordered SHA-256 piece hashes
	BandwidthLimit int64             // bytes per second; zero is unlimited
	Limiter        *BandwidthLimiter // optional shared limiter across Metalink files
	GlobalLimiter  *BandwidthLimiter // shared across all HTTP jobs
	OnProgress     func(Progress)
}

type resource struct {
	size      int64
	validator string
	key       string
	finalURL  string
}

var errRangeIgnored = errors.New("range ignored after probe")

func Download(ctx context.Context, cfg Config) error {
	u, err := url.Parse(cfg.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.Fragment != "" {
		return errors.New("URL must be an absolute HTTP or HTTPS URL without embedded credentials or fragment")
	}
	if cfg.Output == "" || cfg.Parts < 1 || cfg.Parts > 32 {
		return errors.New("output is required and parts must be between 1 and 32")
	}
	expected, err := NormalizeSHA256(cfg.ExpectedSHA256)
	if err != nil {
		return err
	}
	cfg.ExpectedSHA256 = expected
	if cfg.ExpectedSize != nil && *cfg.ExpectedSize < 0 {
		return errors.New("expected size must be non-negative")
	}
	if err := cfg.ExpectedPieces.Validate(cfg.ExpectedSize); err != nil {
		return err
	}
	if cfg.Limiter != nil && cfg.BandwidthLimit != 0 {
		return errors.New("set either bandwidth limit or a shared limiter")
	}
	limiter := cfg.Limiter
	if limiter == nil {
		limiter, err = NewBandwidthLimiter(cfg.BandwidthLimit)
		if err != nil {
			return err
		}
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
	tracker := newProgressTracker(cfg.OnProgress)
	tracker.limiter = limiter
	tracker.globalLimiter = cfg.GlobalLimiter
	if meta.size > 1 && meta.validator != "" && cfg.Parts > 1 {
		tracker.set(0, meta.size)
	} else {
		tracker.set(0, 0)
	}
	forceSingle := false
	if cfg.ResumePath != "" && meta.size > 1 && meta.validator != "" && cfg.Parts > 1 {
		err := downloadResumable(ctx, cfg, client, meta, tracker)
		if err == nil || !errors.Is(err, errRangeIgnored) {
			return err
		}
		// A changed origin can turn If-Range into a full 200 response. Never
		// combine the old partial with that response; start a fresh full GET.
		forceSingle = true
	}
	// A server may temporarily stop honoring ranges or omit its validator.
	// The complete GET uses a separate temporary inode, so keep previously
	// verified ranges until that full transfer is actually published. If the
	// full GET fails, a later attempt can still resume the saved partial.
	tmp, err := os.CreateTemp(filepath.Dir(cfg.Output), ".dexo-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if meta.size > 1 && meta.validator != "" && cfg.Parts > 1 && !forceSingle {
		err = parallel(ctx, client, cfg.URL, tmp, meta, cfg.Parts, tracker)
		if errors.Is(err, errRangeIgnored) {
			// Discard every ranged byte before requesting one complete response.
			if err = tmp.Truncate(0); err == nil {
				_, err = tmp.Seek(0, io.SeekStart)
			}
			if err == nil {
				tracker.set(0, 0)
				err = single(ctx, client, cfg.URL, tmp, tracker)
			}
		}
	} else {
		tracker.set(0, 0)
		err = single(ctx, client, cfg.URL, tmp, tracker)
	}
	if err != nil {
		tracker.set(0, tracker.total())
		return err
	}
	if err := tmp.Sync(); err != nil {
		tracker.set(0, tracker.total())
		return err
	}
	if err := verifySHA256(tmp, cfg.ExpectedSHA256); err != nil {
		tracker.set(0, tracker.total())
		return err
	}
	if err := verifySize(tmp, cfg.ExpectedSize); err != nil {
		tracker.set(0, tracker.total())
		return err
	}
	if err := cfg.ExpectedPieces.Verify(tmp); err != nil {
		tracker.set(0, tracker.total())
		return err
	}
	if err := tmp.Close(); err != nil {
		tracker.set(0, tracker.total())
		return err
	}
	if err := ctx.Err(); err != nil {
		tracker.set(0, tracker.total())
		return err
	}
	// Both paths are in the same directory. Link publishes the complete inode
	// without replacing a destination created while the transfer was running.
	if err := os.Link(tmp.Name(), cfg.Output); err != nil {
		tracker.set(0, tracker.total())
		return fmt.Errorf("publish download: %w", err)
	}
	if cfg.ResumePath != "" {
		_ = os.Remove(cfg.ResumePath)
		_ = os.Remove(cfg.ResumePath + ".json")
	}
	tracker.set(tracker.done(), tracker.done())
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
	resp, err := DoWithRetry(ctx, client, req)
	if err != nil {
		return resource{}, err
	}
	defer resp.Body.Close()
	if err := requireIdentityEncoding(resp); err != nil {
		return resource{}, err
	}
	if resp.StatusCode == http.StatusOK {
		return resource{}, nil
	}
	// An empty resource cannot satisfy bytes=0-0. RFC 9110 permits a 416
	// response with this exact unsatisfied range, so fetch it as one stream.
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && strings.TrimSpace(resp.Header.Get("Content-Range")) == "bytes */0" {
		return resource{}, nil
	}
	if resp.StatusCode != http.StatusPartialContent {
		return resource{}, fmt.Errorf("probe returned %s", resp.Status)
	}
	// RFC 9110 permits a 206 response to omit the complete representation
	// length. We cannot divide or resume that resource safely, but a fresh
	// full GET can still stream it as a single download.
	if strings.TrimSpace(resp.Header.Get("Content-Range")) == "bytes 0-0/*" {
		return resource{}, nil
	}
	start, end, size, err := parseContentRange(resp.Header.Get("Content-Range"))
	if err != nil || start != 0 || end != 0 || size < 1 {
		return resource{}, errors.New("invalid probe Content-Range")
	}
	meta := resource{size: size, finalURL: rawURL}
	if resp.Request != nil && resp.Request.URL != nil {
		meta.finalURL = resp.Request.URL.String()
	}
	meta.validator, meta.key = rangeValidator(resp)
	return meta, nil
}

// Combining partial responses requires a strong validator. An HTTP date is
// implicitly weak unless the response Date is sufficiently later; it must
// also not be used for If-Range when the response supplied an entity tag.
func rangeValidator(resp *http.Response) (string, string) {
	if etag := resp.Header.Get("ETag"); etag != "" {
		if strongETag(etag) {
			return etag, "ETag"
		}
		return "", ""
	}
	modified := resp.Header.Get("Last-Modified")
	date := resp.Header.Get("Date")
	if modified == "" || date == "" {
		return "", ""
	}
	modifiedAt, err := http.ParseTime(modified)
	if err != nil {
		return "", ""
	}
	responseAt, err := http.ParseTime(date)
	if err != nil || responseAt.Sub(modifiedAt) < time.Minute {
		return "", ""
	}
	return modified, "Last-Modified"
}

func strongETag(etag string) bool {
	if len(etag) < 2 || etag[0] != '"' || etag[len(etag)-1] != '"' {
		return false
	}
	for i := 1; i < len(etag)-1; i++ {
		c := etag[i]
		if c != '!' && (c < '#' || c > '~') && c < 0x80 {
			return false
		}
	}
	return true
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

func requireIdentityEncoding(resp *http.Response) error {
	encoding := strings.TrimSpace(resp.Header.Get("Content-Encoding"))
	if resp.Uncompressed || (encoding != "" && !strings.EqualFold(encoding, "identity")) {
		return fmt.Errorf("server returned unsupported Content-Encoding %q", encoding)
	}
	return nil
}

func parallel(parent context.Context, client *http.Client, rawURL string, file *os.File, meta resource, parts int, tracker *progressTracker) error {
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
			if _, err := fetchPart(ctx, client, rawURL, file, meta, start, end, tracker); err != nil {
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

func fetchPart(ctx context.Context, client *http.Client, rawURL string, file *os.File, meta resource, start, end int64, tracker *progressTracker) (int64, error) {
	for attempt := 0; attempt < maxHTTPAttempts; attempt++ {
		written, err := fetchPartOnce(ctx, client, rawURL, file, meta, start, end, tracker)
		if err == nil || attempt == maxHTTPAttempts-1 || !retryableBodyError(err) {
			return written, err
		}
		tracker.add(-written, true)
		if err := waitRetry(ctx, retryDelay(attempt, nil)); err != nil {
			return 0, err
		}
	}
	return 0, errors.New("range retry loop ended unexpectedly")
}

func fetchPartOnce(ctx context.Context, client *http.Client, rawURL string, file *os.File, meta resource, start, end int64, tracker *progressTracker) (int64, error) {
	req, err := newRequest(ctx, rawURL)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	req.Header.Set("If-Range", meta.validator)
	resp, err := DoWithRetry(ctx, client, req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if err := requireIdentityEncoding(resp); err != nil {
		return 0, err
	}
	if resp.StatusCode == http.StatusOK {
		return 0, fmt.Errorf("%w: range %d-%d returned %s", errRangeIgnored, start, end, resp.Status)
	}
	if resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("range %d-%d returned %s", start, end, resp.Status)
	}
	finalURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	if finalURL != meta.finalURL {
		return 0, fmt.Errorf("range %d-%d redirected to a different resource", start, end)
	}
	a, b, total, err := parseContentRange(resp.Header.Get("Content-Range"))
	if err != nil || a != start || b != end || total != meta.size || resp.Header.Get(meta.key) != meta.validator {
		return 0, fmt.Errorf("range %d-%d changed or returned invalid metadata", start, end)
	}
	w := &trackingWriter{writer: io.NewOffsetWriter(file, start), tracker: tracker}
	if _, err := io.CopyN(w, tracker.reader(ctx, resp.Body), end-start+1); err != nil {
		return w.written, err
	}
	var extra [1]byte
	if n, err := resp.Body.Read(extra[:]); n != 0 {
		return w.written, fmt.Errorf("range %d-%d returned extra data", start, end)
	} else if err != nil && !errors.Is(err, io.EOF) {
		return w.written, err
	}
	return w.written, nil
}

func single(ctx context.Context, client *http.Client, rawURL string, file *os.File, tracker *progressTracker) error {
	for attempt := 0; attempt < maxHTTPAttempts; attempt++ {
		if attempt > 0 {
			if err := file.Truncate(0); err != nil {
				return err
			}
			if _, err := file.Seek(0, io.SeekStart); err != nil {
				return err
			}
			tracker.set(0, 0)
		}
		err := singleOnce(ctx, client, rawURL, file, tracker)
		if err == nil || attempt == maxHTTPAttempts-1 || !retryableBodyError(err) {
			return err
		}
		if err := waitRetry(ctx, retryDelay(attempt, nil)); err != nil {
			return err
		}
	}
	return errors.New("download retry loop ended unexpectedly")
}

func singleOnce(ctx context.Context, client *http.Client, rawURL string, file *os.File, tracker *progressTracker) error {
	req, err := newRequest(ctx, rawURL)
	if err != nil {
		return err
	}
	resp, err := DoWithRetry(ctx, client, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := requireIdentityEncoding(resp); err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned %s", resp.Status)
	}
	if resp.ContentLength > 0 {
		tracker.setTotal(resp.ContentLength)
	}
	w := &trackingWriter{writer: file, tracker: tracker}
	// A declared zero-length body is as binding as a positive length. Some
	// custom transports expose an invalid body despite that declaration;
	// never publish those bytes as a successful download.
	if resp.ContentLength > 0 || (resp.ContentLength == 0 && resp.Header.Get("Content-Length") != "") {
		if _, err := io.CopyN(w, tracker.reader(ctx, resp.Body), resp.ContentLength); err != nil {
			return err
		}
		var extra [1]byte
		if n, err := resp.Body.Read(extra[:]); n != 0 {
			return errors.New("download returned more bytes than Content-Length")
		} else if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		return nil
	}
	_, err = io.Copy(w, tracker.reader(ctx, resp.Body))
	return err
}
