// Package task 调度自动解析任务，控制并发、冷却和临时文件生命周期。
package task

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/AlonaBot/AlonaBot/sdk/permission"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/delivery"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/exception"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/bilibili"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

const tempPrefix = "alonabot-video-"

// Runner 按插件实例共享在途任务和冷却记录，零值可用。
type Runner struct{ jobs jobGate }

// Submit 仅向后台传递当前平台所需的选项，队列已满时跳过自动解析。
func (p *Runner) Submit(c *sdk.MessageContext, item parser.Match, cfg config.Config) error {
	opts, err := cfg.Options(item.Platform)
	if err != nil {
		return err
	}
	job := request{
		item: item, options: opts,
		timeout:       time.Duration(cfg.TimeoutSeconds) * time.Second,
		window:        time.Duration(cfg.DedupSeconds) * time.Second,
		maxConcurrent: cfg.MaxConcurrent,
		deliveryMode:  cfg.Delivery,
	}
	err = c.Continue(func(next *sdk.ContinuationContext) error { return p.process(next, job) })
	if errcode.Of(err) == errcode.ResourceExhausted {
		return nil
	}
	return err
}

type request struct {
	item            parser.Match
	options         video.Options
	timeout, window time.Duration
	maxConcurrent   int
	deliveryMode    string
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
func (p *Runner) process(c *sdk.ContinuationContext, job request) error {
	item := job.item
	// 图文混排链接可能只有图片，仅明确的视频链接需要失败提示。
	fail := func(text string) error {
		if c.Err() != nil || !item.DefiniteVideo() {
			return nil
		}
		return c.Reply(text)
	}

	// 1. 按实例、会话和视频去重，同时申请插件的并发名额。
	key := jobKey{c.Instance(), c.Session(), item.Key()}
	result := p.jobs.start(key, job.maxConcurrent, time.Now())
	if result != jobStarted {
		if result == jobDuplicate {
			return fail(exception.Duplicate)
		}
		return fail(exception.Busy)
	}
	var cooldown time.Duration
	defer func() { p.jobs.finish(key, cooldown) }()

	// 2. 在独立目录中解析视频，下载和上传共用同一超时预算。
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
	file, err := job.parse(ctx, c, dir, func(original link.Link) bool {
		canonical := jobKey{key.instance, key.session, original.Key()}
		if !p.jobs.rekey(key, canonical, time.Now()) {
			return false
		}
		key = canonical
		return true
	})
	reason := video.Reason(err)
	if err != nil && ctx.Err() != nil {
		reason = diagnostic.Reason(ctx.Err())
	}
	diagnostic.Record(ctx, "parse", start, reason)
	if err != nil {
		return fail(exception.Fetch(ctx, err))
	}

	// 3. 只对送达或结果未知的任务保留冷却记录。
	hold, hint := delivery.Send(ctx, c, file, job.deliveryMode)
	if hold {
		cooldown = job.window
	}
	if hint != "" {
		return fail(hint)
	}
	return nil
}
