package transfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/GetDexo/dexo/internal/piecehash"
)

// ErrMultiSourceUnavailable means the sources cannot safely serve one ranged
// transfer. The caller may try each source as a complete download instead.
var ErrMultiSourceUnavailable = errors.New("concurrent mirrors unavailable")

type mirrorResource struct {
	url  string
	meta resource
}

// DownloadMirrors combines byte ranges from independent HTTP origins only
// when the expected whole-file digest or every ordered piece digest can
// authenticate the result. Each origin is probed and validated separately.
// ResumePath is a dedicated multi-source partial, never a single-origin one.
func DownloadMirrors(ctx context.Context, cfg Config, urls []string) error {
	if len(urls) < 2 || cfg.Parts < 2 || cfg.Parts > 32 || cfg.ResumePath == "" || cfg.Output == "" {
		return ErrMultiSourceUnavailable
	}
	sha, err := NormalizeSHA256(cfg.ExpectedSHA256)
	if err != nil {
		return err
	}
	cfg.ExpectedSHA256 = sha
	if sha == "" && cfg.ExpectedPieces == nil {
		return ErrMultiSourceUnavailable
	}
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
	var sources []mirrorResource
	var size int64
	seen := make(map[string]bool)
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.Fragment != "" || seen[raw] {
			return errors.New("mirrors must be distinct absolute HTTP or HTTPS URLs without credentials or fragments")
		}
		seen[raw] = true
		meta, err := probe(ctx, client, raw)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || meta.size < 2 || meta.validator == "" || (cfg.ExpectedSize != nil && meta.size != *cfg.ExpectedSize) {
			continue
		}
		if size == 0 {
			size = meta.size
		}
		if meta.size == size {
			sources = append(sources, mirrorResource{url: raw, meta: meta})
		}
	}
	if len(sources) < 2 {
		return ErrMultiSourceUnavailable
	}
	if err := cfg.ExpectedPieces.Validate(&size); err != nil {
		return err
	}
	parts := plannedParts(size, cfg.Parts)
	if cfg.ExpectedPieces != nil {
		parts = pieceParts(size, cfg.ExpectedPieces)
	}
	// The expected hashes and complete source identities are part of the
	// manifest key. A changed source set or verification policy starts fresh.
	type sourceIdentity struct{ URL, FinalURL, ValidatorKey, Validator string }
	identity := struct {
		SHA256  string
		Pieces  *piecehash.SHA256
		Sources []sourceIdentity
	}{SHA256: cfg.ExpectedSHA256, Pieces: cfg.ExpectedPieces}
	for _, source := range sources {
		identity.Sources = append(identity.Sources, sourceIdentity{source.url, source.meta.finalURL, source.meta.key, source.meta.validator})
	}
	identityBytes, err := json.Marshal(identity)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(identityBytes)
	want := resumeManifest{URL: "multi:" + hex.EncodeToString(digest[:]), Size: size, Validator: cfg.ExpectedSHA256, ValidatorKey: "SHA-256", Parts: parts}
	manifestPath := cfg.ResumePath + ".json"
	file, manifest, err := openResume(cfg.ResumePath, manifestPath, want)
	if err != nil {
		return err
	}
	defer file.Close()
	if cfg.ExpectedPieces != nil {
		changed := false
		for i := range manifest.Parts {
			if manifest.Parts[i].Done && manifest.Parts[i].Hash != cfg.ExpectedPieces.Hashes[i] {
				manifest.Parts[i].Done = false
				manifest.Parts[i].Hash = ""
				changed = true
			}
		}
		if changed {
			if err := writeManifest(manifestPath, manifest); err != nil {
				return err
			}
		}
	}
	tracker := newProgressTracker(cfg.OnProgress)
	tracker.limiter, tracker.globalLimiter = limiter, cfg.GlobalLimiter
	var saved int64
	for _, p := range manifest.Parts {
		if p.Done {
			saved += p.End - p.Start + 1
		}
	}
	tracker.set(saved, size)
	if err := fetchMirrorParts(ctx, client, file, sources, cfg.Parts, cfg.ExpectedPieces, manifestPath, &manifest, tracker); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := verifySHA256(file, cfg.ExpectedSHA256); err != nil {
		// A whole-file mismatch cannot identify the bad part. Do not trust any
		// of these ranges on the next attempt.
		_ = file.Close()
		_ = os.Remove(cfg.ResumePath)
		_ = os.Remove(manifestPath)
		tracker.set(0, size)
		return err
	}
	if err := verifySize(file, cfg.ExpectedSize); err != nil {
		return err
	}
	if err := cfg.ExpectedPieces.Verify(file); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Link(cfg.ResumePath, cfg.Output); err != nil {
		return fmt.Errorf("publish download: %w", err)
	}
	_ = os.Remove(cfg.ResumePath)
	_ = os.Remove(manifestPath)
	tracker.set(size, size)
	return nil
}

func pieceParts(size int64, hashes *piecehash.SHA256) []savedPart {
	parts := make([]savedPart, len(hashes.Hashes))
	for i := range parts {
		start := int64(i) * hashes.Length
		parts[i] = savedPart{Start: start, End: start + min(hashes.Length, size-start) - 1}
	}
	return parts
}

func fetchMirrorParts(parent context.Context, client *http.Client, file *os.File, sources []mirrorResource, workers int, pieces *piecehash.SHA256, manifestPath string, manifest *resumeManifest, tracker *progressTracker) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	indices := make(chan int)
	pending := make([]int, 0, len(manifest.Parts))
	for index, p := range manifest.Parts {
		if !p.Done {
			pending = append(pending, index)
		}
	}
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	var manifestMu sync.Mutex
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range indices {
				if ctx.Err() != nil {
					return
				}
				p := manifest.Parts[index]
				var partErr error
				for attempt := 0; attempt < len(sources); attempt++ {
					source := sources[(index+attempt)%len(sources)]
					written, err := fetchPart(ctx, client, source.url, file, source.meta, p.Start, p.End, tracker)
					if err == nil {
						var hash string
						hash, err = hashPart(file, p)
						if err == nil && pieces != nil && hash != pieces.Hashes[index] {
							err = fmt.Errorf("SHA-256 piece %d mismatch from %s", index, source.url)
						}
						if err == nil {
							err = file.Sync()
						}
						if err == nil {
							manifestMu.Lock()
							manifest.Parts[index].Done, manifest.Parts[index].Hash = true, hash
							err = writeManifest(manifestPath, *manifest)
							if err != nil {
								manifest.Parts[index].Done, manifest.Parts[index].Hash = false, ""
							}
							manifestMu.Unlock()
						}
					}
					if err == nil {
						partErr = nil
						break
					}
					tracker.add(-written, true)
					partErr = fmt.Errorf("%s range %d-%d: %w", source.url, p.Start, p.End, err)
					if ctx.Err() != nil {
						return
					}
				}
				if partErr != nil {
					select {
					case errs <- partErr:
					default:
					}
					cancel()
					return
				}
			}
		}()
	}
	go func() {
		defer close(indices)
		for _, index := range pending {
			select {
			case indices <- index:
			case <-ctx.Done():
				return
			}
		}
	}()
	wg.Wait()
	select {
	case err := <-errs:
		return err
	default:
		return parent.Err()
	}
}
