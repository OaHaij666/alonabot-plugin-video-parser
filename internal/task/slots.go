package task

import (
	"errors"
	"log/slog"
	"time"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/coordination"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/exception"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/share"
)

// SubmitSlots 为同一条群消息注册一个后台回调。仅在首次认领前明确缺少动作时改用独立解析。
func (p *Runner) SubmitSlots(c *sdk.MessageContext, slots []share.Slot, fallback []parser.Match, cfg config.Config) error {
	err := c.Continue(func(next *sdk.ContinuationContext) error {
		board, err := coordination.NewReactions(next)
		if errcode.Of(err) == errcode.Unsupported {
			slog.DebugContext(next, "当前适配器缺少表情动作，使用独立解析")
			jobs, err := requests(fallback, cfg)
			if err != nil {
				return err
			}
			return p.run(next, jobs, cfg.MaxConcurrent)
		}
		if err != nil {
			return err
		}
		if len(slots) == 0 {
			return nil
		}
		event := next.Event()
		contest := coordination.New(board, event.AccountID, event.OccurredAt, slots[0].Single)
		items := make([]parser.Match, len(slots))
		for i, s := range slots {
			items[i] = s.Item
		}
		jobs, err := requests(items, cfg)
		if err != nil {
			return err
		}
		queue := make([]candidate, len(jobs))
		for i, job := range jobs {
			queue[i] = candidate{job: job, position: slots[i].Position}
		}
		return p.compete(next, contest, queue, cfg)
	})
	if errcode.Of(err) == errcode.ResourceExhausted {
		return nil
	}
	return err
}

type candidate struct {
	job      request
	position int
	watch    int // 只观察曾导致退让的表情；消失后仍须重新裁决。
}

// compete 先尝试所有未处理位置，再用至多一个任务超时预算等待补领。等待不占解析名额。
func (p *Runner) compete(c *sdk.ContinuationContext, contest *coordination.Contest, queue []candidate, cfg config.Config) error {
	var failures []error
	quota := cfg.MaxLinks
	var deadline time.Time
	delay := time.Second
	for len(queue) > 0 && quota > 0 && c.Err() == nil {
		pending := queue[:0]
		for _, slot := range queue {
			if quota == 0 || c.Err() != nil {
				break
			}
			if slot.watch != 0 {
				waiting, completed, err := contest.Observe(c, slot.watch)
				if err != nil {
					failures = append(failures, err)
					continue
				}
				if completed {
					continue
				}
				if waiting {
					pending = append(pending, slot)
					continue
				}
			}
			// 先在本机预留资源，再向群里声明；只有实际开始解析才消耗本条消息的额度。
			key := jobKey{c.Instance(), c.Session(), slot.job.item.Key()}
			switch p.jobs.start(key, cfg.MaxConcurrent, time.Now()) {
			case jobDuplicate:
				continue
			case jobBusy:
				if slot.job.item.DefiniteVideo() && deadline.IsZero() {
					failures = append(failures, c.Reply(exception.Busy))
				}
				return errors.Join(failures...)
			}
			claim, watch, err := contest.Try(c, slot.position)
			if claim == nil {
				p.jobs.finish(key, 0)
				if err != nil {
					failures = append(failures, err)
				} else if watch != 0 {
					slot.watch = watch
					pending = append(pending, slot)
				}
				continue
			}
			quota--
			slot.job.claim = claim
			if err := p.processClaim(c, slot.job, key); err != nil {
				failures = append(failures, err)
			}
		}
		queue = pending
		if len(queue) == 0 || quota == 0 {
			break
		}
		// 退避限制查询量；不强制抢占可能仍在下载或发送结果未知的持有者。
		if deadline.IsZero() {
			deadline = time.Now().Add(time.Duration(cfg.TimeoutSeconds) * time.Second)
		}
		if time.Until(deadline) < delay {
			break
		}
		select {
		case <-c.Done():
			return errors.Join(failures...)
		case <-time.After(delay):
		}
		delay = min(delay*2, 15*time.Second)
	}
	return errors.Join(failures...)
}

// processClaim 把本地名额交给 process 管理，平台认领在成功标记或明确失败后才撤销。
func (p *Runner) processClaim(c *sdk.ContinuationContext, job request, key jobKey) (err error) {
	defer func() { err = errors.Join(err, job.claim.Release(c)) }()
	return p.process(c, job, key)
}
