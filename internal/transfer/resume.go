package transfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// A part is durable only after its bytes are synced and its hash is recorded.
// In-flight bytes are never trusted after a process restart.
type savedPart struct {
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	Hash  string `json:"sha256,omitempty"`
	Done  bool   `json:"done"`
}

type resumeManifest struct {
	URL          string      `json:"url"`
	FinalURL     string      `json:"final_url"`
	Size         int64       `json:"size"`
	Validator    string      `json:"validator"`
	ValidatorKey string      `json:"validator_key"`
	Parts        []savedPart `json:"parts"`
}

func plannedParts(size int64, count int) []savedPart {
	if int64(count) > size {
		count = int(size)
	}
	parts := make([]savedPart, count)
	for i := range parts {
		parts[i] = savedPart{Start: size * int64(i) / int64(count), End: size*int64(i+1)/int64(count) - 1}
	}
	return parts
}

func newManifest(cfg Config, meta resource) resumeManifest {
	return resumeManifest{URL: cfg.URL, FinalURL: meta.finalURL, Size: meta.size, Validator: meta.validator, ValidatorKey: meta.key, Parts: plannedParts(meta.size, cfg.Parts)}
}

func matchingManifest(saved, current resumeManifest) bool {
	if saved.URL != current.URL || saved.FinalURL != current.FinalURL || saved.Size != current.Size || saved.Validator != current.Validator || saved.ValidatorKey != current.ValidatorKey || len(saved.Parts) != len(current.Parts) {
		return false
	}
	for i, p := range saved.Parts {
		if p.Start != current.Parts[i].Start || p.End != current.Parts[i].End {
			return false
		}
	}
	return true
}

func downloadResumable(ctx context.Context, cfg Config, client *http.Client, meta resource, tracker *progressTracker) error {
	manifestPath := cfg.ResumePath + ".json"
	want := newManifest(cfg, meta)
	file, manifest, err := openResume(cfg.ResumePath, manifestPath, want)
	if err != nil {
		return err
	}
	defer file.Close()
	var saved int64
	for _, p := range manifest.Parts {
		if p.Done {
			saved += p.End - p.Start + 1
		}
	}
	tracker.set(saved, meta.size)
	if err := fetchRemaining(ctx, client, cfg.URL, file, meta, manifestPath, &manifest, tracker); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := verifySHA256(file, cfg.ExpectedSHA256); err != nil {
		_ = file.Close()
		_ = os.Remove(cfg.ResumePath)
		_ = os.Remove(manifestPath)
		tracker.set(0, meta.size)
		return err
	}
	if err := verifySize(file, cfg.ExpectedSize); err != nil {
		_ = file.Close()
		_ = os.Remove(cfg.ResumePath)
		_ = os.Remove(manifestPath)
		tracker.set(0, meta.size)
		return err
	}
	if err := cfg.ExpectedPieces.Verify(file); err != nil {
		_ = file.Close()
		_ = os.Remove(cfg.ResumePath)
		_ = os.Remove(manifestPath)
		tracker.set(0, meta.size)
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Linking publishes a complete file without overwriting a new destination.
	if err := os.Link(cfg.ResumePath, cfg.Output); err != nil {
		return fmt.Errorf("publish download: %w", err)
	}
	_ = os.Remove(cfg.ResumePath)
	_ = os.Remove(manifestPath)
	tracker.set(meta.size, meta.size)
	return nil
}

func openResume(partPath, manifestPath string, want resumeManifest) (*os.File, resumeManifest, error) {
	saved, err := readManifest(manifestPath)
	if err == nil && matchingManifest(saved, want) {
		info, statErr := os.Lstat(partPath)
		if statErr == nil && info.Mode().IsRegular() && info.Size() == want.Size {
			file, openErr := os.OpenFile(partPath, os.O_RDWR, 0600)
			if openErr != nil {
				return nil, resumeManifest{}, openErr
			}
			for i := range saved.Parts {
				if !saved.Parts[i].Done {
					continue
				}
				hash, hashErr := hashPart(file, saved.Parts[i])
				if hashErr != nil || hash != saved.Parts[i].Hash {
					saved.Parts[i].Done = false
					saved.Parts[i].Hash = ""
				}
			}
			if err := writeManifest(manifestPath, saved); err != nil {
				file.Close()
				return nil, resumeManifest{}, err
			}
			return file, saved, nil
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		// A damaged or incompatible manifest is discarded with its partial.
		var pathError *os.PathError
		if errors.As(err, &pathError) {
			return nil, resumeManifest{}, err
		}
	}
	if err := os.Remove(partPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, resumeManifest{}, err
	}
	if err := os.Remove(manifestPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, resumeManifest{}, err
	}
	file, err := os.OpenFile(partPath, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, resumeManifest{}, err
	}
	if err := file.Truncate(want.Size); err != nil {
		file.Close()
		os.Remove(partPath)
		return nil, resumeManifest{}, err
	}
	if err := writeManifest(manifestPath, want); err != nil {
		file.Close()
		os.Remove(partPath)
		return nil, resumeManifest{}, err
	}
	return file, want, nil
}

func readManifest(path string) (resumeManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return resumeManifest{}, err
	}
	var m resumeManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return resumeManifest{}, err
	}
	return m, nil
}

func writeManifest(path string, m resumeManifest) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".dexo-manifest-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func hashPart(file *os.File, p savedPart) (string, error) {
	h := sha256.New()
	n, err := io.Copy(h, io.NewSectionReader(file, p.Start, p.End-p.Start+1))
	if err != nil {
		return "", err
	}
	if n != p.End-p.Start+1 {
		return "", io.ErrUnexpectedEOF
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fetchRemaining(parent context.Context, client *http.Client, rawURL string, file *os.File, meta resource, manifestPath string, manifest *resumeManifest, tracker *progressTracker) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	errs := make(chan error, len(manifest.Parts))
	for i := range manifest.Parts {
		if manifest.Parts[i].Done {
			continue
		}
		p := manifest.Parts[i]
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			written, err := fetchPart(ctx, client, rawURL, file, meta, p.Start, p.End, tracker)
			if err != nil {
				tracker.add(-written, true)
				errs <- err
				cancel()
				return
			}
			if err := file.Sync(); err != nil {
				tracker.add(-written, true)
				errs <- err
				cancel()
				return
			}
			hash, err := hashPart(file, p)
			if err != nil {
				tracker.add(-written, true)
				errs <- err
				cancel()
				return
			}
			mu.Lock()
			manifest.Parts[index].Done = true
			manifest.Parts[index].Hash = hash
			err = writeManifest(manifestPath, *manifest)
			if err != nil {
				manifest.Parts[index].Done = false
				manifest.Parts[index].Hash = ""
			}
			mu.Unlock()
			if err != nil {
				tracker.add(-written, true)
				errs <- err
				cancel()
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	if err, ok := <-errs; ok {
		return err
	}
	return parent.Err()
}
