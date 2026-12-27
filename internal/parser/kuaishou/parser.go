// Package kuaishou 定义快手的链接匹配和视频解析策略。
package kuaishou

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// Parser 按快手的平台规则选择媒体来源。
type Parser struct{ link.Rule }

// New 创建共享的快手解析器，单次下载状态由请求持有。
func New() *Parser {
	return &Parser{link.Rule{
		ID:    "kuaishou",
		Hosts: []string{"kuaishou.com", "chenzhongtech.com", "gifshow.com"},
		Path:  regexp.MustCompile(`^/(short-video|fw/photo|fw/long-video|photo)/[^/]+/?$|^/[^/]+/?$`),
		Valid: valid,
		Video: func(host, path string) bool {
			return strings.Contains(path, "/short-video/") || strings.Contains(path, "/fw/") ||
				strings.Contains(path, "/photo/")
		},
	}}
}

func valid(host string, u *url.URL) bool {
	if strings.Count(strings.Trim(u.Path, "/"), "/") == 0 {
		return (host == "v.kuaishou.com" || host == "v.m.chenzhongtech.com" || host == "v.gifshow.com") && link.ShortCode(u.Path)
	}
	return true
}

// Parse 先尝试配置的外部服务，再执行平台下载流程。
func (p *Parser) Parse(ctx context.Context, item link.Link, dir string, opts video.Options) (video.File, error) {
	return resolve.Run(ctx, p.Name(), item, dir, opts, p.resolve)
}

// resolve 使用移动浏览器标识读取分享页面。
func (p *Parser) resolve(a *resolve.Request) (video.File, error) {
	return a.Page(http.Header{"User-Agent": {"Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36"}})
}
