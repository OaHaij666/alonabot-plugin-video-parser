package parser

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/preview"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/ytdlp"
)

// access 在一次解析的各个阶段之间保留元数据和失败原因，避免并发请求互相覆盖。
type access struct {
	ctx                       context.Context
	client                    *http.Client
	item                      link.Link
	dir                       string
	opts                      video.Options
	info                      video.Info
	resolverErr, extractorErr error
}

// terminal 判断当前结果能否结束这一轮尝试，包括成功、时长超限和文件过大。
func terminal(err error) bool {
	return err == nil || errors.Is(err, video.ErrDuration) || errors.Is(err, safehttp.ErrTooLarge)
}

// standard 依次尝试已配置的外部服务、指定的 yt-dlp 提取器和公开页面。
func standard(names string) func(*access) (video.File, error) {
	return func(a *access) (video.File, error) {
		if file, err, done := a.external(); done {
			return file, err
		}
		return a.extractThenPage(extractor{names: names})
	}
}

func (a *access) extractThenPage(strategy extractor) (video.File, error) {
	file, err := a.extract(strategy)
	if terminal(err) {
		return file, err
	}
	a.info, a.extractorErr = file.Info, err
	return a.page(nil)
}

func (a *access) publicPage() (video.File, error) {
	if file, err, done := a.external(); done {
		return file, err
	}
	return a.page(nil)
}

func (a *access) kuaishou() (video.File, error) {
	if file, err, done := a.external(); done {
		return file, err
	}
	return a.page(http.Header{"User-Agent": {"Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36"}})
}

func (a *access) zhihu() (video.File, error) {
	if file, err, done := a.external(); done {
		return file, err
	}
	file, err := a.extract(extractor{names: "Zhihu"})
	if terminal(err) {
		return file, err
	}
	a.info, a.extractorErr = file.Info, err
	if endpoint := preview.ZhihuVideoAPI(a.item.URL); endpoint != nil && a.ctx.Err() == nil {
		if r, ref, err := a.readPageWithHeaders(a.ctx, endpoint, nil); err == nil {
			return a.downloadPage(r, ref)
		}
	}
	return a.page(nil)
}

// external 的第三个返回值指示调用方是否应立即返回。允许继续时，服务错误留给页面解析失败时使用。
func (a *access) external() (video.File, error, bool) {
	if a.opts.Endpoint == "" {
		return video.File{}, nil, false
	}
	ctx, cancel := context.WithTimeout(a.ctx, 8*time.Second)
	r, err := a.resolve(ctx, a.item, a.opts)
	cancel()
	if err == nil {
		a.info = metadata(a.info, r)
		var file video.File
		file, err = video.DownloadMP4(a.ctx, a.client, a.info, r.MediaURL, nil, a.dir, a.opts.Limits)
		if terminal(err) {
			return file, err, true
		}
	}
	if a.ctx.Err() != nil {
		return video.File{Info: a.info}, a.ctx.Err(), true
	}
	a.resolverErr = err
	return video.File{}, nil, false
}

func (a *access) page(headers http.Header) (video.File, error) {
	if err := a.ctx.Err(); err != nil {
		return video.File{Info: a.info}, err
	}
	r, ref, err := a.readPageWithHeaders(a.ctx, a.item.URL, headers)
	if err == nil {
		return a.downloadPage(r, ref)
	}
	file := video.File{Info: metadata(a.info, r)}
	for _, failure := range []error{video.ErrHelper, video.ErrFormat, video.ErrBackend} {
		if errors.Is(a.extractorErr, failure) {
			return file, failure
		}
	}
	if errors.Is(a.resolverErr, video.ErrHelper) || errors.Is(a.resolverErr, video.ErrFormat) {
		return file, a.resolverErr
	}
	if a.resolverErr != nil {
		return file, video.ErrBackend
	}
	return file, video.ErrUnavailable
}

func (a *access) downloadPage(r preview.Result, ref string) (video.File, error) {
	return video.DownloadMP4(a.ctx, a.client, metadata(a.info, r), r.MediaURL, http.Header{"Referer": {ref}}, a.dir, a.opts.Limits)
}

// extractor 指定可用的 yt-dlp 提取器。first 在通用下载前执行，fallback 在提取或下载失败后尝试。
type extractor struct {
	names    string
	first    func(context.Context, video.File, string, string, string, string, video.Limits) (video.File, error)
	fallback func(context.Context, *http.Client, video.File, string, string, video.Limits) (video.File, error)
}

func (a *access) tiktok() (video.File, error) {
	if file, err, done := a.external(); done {
		return file, err
	}
	return a.extractThenPage(extractor{names: ytdlp.TikTok, first: ytdlp.TikTokMP4})
}

func (a *access) extract(strategy extractor) (video.File, error) {
	page, err := a.extractorURL(a.ctx, a.item)
	if err != nil {
		return video.File{Info: a.info}, err
	}
	return a.extractPage(strategy, page.String())
}

func (a *access) extractPage(strategy extractor, page string) (video.File, error) {
	// 1. 校验下载限制，准备外部工具所需的绝对路径。
	file := video.File{Info: a.info}
	limits := a.opts.Limits
	if limits.Bytes <= 0 || limits.Duration <= 0 {
		return file, video.ErrUnavailable
	}
	dir, err := filepath.Abs(a.dir)
	if err != nil {
		return file, err
	}

	// 2. 从提取结果筛除直播和超时长视频，优先使用平台指定的下载方式。
	meta, err := ytdlp.Extract(a.ctx, strategy.names, page, dir, a.opts.Proxy, a.opts.DNSOverHTTPS)
	if err == nil {
		file.Info.Title = video.CleanMetadata(meta.Title)
		file.Info.Author = video.CleanMetadata(meta.Uploader)
		if file.Info.Author == "" {
			file.Info.Author = video.CleanMetadata(meta.Channel)
		}
		if d, e := time.ParseDuration(string(meta.Seconds) + "s"); e == nil && d > 0 {
			file.Info.Duration = d
		}
		if meta.IsLive {
			return file, video.ErrUnavailable
		}
		if file.Info.Duration > limits.Duration {
			return file, video.ErrDuration
		}
		if strategy.first != nil {
			candidate, e := strategy.first(a.ctx, file, page, dir, a.opts.Proxy, a.opts.DNSOverHTTPS, limits)
			if terminal(e) {
				return candidate, e
			}
		}
		file, err = video.Download(a.ctx, a.client, file.Info, meta.Formats, dir, limits)
	}

	// 3. 按平台策略尝试备用接口。接口也找不到视频时保留原始错误。
	if strategy.fallback == nil || err == nil || errors.Is(err, video.ErrDuration) || a.ctx.Err() != nil {
		return file, err
	}
	candidate, e := strategy.fallback(a.ctx, a.client, file, page, dir, limits)
	if errors.Is(e, video.ErrUnavailable) {
		return candidate, err
	}
	return candidate, e
}
