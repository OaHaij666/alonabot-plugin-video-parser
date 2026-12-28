package resolve

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/ytdlp"
)

// ExtractThenPage 在提取器未给出最终结果时再尝试公开页面。
func (a *Request) ExtractThenPage(strategy Extractor) (video.File, error) {
	file, err := a.Extract(strategy)
	if Terminal(err) {
		return file, err
	}
	a.Info, a.ExtractorErr = file.Info, err
	return a.Page(nil)
}

// Extractor 指定可用的 yt-dlp 提取器。First 在通用下载前执行，Fallback 在提取或下载失败后尝试。
type Extractor struct {
	Names    string
	First    func(context.Context, video.File, string, string, network.Options, video.Limits) (video.File, error)
	Fallback func(context.Context, *http.Client, video.File, string, string, video.Limits) (video.File, error)
}

// Extract 展开平台短链后运行指定提取器。
func (a *Request) Extract(strategy Extractor) (video.File, error) {
	page, err := a.ExtractorURL()
	if err != nil {
		return video.File{Info: a.Info}, err
	}
	return a.ExtractPage(strategy, page.String())
}

// ExtractPage 使用已规范化的地址，避免再次展开短链。
func (a *Request) ExtractPage(strategy Extractor, page string) (video.File, error) {
	// 1. 校验下载限制，准备外部工具所需的绝对路径。
	file := video.File{Info: a.Info}
	limits := a.Opts.Limits
	if limits.Bytes <= 0 || limits.Duration <= 0 {
		return file, video.ErrUnavailable
	}
	dir, err := filepath.Abs(a.Dir)
	if err != nil {
		return file, err
	}

	// 2. 从提取结果筛除直播和超时长视频，优先使用平台指定的下载方式。
	ctx := diagnostic.Strategy(a.Ctx, "yt_dlp")
	start := time.Now()
	meta, err := ytdlp.Extract(ctx, strategy.Names, page, dir, a.Opts.Network)
	diagnostic.Record(ctx, "metadata", start, video.Reason(err))
	if err == nil {
		start = time.Now()
		file.Info.Title = video.CleanMetadata(meta.Title)
		file.Info.Author = video.CleanMetadata(meta.Uploader)
		if file.Info.Author == "" {
			file.Info.Author = video.CleanMetadata(meta.Channel)
		}
		if d, e := time.ParseDuration(string(meta.Seconds) + "s"); e == nil && d > 0 {
			file.Info.Duration = d
		}
		if meta.IsLive {
			diagnostic.Record(ctx, "filter", start, "live_unsupported")
			return file, video.ErrUnavailable
		}
		if file.Info.Duration > limits.Duration {
			diagnostic.Record(ctx, "filter", start, video.Reason(video.ErrDuration))
			return file, video.ErrDuration
		}
		if strategy.First != nil {
			first := diagnostic.Strategy(ctx, "session_download")
			start = time.Now()
			candidate, e := strategy.First(first, file, page, dir, a.Opts.Network, limits)
			diagnostic.Record(first, "download", start, video.Reason(e))
			if e == nil || errors.Is(e, video.ErrDuration) || errors.Is(e, video.ErrDownloadBudget) {
				return candidate, e
			}
		}
		start = time.Now()
		file, err = video.Download(ctx, a.Client, file.Info, meta.Formats, dir, limits)
		diagnostic.Record(ctx, "download", start, video.Reason(err))
	}

	// 3. 按平台策略尝试备用接口。接口也找不到视频时保留原始错误。
	if strategy.Fallback == nil || err == nil || errors.Is(err, video.ErrDownloadBudget) || errors.Is(err, video.ErrDuration) || a.Ctx.Err() != nil {
		return file, err
	}
	fallback := diagnostic.Strategy(ctx, "platform_api")
	start = time.Now()
	candidate, e := strategy.Fallback(fallback, a.Client, file, page, dir, limits)
	diagnostic.Record(fallback, "resolve", start, video.Reason(e))
	if errors.Is(e, video.ErrUnavailable) {
		return candidate, err
	}
	return candidate, e
}

// YTDLP 供采用提取器和公开页面这一固定顺序的平台复用。
type YTDLP struct {
	link.Rule
	Extractor
}

// Parse 使用平台指定的提取器，失败后按错误类型决定是否尝试页面。
func (p *YTDLP) Parse(ctx context.Context, item link.Link, dir string, opts video.Options) (video.File, error) {
	return Run(ctx, p.Name(), item, dir, opts, func(a *Request) (video.File, error) { return a.ExtractThenPage(p.Extractor) })
}

// ExtractorURL 展开短链并核对最终平台，返回独立的网址副本供提取器使用。
func (a *Request) ExtractorURL() (*url.URL, error) {
	item := a.Item
	if item.URL == nil || network.CheckURL(item.URL) != nil {
		return nil, video.ErrUnavailable
	}
	target := item.URL
	if item.IsShort() {
		redirectCtx, cancel := context.WithTimeout(diagnostic.Strategy(a.Ctx, "short_link"), redirectTimeout)
		defer cancel()
		resp, err := network.Get(redirectCtx, a.Client, target, nil)
		if err != nil {
			return nil, video.ErrUnavailable
		}
		_ = resp.Body.Close()
		target = resp.Request.URL
	}
	page, err := item.Page(target)
	if err != nil {
		return nil, video.ErrUnavailable
	}
	return page, nil
}
