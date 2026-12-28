// Package zhihu 定义知乎的链接匹配和视频解析策略。
package zhihu

import (
	"context"
	"regexp"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/preview"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// Parser 按知乎的平台规则选择媒体来源。
type Parser struct{ link.Rule }

// New 创建共享的知乎解析器，单次下载状态由请求持有。
func New() *Parser {
	return &Parser{link.Rule{
		ID:    "zhihu",
		Hosts: []string{"zhihu.com"},
		Path:  regexp.MustCompile(`^/(p|question|answer|pin|zvideo|video)/[0-9]+`),
		Video: func(host, path string) bool {
			return strings.Contains(path, "/zvideo/") || strings.HasPrefix(path, "/video/")
		},
	}}
}

// Parse 先尝试配置的外部服务，再执行平台下载流程。
func (p *Parser) Parse(ctx context.Context, item link.Link, dir string, opts video.Options) (video.File, error) {
	return resolve.Run(ctx, p.Name(), item, dir, opts, p.resolve)
}

// resolve 依次尝试 yt-dlp、视频详情接口和公开页面。
func (p *Parser) resolve(a *resolve.Request) (video.File, error) {
	file, err := a.Extract(resolve.Extractor{Names: "Zhihu"})
	if resolve.Terminal(err) {
		return file, err
	}
	a.Info, a.ExtractorErr = file.Info, err
	if endpoint := preview.ZhihuVideoAPI(a.Item.URL); endpoint != nil && a.Ctx.Err() == nil {
		api := *a
		api.Ctx = diagnostic.Strategy(a.Ctx, "platform_api")
		if r, ref, err := api.ReadPageWithHeaders(api.Ctx, endpoint, nil); err == nil {
			return api.DownloadPage(r, ref)
		}
	}
	return a.Page(nil)
}
