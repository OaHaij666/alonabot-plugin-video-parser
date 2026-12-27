package plugin

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/config"
	"github.com/AlonaBot/AlonaBot/sdk/media"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

func (p *handler) process(c *sdk.ContinuationContext, platform parser.Parser, item link.Link) error {
	// 图文混排链接可能只有图片，仅明确的视频链接需要失败提示。
	fail := func(text string) error {
		if c.Err() != nil || !item.DefiniteVideo() {
			return nil
		}
		return c.Reply(text)
	}
	cfg := c.Config()
	key := jobKey{c.Instance(), c.Session(), item.Key()}
	window := time.Duration(cfg.Int("dedup_seconds")) * time.Second
	result := p.jobs.start(key, int(cfg.Int("max_concurrent")), time.Now())
	if result != jobStarted {
		if result == jobDuplicate {
			return fail("该视频正在处理，或刚在这个会话里处理过。")
		}
		return fail("视频处理任务已满，请稍后重试。")
	}
	var cooldown time.Duration
	defer func() { p.jobs.finish(key, cooldown) }()

	dir, err := os.MkdirTemp("", "alonabot-video-")
	if err != nil {
		return fail("无法准备视频文件。")
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			slog.WarnContext(c, "清理临时视频文件失败", "error", err)
		}
	}()

	ctx, cancel := context.WithTimeout(c, time.Duration(cfg.Int("timeout_seconds"))*time.Second)
	defer cancel()
	file, err := platform.Parse(ctx, item, dir, options(cfg, item.Platform))
	if err != nil {
		return fail(fetchFailure(ctx, err))
	}

	f, err := os.Open(file.Path)
	if err != nil {
		return fail("无法准备视频文件。")
	}
	defer f.Close()
	ref, err := media.Upload(ctx, f, "video/mp4")
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fail("视频处理超时。")
		}
		return fail("无法将视频上传到 AlonaBot。")
	}

	deliverFile := cfg.String("delivery") == "file"
	var segment message.Segment = message.VideoSegment{
		Source: ref.Source(), Duration: file.Info.Duration,
	}
	if deliverFile {
		segment = message.FileSegment{Source: ref.Source(), Filename: "video.mp4", MIME: "video/mp4"}
	}
	status, err := segmentSupported(c, segment)
	if err != nil || status == message.SupportUnsupported {
		return fail("当前会话无法发送视频。")
	}
	if ctx.Err() != nil {
		return fail("视频处理超时。")
	}
	receipt, err := c.Send(segment)
	switch videoStatus(receipt) {
	case message.PartAccepted:
		cooldown = window
		return nil
	case message.PartUnknown:
		cooldown = window
		return fail("未能确认视频是否已发出。")
	}
	if err == nil && receipt == nil {
		cooldown = window
		return fail("未能确认视频是否已发出。")
	}
	return fail("聊天平台未接收该视频。")
}

func segmentSupported(c *sdk.ContinuationContext, segment message.Segment) (message.SupportStatus, error) {
	desc, err := c.MessageFormats(c.Session())
	if err != nil {
		return message.SupportUnknown, err
	}
	var name string
	switch segment.(type) {
	case message.VideoSegment:
		name = message.StandardVideo.Key().Name
	case message.FileSegment:
		name = message.StandardFile.Key().Name
	default:
		return message.SupportSupported, nil
	}
	for _, format := range desc.Formats {
		if format.Name == name && format.Version == 1 {
			return format.Status, nil
		}
	}
	return message.SupportUnknown, nil
}

func options(cfg config.Config, platform string) video.Options {
	opts := video.Options{
		Limits: video.Limits{
			Bytes:    cfg.Int("max_size_mib") << 20,
			Duration: time.Duration(cfg.Int("max_duration_seconds")) * time.Second,
		},
		Proxy:        cfg.String("proxy"),
		DNSOverHTTPS: cfg.String("dns_over_https"),
	}
	for _, overrides := range cfg.TemplateList("parsers") {
		if overrides.Key() == platform {
			opts.Endpoint = overrides.String("endpoint")
			opts.Token = overrides.String("token")
			break
		}
	}
	return opts
}

func fetchFailure(ctx context.Context, err error) string {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "视频处理超时。"
	case errors.Is(err, safehttp.ErrTooLarge):
		return "视频超出了设置的文件大小上限。"
	case errors.Is(err, video.ErrDuration):
		return "视频超出了设置的时长上限。"
	case errors.Is(err, video.ErrFormat):
		return "来源未提供兼容的 MP4 视频。"
	case errors.Is(err, video.ErrHelper):
		return "服务器缺少所需的视频处理工具。"
	case errors.Is(err, video.ErrBackend):
		return "配置的解析服务无法处理此链接。"
	default:
		return "此链接暂时没有可播放的视频。"
	}
}

func videoStatus(receipt *message.SendResult) message.PartStatus {
	if receipt == nil {
		return message.PartNotAttempted
	}
	if receipt.Status == message.SendAccepted {
		return message.PartAccepted
	}
	// OneBot 的视频和说明可能共用索引，以先发送的视频回执为准。
	for _, part := range receipt.PartResults {
		for _, index := range part.SegmentIndexes {
			if index == 0 {
				return part.Status
			}
		}
	}
	if receipt.Status == message.SendUnknown {
		return message.PartUnknown
	}
	return message.PartRejected
}
