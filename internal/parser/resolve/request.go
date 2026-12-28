// Package resolve 提供一次媒体解析所需的网络、外部服务和下载操作。
//
// [Run] 隔离单次请求的状态，各平台通过 [Request] 选择公开页面或 [Extractor]。
package resolve

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/preview"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// Request 在一次解析的各个阶段之间保留元数据和失败原因，避免并发请求互相覆盖。
type Request struct {
	Ctx          context.Context
	Client       *http.Client
	Item         link.Link
	Dir          string
	Opts         video.Options
	Info         video.Info
	ExtractorErr error // 公开页面也失败时，优先报告工具或格式错误。
	resolverErr  error
}

// Terminal 判断当前结果能否结束这一轮尝试，包括成功、预算耗尽、时长超限和文件过大。
func Terminal(err error) bool {
	return err == nil || errors.Is(err, video.ErrDownloadBudget) || errors.Is(err, video.ErrDuration) || errors.Is(err, bytelimit.ErrTooLarge)
}

// external 的第三个返回值指示调用方是否应立即返回。允许继续时，服务错误留给页面解析失败时使用。
func (a *Request) external() (video.File, error, bool) {
	if a.Opts.Endpoint == "" {
		return video.File{}, nil, false
	}
	services := []video.Resolver{{Endpoint: a.Opts.Endpoint, Token: a.Opts.Token}}
	services = append(services, a.Opts.Backups[:min(len(a.Opts.Backups), video.MaxResolvers-1)]...)
	for i, service := range services {
		if err := a.Ctx.Err(); err != nil {
			return video.File{Info: a.Info}, err, true
		}
		name := "external"
		if i > 0 {
			name = fmt.Sprintf("external_%d", i+1)
		}
		ctx := diagnostic.Strategy(a.Ctx, name)
		// 多服务模式下单次请求和媒体取件共同受限，避免首个慢服务耗尽所有回退时间。
		stop := func() {}
		if len(services) > 1 {
			budget := externalTimeout
			if deadline, ok := ctx.Deadline(); ok {
				budget = min(budget, time.Until(deadline)/time.Duration(len(services)-i+1))
			}
			ctx, stop = context.WithTimeout(ctx, budget)
		}
		file, err := a.tryResolver(ctx, service)
		stop()
		if Terminal(err) || errors.Is(err, video.ErrHelper) {
			return file, err, true
		}
		if a.Ctx.Err() != nil {
			return video.File{Info: a.Info}, a.Ctx.Err(), true
		}
		a.resolverErr = err
	}
	return video.File{}, nil, false
}

// tryResolver 不向后续服务传递当前服务的标题、作者、时长或鉴权。
func (a *Request) tryResolver(external context.Context, service video.Resolver) (video.File, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(external, externalTimeout)
	r, err := a.resolve(ctx, a.Item, video.Options{Endpoint: service.Endpoint, Token: service.Token})
	reason := video.Reason(err)
	if err != nil && ctx.Err() != nil {
		reason = diagnostic.Reason(ctx.Err())
	}
	diagnostic.Record(ctx, "metadata", start, reason)
	cancel()
	if err != nil {
		return video.File{Info: a.Info}, err
	}
	return video.DownloadMP4(external, a.Client, Metadata(a.Info, r), r.MediaURL, nil, a.Dir, a.Opts.Limits)
}

// Page 尝试公开页面，失败时优先报告先前的工具或服务错误。
func (a *Request) Page(headers http.Header) (video.File, error) {
	if err := a.Ctx.Err(); err != nil {
		return video.File{Info: a.Info}, err
	}
	page := *a
	page.Ctx = diagnostic.Strategy(a.Ctx, "page")
	r, ref, err := page.ReadPageWithHeaders(page.Ctx, page.Item.URL, headers)
	if err == nil {
		return page.DownloadPage(r, ref)
	}
	file := video.File{Info: Metadata(a.Info, r)}
	if errors.Is(err, video.ErrRegionUnavailable) {
		return file, err
	}
	for _, failure := range []error{video.ErrHelper, video.ErrFormat, video.ErrBackend} {
		if errors.Is(a.ExtractorErr, failure) {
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

// DownloadPage 以最终页面来源为 Referer 下载预览中的直链。
func (a *Request) DownloadPage(r preview.Result, ref string) (video.File, error) {
	return video.DownloadMP4(a.Ctx, a.Client, Metadata(a.Info, r), r.MediaURL, http.Header{"Referer": {ref}}, a.Dir, a.Opts.Limits)
}

// Run 为本次请求创建独立客户端。外部服务未给出最终结果时，交给平台策略继续解析。
func Run(ctx context.Context, name string, item link.Link, dir string, opts video.Options, strategy func(*Request) (video.File, error)) (video.File, error) {
	if item.Platform != name || item.URL == nil {
		return video.File{}, video.ErrUnavailable
	}
	info := video.Info{URL: item.SafeURL()}
	start := time.Now()
	client, err := network.NewClient(opts.Network)
	if err != nil {
		diagnostic.Record(ctx, "network", start, "invalid_config")
		return video.File{Info: info}, fmt.Errorf("%w: %w", video.ErrBackend, err)
	}
	defer client.CloseIdleConnections()
	req := Request{Ctx: ctx, Client: client, Item: item, Dir: dir, Opts: opts, Info: info}
	return req.Resolve(strategy)
}

// Resolve 执行已配置的外部服务和平台策略，调用方负责客户端及临时目录的生命周期。
func (a *Request) Resolve(strategy func(*Request) (video.File, error)) (video.File, error) {
	if file, err, done := a.external(); done {
		return file, err
	}
	return strategy(a)
}
