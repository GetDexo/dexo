package transfer

import (
	"context"
	"errors"
	"io"
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// BandwidthLimiter shares one token bucket across all readers given the same
// instance. Rate is bytes per second; zero means no limit.
type BandwidthLimiter struct {
	mu        sync.Mutex
	rate      float64
	burst     int
	tokens    float64
	last      time.Time
	unlimited atomic.Bool
}

// NewDynamicBandwidthLimiter retains a limiter at zero rate so active readers
// observe later global setting changes. The zero-rate read path does no waiting.
func NewDynamicBandwidthLimiter(bytesPerSecond int64) (*BandwidthLimiter, error) {
	l := &BandwidthLimiter{}
	if err := l.SetRate(bytesPerSecond); err != nil {
		return nil, err
	}
	return l, nil
}

// SetRate changes the shared cap for existing and future readers.
func (l *BandwidthLimiter) SetRate(bytesPerSecond int64) error {
	if bytesPerSecond < 0 {
		return errors.New("bandwidth limit must be non-negative bytes per second")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if bytesPerSecond == 0 {
		l.rate, l.burst, l.tokens = 0, 0, 0
		l.unlimited.Store(true)
		return nil
	}
	burst := bytesPerSecond / 4
	if burst < 1 {
		burst = 1
	}
	if burst > 32<<10 {
		burst = 32 << 10
	}
	l.rate, l.burst, l.tokens, l.last = float64(bytesPerSecond), int(burst), float64(burst), time.Now()
	l.unlimited.Store(false)
	return nil
}

func NewBandwidthLimiter(bytesPerSecond int64) (*BandwidthLimiter, error) {
	if bytesPerSecond < 0 {
		return nil, errors.New("bandwidth limit must be non-negative bytes per second")
	}
	if bytesPerSecond == 0 {
		return nil, nil
	}
	burst := bytesPerSecond / 4
	if burst < 1 {
		burst = 1
	}
	if burst > 32<<10 {
		burst = 32 << 10
	}
	return &BandwidthLimiter{rate: float64(bytesPerSecond), burst: int(burst), tokens: float64(burst), last: time.Now()}, nil
}

func (l *BandwidthLimiter) reader(ctx context.Context, source io.Reader) io.Reader {
	if l == nil {
		return source
	}
	return &limitedReader{ctx: ctx, source: source, limiter: l}
}

type limitedReader struct {
	ctx     context.Context
	source  io.Reader
	limiter *BandwidthLimiter
}

func (r *limitedReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.limiter.unlimited.Load() {
		return r.source.Read(p)
	}
	r.limiter.mu.Lock()
	burst := r.limiter.burst
	r.limiter.mu.Unlock()
	if burst == 0 {
		return r.source.Read(p)
	}
	if len(p) > burst {
		p = p[:burst]
	}
	if err := r.limiter.take(r.ctx, len(p)); err != nil {
		return 0, err
	}
	n, err := r.source.Read(p)
	if n < len(p) {
		r.limiter.refund(len(p) - n)
	}
	return n, err
}

func (l *BandwidthLimiter) take(ctx context.Context, count int) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		l.mu.Lock()
		if l.rate == 0 {
			l.mu.Unlock()
			return nil
		}
		now := time.Now()
		l.tokens = math.Min(float64(l.burst), l.tokens+now.Sub(l.last).Seconds()*l.rate)
		l.last = now
		if l.tokens >= float64(count) {
			l.tokens -= float64(count)
			l.mu.Unlock()
			return nil
		}
		wait := time.Duration(math.Ceil((float64(count) - l.tokens) / l.rate * float64(time.Second)))
		l.mu.Unlock()
		if err := waitRetry(ctx, wait); err != nil {
			return err
		}
	}
}

func (l *BandwidthLimiter) refund(count int) {
	l.mu.Lock()
	l.tokens = math.Min(float64(l.burst), l.tokens+float64(count))
	l.mu.Unlock()
}
