// SPDX-License-Identifier: Apache-2.0
// Package ratelimit provides the small reservation-based byte bucket used by
// Dexo's Rain fork. This implementation was written independently for Dexo.
package ratelimit

import (
	"math"
	"sync"
	"time"
)

// Bucket reserves tokens for concurrent callers. Tokens may become negative
// when callers reserve future capacity; Take returns the delay for that
// reservation without sleeping.
type Bucket struct {
	mu        sync.Mutex
	rate      float64
	capacity  float64
	available float64
	last      time.Time
	now       func() time.Time
}

// NewBucketWithRate starts with a full bucket. rate is tokens per second.
func NewBucketWithRate(rate float64, capacity int64) *Bucket {
	if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) || capacity <= 0 {
		panic("rate and capacity must be positive and finite")
	}
	now := time.Now
	return &Bucket{rate: rate, capacity: float64(capacity), available: float64(capacity), last: now(), now: now}
}

// Take reserves count tokens and returns how long until they are available.
// Reservations are irreversible, matching the way Rain uses this API.
func (b *Bucket) Take(count int64) time.Duration {
	if count <= 0 {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	if now.After(b.last) {
		b.available = math.Min(b.capacity, b.available+now.Sub(b.last).Seconds()*b.rate)
		b.last = now
	}
	b.available -= float64(count)
	if b.available >= 0 {
		return 0
	}
	wait := -b.available / b.rate * float64(time.Second)
	if wait >= float64(math.MaxInt64) {
		return time.Duration(math.MaxInt64)
	}
	return time.Duration(math.Ceil(wait))
}
