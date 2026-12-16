// SPDX-License-Identifier: Apache-2.0

package nettools

import (
	"container/list"
	"sync"
	"time"
)

// ClientThrottle limits requests from each host within a rolling minute.
// It retains at most maxHosts hosts and needs no background goroutine.
type ClientThrottle struct {
	mu       sync.Mutex
	limit    int
	capacity int
	clock    func() time.Time
	order    *list.List
	hosts    map[string]*list.Element
}

type hostRecord struct {
	name  string
	times []time.Time
}

// NewThrottler creates a bounded, per-host request limiter.
func NewThrottler(maxPerMinute int, maxHosts int64) *ClientThrottle {
	capacity := int(maxHosts)
	if maxHosts < 1 {
		capacity = 0
	} else if int64(capacity) != maxHosts {
		capacity = int(^uint(0) >> 1)
	}
	return &ClientThrottle{
		limit: maxPerMinute, capacity: capacity, clock: time.Now,
		order: list.New(), hosts: make(map[string]*list.Element),
	}
}

// CheckBlock reports whether this host may send another request. A denied
// request does not extend the host's one-minute window.
func (t *ClientThrottle) CheckBlock(host string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.limit <= 0 || t.capacity <= 0 || host == "" {
		return false
	}
	now := t.clock()
	entry := t.hosts[host]
	if entry == nil {
		if len(t.hosts) == t.capacity {
			oldest := t.order.Back()
			delete(t.hosts, oldest.Value.(*hostRecord).name)
			t.order.Remove(oldest)
		}
		entry = t.order.PushFront(&hostRecord{name: host})
		t.hosts[host] = entry
	} else {
		t.order.MoveToFront(entry)
	}
	record := entry.Value.(*hostRecord)
	first := 0
	for first < len(record.times) && !record.times[first].After(now.Add(-time.Minute)) {
		first++
	}
	record.times = record.times[first:]
	if len(record.times) >= t.limit {
		return false
	}
	record.times = append(record.times, now)
	return true
}

// Stop releases retained state. There is no background worker to stop.
func (t *ClientThrottle) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.order.Init()
	clear(t.hosts)
}
