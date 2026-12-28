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
	mu      sync.Mutex
	active  map[jobKey]*batch
	running int
	recent  map[jobKey]time.Time
}

// batch 的剩余条目全部释放后才归还并发名额，计数受 jobGate.mu 保护。
type batch struct{ remaining int }

// start 为单条消息申请任务名额。
func (g *jobGate) start(key jobKey, maxConcurrent int, now time.Time) jobState {
	return g.startMany([]jobKey{key}, maxConcurrent, now)[0]
}

// startMany 一次占用一个并发名额，预留每个可处理的链接，防止排队期间被重复提交。
// 调用方须对每个 jobStarted 调用一次 finish，即使未执行就被取消。
func (g *jobGate) startMany(keys []jobKey, maxConcurrent int, now time.Time) []jobState {
	g.mu.Lock()
	defer g.mu.Unlock()
	states := make([]jobState, len(keys))
	group := new(batch)
	for i, key := range keys {
		if g.active[key] != nil || g.recent[key].After(now) {
			states[i] = jobDuplicate
			continue
		}
		if g.running >= maxConcurrent {
			states[i] = jobBusy
			continue
		}
		if g.active == nil {
			g.active = make(map[jobKey]*batch)
		}
		g.active[key] = group
		group.remaining++
		delete(g.recent, key)
	}
	if group.remaining > 0 {
		g.running++
	}
	return states
}

// rekey 将已开始的分享任务切换到查得的原稿件，保留所属批次和并发名额。
// 原稿件已在途或冷却时返回 false，原键仍需由调用方释放。
func (g *jobGate) rekey(from, to jobKey, now time.Time) bool {
	if from == to {
		return true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active[to] != nil || g.recent[to].After(now) {
		return false
	}
	g.active[to] = g.active[from]
	delete(g.active, from)
	delete(g.recent, to)
	return true
}

// finish 释放当前链接，最后一个链接释放批次名额。正值窗口从任务结束时起算，零值允许立即重试。
func (g *jobGate) finish(key jobKey, window time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	group := g.active[key]
	delete(g.active, key)
	group.remaining--
	if group.remaining == 0 {
		g.running--
	}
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
