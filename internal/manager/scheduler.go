package manager

import (
	"context"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// runScheduler starts the oldest queued job for each host in round-robin
// order. Active jobs retain their slots while a pause or cancel winds down.
func (m *Manager) runScheduler(ctx context.Context) {
	var workers sync.WaitGroup
	defer workers.Wait()
	lastHost := ""
	saveRetry := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		m.mu.Lock()
		saveFailed := false
		for ctx.Err() == nil && !m.stopping && len(m.cancel) < m.settings.MaxConcurrent {
			next, host := m.nextEligibleLockedAt(lastHost, time.Now())
			if next == nil {
				break
			}
			old := cloneJob(*next)
			next.State = Running
			next.UpdatedAt = time.Now().UTC()
			if err := m.saveLocked(); err != nil {
				*next = old
				saveFailed = true
				break
			}
			job := cloneJob(*next)
			jobCtx, stop := context.WithCancel(ctx)
			m.cancel[job.ID] = stop
			workers.Add(1)
			go func() {
				defer workers.Done()
				m.executeJob(ctx, jobCtx, job, stop)
			}()
			lastHost = host
		}
		// Future jobs need a timer even when no new queue event arrives.
		// Running workers and settings changes signal wake separately.
		due, hasDue := m.nextDueLocked(time.Now())
		m.mu.Unlock()
		if saveFailed {
			// A transient storage failure must not permanently stop the queue.
			// Keep the job queued until its running state can be saved, and avoid
			// spinning against a full disk or unavailable state directory.
			timer := time.NewTimer(saveRetry)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			saveRetry = min(saveRetry*2, 8*time.Second)
			continue
		}
		saveRetry = time.Second
		var timer *time.Timer
		var timerC <-chan time.Time
		if hasDue {
			timer = time.NewTimer(time.Until(due))
			timerC = timer.C
		}
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return
		case <-m.wake:
		case <-timerC:
		}
		if timer != nil {
			timer.Stop()
		}
	}
}

func (m *Manager) nextEligibleLocked(lastHost string) (*Job, string) {
	return m.nextEligibleLockedAt(lastHost, time.Now())
}

func (m *Manager) nextEligibleLockedAt(lastHost string, now time.Time) (*Job, string) {
	active := make(map[string]int)
	for id := range m.cancel {
		if job := m.jobs[id]; job != nil {
			for _, host := range jobHosts(job) {
				active[host]++
			}
		}
	}
	oldest := make(map[string]*Job)
	for _, job := range m.jobs {
		_, stillActive := m.cancel[job.ID]
		if job.State != Queued || stillActive || (job.NotBefore != nil && now.Before(*job.NotBefore)) {
			continue
		}
		hosts := jobHosts(job)
		eligible := true
		for _, host := range hosts {
			if active[host] >= m.settings.PerHost {
				eligible = false
				break
			}
		}
		if !eligible {
			continue
		}
		host := hosts[0]
		if current := oldest[host]; current == nil || jobLess(job, current) {
			oldest[host] = job
		}
	}
	if len(oldest) == 0 {
		return nil, ""
	}
	if lastHost == "" {
		var next *Job
		var host string
		for key, job := range oldest {
			if next == nil || jobLess(job, next) {
				next, host = job, key
			}
		}
		return next, host
	}
	keys := make([]string, 0, len(oldest))
	for host := range oldest {
		keys = append(keys, host)
	}
	sort.Strings(keys)
	index := sort.Search(len(keys), func(i int) bool { return keys[i] > lastHost })
	if index == len(keys) {
		index = 0
	}
	return oldest[keys[index]], keys[index]
}

// nextDueLocked ignores jobs that are paused, canceled, failed, or already due.
// Once a due job is blocked by a host/global slot, worker completion wakes us.
func (m *Manager) nextDueLocked(now time.Time) (time.Time, bool) {
	var earliest time.Time
	for _, job := range m.jobs {
		if job.State != Queued || job.NotBefore == nil || !now.Before(*job.NotBefore) {
			continue
		}
		if earliest.IsZero() || job.NotBefore.Before(earliest) {
			earliest = *job.NotBefore
		}
	}
	return earliest, !earliest.IsZero()
}

func jobLess(a, b *Job) bool {
	if a.CreatedAt.Equal(b.CreatedAt) {
		return a.ID < b.ID
	}
	return a.CreatedAt.Before(b.CreatedAt)
}

func jobHosts(job *Job) []string {
	hosts := make([]string, 0, 1)
	seen := make(map[string]bool)
	add := func(rawURL string) {
		u, err := url.Parse(rawURL)
		if err != nil {
			return
		}
		host := strings.ToLower(u.Hostname())
		if host != "" && !seen[host] {
			hosts = append(hosts, host)
			seen[host] = true
		}
	}
	if job.Type == "file" {
		add(job.URL)
		for _, mirror := range job.Mirrors {
			add(mirror)
		}
	} else if job.Type == "metalink" {
		for _, file := range job.Metalink {
			for _, mirror := range file.Mirrors {
				add(mirror.URL)
			}
		}
	} else {
		add(job.URL)
	}
	if len(hosts) == 0 {
		add(job.URL)
	}
	if len(hosts) == 0 {
		return []string{"unknown"}
	}
	return hosts
}
