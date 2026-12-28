package task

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

// jobGate 分开记录在途任务和发送冷却时间，避免清理冷却记录时误放行重复请求。
type jobGate struct {
	mu     sync.Mutex
	active map[jobKey]struct{}
	recent map[jobKey]time.Time
}

// start 返回 jobStarted 时占用一个并发名额，调用方必须配对调用 finish。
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

// rekey 将已开始的分享任务切换到查得的原稿件，不重复占用并发名额。
// 原稿件已在途或冷却时返回 false，原键仍需由调用方释放。
func (g *jobGate) rekey(from, to jobKey, now time.Time) bool {
	if from == to {
		return true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, running := g.active[to]; running || g.recent[to].After(now) {
		return false
	}
	delete(g.active, from)
	delete(g.recent, to)
	g.active[to] = struct{}{}
	return true
}

// finish 释放名额。正值窗口从任务结束时起算，零值允许立即重试。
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
