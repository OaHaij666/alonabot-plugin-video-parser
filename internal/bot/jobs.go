package bot

import (
	"sync"
	"time"
)

const maxRecentJobs = 2048

type jobKey struct {
	instance string
	session  string
	video    string
}

type jobState int

const (
	jobStarted jobState = iota
	jobDuplicate
	jobBusy
)

// In-flight jobs and the recent result cache are separate so eviction cannot admit a duplicate in flight.
type jobGate struct {
	mu     sync.Mutex
	active map[jobKey]struct{}
	recent map[jobKey]time.Time
}

func (g *jobGate) start(key jobKey, maxConcurrent int, now time.Time) jobState {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, running := g.active[key]; running || g.recent[key].After(now) {
		return jobDuplicate
	}
	if len(g.active) >= maxConcurrent {
		return jobBusy
	}
	if g.active == nil {
		g.active = make(map[jobKey]struct{})
	}
	g.active[key] = struct{}{}
	delete(g.recent, key)
	return jobStarted
}

func (g *jobGate) finish(key jobKey, window time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.active, key)
	if window <= 0 {
		return
	}
	if g.recent == nil {
		g.recent = make(map[jobKey]time.Time)
	}
	now := time.Now()
	if len(g.recent) >= maxRecentJobs {
		var oldest jobKey
		var firstExpiry time.Time
		for key, expires := range g.recent {
			if !expires.After(now) {
				delete(g.recent, key)
				continue
			}
			if firstExpiry.IsZero() || expires.Before(firstExpiry) {
				oldest, firstExpiry = key, expires
			}
		}
		if len(g.recent) >= maxRecentJobs {
			delete(g.recent, oldest)
		}
	}
	g.recent[key] = now.Add(window)
}
