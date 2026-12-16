package transfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// Progress reports bytes received in the current attempt plus verified saved
// parts. Done may decrease if an in-flight part fails and must be retried.
// Total is zero when the server has not supplied a trustworthy length.
type Progress struct {
	Done  int64 `json:"done"`
	Total int64 `json:"total"`
}

type progressTracker struct {
	mu            sync.Mutex
	value         Progress
	callback      func(Progress)
	last          time.Time
	limiter       *BandwidthLimiter
	globalLimiter *BandwidthLimiter
}

func (t *progressTracker) reader(ctx context.Context, source io.Reader) io.Reader {
	return t.limiter.reader(ctx, t.globalLimiter.reader(ctx, source))
}

func newProgressTracker(callback func(Progress)) *progressTracker {
	return &progressTracker{callback: callback}
}

func (t *progressTracker) set(done, total int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.value = Progress{Done: done, Total: total}
	t.emit(true)
}

func (t *progressTracker) setTotal(total int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.value.Total = total
	t.emit(true)
}

func (t *progressTracker) total() int64 { t.mu.Lock(); defer t.mu.Unlock(); return t.value.Total }
func (t *progressTracker) done() int64  { t.mu.Lock(); defer t.mu.Unlock(); return t.value.Done }

func (t *progressTracker) add(delta int64, force bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.value.Done += delta
	if t.value.Done < 0 {
		t.value.Done = 0
	}
	if t.value.Total > 0 && t.value.Done > t.value.Total {
		t.value.Done = t.value.Total
	}
	t.emit(force)
}

func (t *progressTracker) emit(force bool) {
	if t.callback == nil {
		return
	}
	now := time.Now()
	if force || now.Sub(t.last) >= 100*time.Millisecond {
		t.callback(t.value)
		t.last = now
	}
}

type trackingWriter struct {
	writer  io.Writer
	tracker *progressTracker
	written int64
}

func (w *trackingWriter) Write(data []byte) (int, error) {
	n, err := w.writer.Write(data)
	w.written += int64(n)
	w.tracker.add(int64(n), false)
	return n, err
}

func NormalizeSHA256(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if len(value) != 64 {
		return "", errors.New("SHA-256 must contain 64 hexadecimal characters")
	}
	if _, err := hex.DecodeString(value); err != nil {
		return "", errors.New("SHA-256 must contain 64 hexadecimal characters")
	}
	return strings.ToLower(value), nil
}

func verifySHA256(file *os.File, expected string) error {
	if expected == "" {
		return nil
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(file, 0, info.Size())); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != expected {
		return fmt.Errorf("SHA-256 mismatch: expected %s, got %s", expected, got)
	}
	return nil
}
