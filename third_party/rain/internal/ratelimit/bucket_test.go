package ratelimit

import (
	"sync"
	"testing"
	"time"
)

func TestFullBucketRefillAndReservation(t *testing.T) {
	b := NewBucketWithRate(100, 100)
	clock := time.Unix(0, 0)
	b.now = func() time.Time { return clock }
	b.last = clock
	if got := b.Take(100); got != 0 {
		t.Fatalf("initial capacity: %v", got)
	}
	if got := b.Take(50); got != 500*time.Millisecond {
		t.Fatalf("future reservation: %v", got)
	}
	clock = clock.Add(250 * time.Millisecond)
	if got := b.Take(25); got != 500*time.Millisecond {
		t.Fatalf("refill with debt: %v", got)
	}
	clock = clock.Add(10 * time.Second)
	if got := b.Take(100); got != 0 {
		t.Fatalf("idle bucket should be capped and full: %v", got)
	}
	if got := b.Take(1); got != 10*time.Millisecond {
		t.Fatalf("capacity must not exceed 100: %v", got)
	}
}

func TestConcurrentCallersShareOneRate(t *testing.T) {
	b := NewBucketWithRate(100, 100)
	clock := time.Unix(0, 0)
	b.now = func() time.Time { return clock }
	b.last = clock
	const callers = 20
	results := make(chan time.Duration, callers)
	var group sync.WaitGroup
	for i := 0; i < callers; i++ {
		group.Add(1)
		go func() { defer group.Done(); results <- b.Take(10) }()
	}
	group.Wait()
	close(results)
	seen := make(map[time.Duration]int)
	for wait := range results {
		seen[wait]++
	}
	for i := 0; i < callers; i++ {
		want := time.Duration(max(0, i-9)) * 100 * time.Millisecond
		seen[want]--
	}
	for wait, count := range seen {
		if count != 0 {
			t.Fatalf("unexpected reservation count at %v: %d", wait, count)
		}
	}
}

func TestLargeRequestAndInvalidArguments(t *testing.T) {
	b := NewBucketWithRate(10, 10)
	clock := time.Unix(0, 0)
	b.now = func() time.Time { return clock }
	b.last = clock
	if got := b.Take(25); got != 1500*time.Millisecond {
		t.Fatalf("large reservation: %v", got)
	}
	if got := b.Take(0); got != 0 {
		t.Fatalf("zero reservation: %v", got)
	}
	for _, input := range []struct {
		rate float64
		cap  int64
	}{{0, 1}, {1, 0}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("accepted invalid bucket %+v", input)
				}
			}()
			NewBucketWithRate(input.rate, input.cap)
		}()
	}
}
