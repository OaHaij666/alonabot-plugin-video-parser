// Package task 调度自动解析任务，控制并发、冷却和临时文件生命周期。
package task

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"time"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/AlonaBot/AlonaBot/sdk/permission"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/coordination"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/delivery"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/exception"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/bilibili"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

const tempPrefix = "alonabot-video-"

// Runner 按插件实例共享在途任务、冷却记录和平台实测结果，零值可用。
type Runner struct {
	jobs   jobGate
	latest map[string]Result // 与并发计数共用 jobs.mu，键仅为已注册的平台名称。
}

// Result 只保留解析完成时间和成败，不记录会话、链接、凭证、原始错误或投递回执。
type Result struct {
	At      time.Time
	Success bool
}

// Snapshot 返回运行批次数和各平台在本实例最近一次解析的结果副本，不触发联网。
func (p *Runner) Snapshot() (int, map[string]Result) {
	p.jobs.mu.Lock()
	defer p.jobs.mu.Unlock()
	return p.jobs.running, maps.Clone(p.latest)
}

func (p *Runner) record(platform string, success bool) {
	p.jobs.mu.Lock()
	defer p.jobs.mu.Unlock()
	if p.latest == nil {
		p.latest = make(map[string]Result)
	}
	p.latest[platform] = Result{At: time.Now(), Success: success}
}

// Submit 与多链接入口共用并发、去重和状态统计。
func (p *Runner) Submit(c *sdk.MessageContext, item parser.Match, cfg config.Config) error {
	return p.SubmitMany(c, []parser.Match{item}, cfg)
}

// continuationSource 只要求当前消息或命令能注册后台回调。
type continuationSource interface {
	Continue(func(*sdk.ContinuationContext) error) error
}

// SubmitMany 在消息或命令回调结束前固定平台选项，每批只注册一个后台回调。
func (p *Runner) SubmitMany(c continuationSource, items []parser.Match, cfg config.Config) error {
	if len(items) == 0 {
		return nil
	}
	jobs, err := requests(items, cfg)
	if err != nil {
		return err
	}
	limit := cfg.MaxConcurrent
	err = c.Continue(func(next *sdk.ContinuationContext) error { return p.run(next, jobs, limit) })
	if errcode.Of(err) == errcode.ResourceExhausted {
		return nil
	}
	return err
}

type request struct {
	claim           *coordination.Claim
	item            parser.Match
	options         video.Options
	timeout, window time.Duration
	deliveryMode    string
}

// run 按消息顺序处理各链接。单条失败不影响后续条目，停止时释放所有未执行的预留。
func (p *Runner) run(c *sdk.ContinuationContext, jobs []request, limit int) error {
	keys := make([]jobKey, len(jobs))
	for i, job := range jobs {
		keys[i] = jobKey{c.Instance(), c.Session(), job.item.Key()}
	}
	states := p.jobs.startMany(keys, limit, time.Now())
	pending := 0
	defer func() {
		for i := pending; i < len(keys); i++ {
			if states[i] == jobStarted {
				p.jobs.finish(keys[i], 0)
			}
		}
	}()
	var failures []error
	busyNotified := false
	for i, job := range jobs {
		if c.Err() != nil {
			break
		}
		if states[i] == jobStarted {
			pending = i + 1 // process 自行释放已开始的条目。
			if err := p.process(c, job, keys[i]); err != nil {
				failures = append(failures, err)
			}
			continue
		}
		if !job.item.DefiniteVideo() {
			continue
		}
		hint := exception.Duplicate
		if states[i] == jobBusy {
			if busyNotified {
				continue
			}
			busyNotified = true
			hint = exception.Busy
		}
		if err := c.Reply(hint); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// parse 仅在执行 B 站管理员私聊任务时读取配置视图中的凭证，不把它写入任务参数。
func (job request) parse(ctx context.Context, c *sdk.ContinuationContext, dir string, claim func(link.Link) bool) (video.File, error) {
	item := job.item
	if p, ok := item.Parser.(*bilibili.Parser); ok {
		var session string
		if c.IsPrivate() && c.Has(permission.Admin) {
			session = config.BilibiliSession(c.Config())
		}
		return p.ParseWithSession(ctx, item.Link, dir, job.options, session, claim)
	}
	return item.Parser.Parse(ctx, item.Link, dir, job.options)
}

// process 在任务目录中下载并回发视频，返回时释放并发名额并清理临时文件。
func (p *Runner) process(c *sdk.ContinuationContext, job request, key jobKey) error {
	item := job.item
	// 图文混排链接可能只有图片，仅明确的视频链接需要失败提示。
	fail := func(text string) error {
		if c.Err() != nil || !item.DefiniteVideo() {
			return nil
		}
		return c.Reply(text)
	}

	var cooldown time.Duration
	defer func() { p.jobs.finish(key, cooldown) }()

	// 1. 在独立目录中解析视频，下载和上传共用同一超时预算。
	trace := diagnostic.Start(c, item.Platform)
	start := time.Now()
	dir, err := os.MkdirTemp("", tempPrefix)
	if err != nil {
		diagnostic.Record(trace, "prepare", start, "temp_dir_failed")
		return fail(exception.PrepareFailed)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			slog.WarnContext(trace, "清理临时视频文件失败", "platform", item.Platform)
		}
	}()

	ctx, cancel := context.WithTimeout(trace, job.timeout)
	defer cancel()
	duplicate := false
	file, err := job.parse(ctx, c, dir, func(original link.Link) bool {
		canonical := jobKey{key.instance, key.session, original.Key()}
		if !p.jobs.rekey(key, canonical, time.Now()) {
			duplicate = true
			return false
		}
		key = canonical
		return true
	})
	if duplicate {
		return nil
	}
	p.record(item.Platform, err == nil)
	reason := video.Reason(err)
	if err != nil && ctx.Err() != nil {
		reason = diagnostic.Reason(ctx.Err())
	}
	diagnostic.Record(ctx, "parse", start, reason)
	if err != nil {
		return fail(exception.Fetch(ctx, err))
	}

	// 2. 只对送达或结果未知的任务保留冷却记录。
	var confirm func(context.Context) bool
	var checkErr error
	if job.claim != nil {
		confirm = func(ctx context.Context) bool { checkErr = job.claim.Confirm(ctx); return checkErr == nil }
	}
	hold, hint := delivery.Send(ctx, c, file, job.deliveryMode, confirm)
	if checkErr != nil {
		return checkErr
	}
	if hold {
		cooldown = job.window
		if job.claim != nil {
			if err := job.claim.Hold(c, hint == ""); err != nil {
				return err
			}
		}
	}
	if hint != "" {
		return fail(hint)
	}
	// 只有明确送达才发送可选摘要。摘要失败不撤销已有冷却，也不重新投递媒体。
	if hold && job.options.ShowSummary && ctx.Err() == nil {
		if text := delivery.Summary(file.Info); text != "" {
			start := time.Now()
			diagnostic.Record(ctx, "summary", start, diagnostic.Reason(c.Reply(text)))
		}
	}
	return nil
}

// requests 固定本批次的解析与发送参数，不在认领后重新读取热更新配置。
func requests(items []parser.Match, cfg config.Config) ([]request, error) {
	jobs := make([]request, 0, len(items))
	for _, item := range items {
		opts, err := cfg.Options(item.Platform)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, request{
			item: item, options: opts, deliveryMode: cfg.Delivery,
			timeout: time.Duration(cfg.TimeoutSeconds) * time.Second,
			window:  time.Duration(cfg.DedupSeconds) * time.Second,
		})
	}
	return jobs, nil
}
