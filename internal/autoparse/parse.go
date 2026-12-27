package autoparse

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

// process 在任务目录中下载并回发视频，返回时释放并发名额并清理临时文件。
func (p *handler) process(c *sdk.ContinuationContext, platform parser.Parser, item link.Link) error {
	// 图文混排链接可能只有图片，仅明确的视频链接需要失败提示。
	fail := func(text string) error {
		if c.Err() != nil || !item.DefiniteVideo() {
			return nil
		}
		return c.Reply(text)
	}

	// 1. 按实例、会话和视频去重，同时申请插件的并发名额。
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

	// 2. 在独立目录中解析视频，下载和上传共用同一超时预算。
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

	// 3. 将校验后的 MP4 上传到 Core，取得消息段可引用的媒体。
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

	// 4. 按发送方式构造消息，检查当前会话是否支持该格式。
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

	// 5. 根据回执决定冷却时间。结果未知时避免重复投递，明确拒收时允许重试。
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

// options 取首条匹配模板的服务地址和令牌，后续同名配置不参与合并。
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

// videoStatus 按首个消息段判断视频是否送达，忽略附带说明的独立失败。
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
