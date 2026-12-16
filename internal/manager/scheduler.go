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
	for {
		if ctx.Err() != nil {
			return
		}
		m.mu.Lock()
		for ctx.Err() == nil && len(m.cancel) < m.settings.MaxConcurrent {
			next, host := m.nextEligibleLocked(lastHost)
			if next == nil {
				break
			}
			old := cloneJob(*next)
			next.State = Running
			next.UpdatedAt = time.Now().UTC()
			if err := m.saveLocked(); err != nil {
				*next = old
				m.mu.Unlock()
				return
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
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		}
	}
}

func (m *Manager) nextEligibleLocked(lastHost string) (*Job, string) {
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
		if job.State != Queued || stillActive {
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
	if job.Type == "metalink" {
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
