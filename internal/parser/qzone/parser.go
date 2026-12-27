// Package qzone 定义 QQ 空间的链接匹配和视频解析策略。
package qzone

import (
	"context"
	"net/url"
	"regexp"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// Parser 按 QQ 空间的平台规则选择媒体来源。
type Parser struct{ link.Rule }

// New 创建共享的 QQ 空间解析器，单次下载状态由请求持有。
func New() *Parser {
	return &Parser{link.Rule{
		ID:    "qzone",
		Hosts: []string{"qzone.qq.com"},
		Path:  regexp.MustCompile(`^/(ugc/share|l)(/.*)?$`),
		Video: func(host, path string) bool { return true },
		ShareQuery: func(u *url.URL) url.Values {
			if id := strings.TrimPrefix(u.Path, "/ugc/share/"); qzoneShareID.MatchString(id) {
				return url.Values{"appid": {shareAppID}, "ciphertext": {id}}
			}
			return nil
		},
	}}
}

const shareAppID = "311"

var qzoneShareID = regexp.MustCompile(`^[0-9A-Fa-f]{32}$`)

// Parse 先尝试配置的外部服务，再执行平台下载流程。
func (p *Parser) Parse(ctx context.Context, item link.Link, dir string, opts video.Options) (video.File, error) {
	return resolve.Run(ctx, p.Name(), item, dir, opts, p.resolve)
}

// resolve 从分享页面中提取视频直链。
func (p *Parser) resolve(a *resolve.Request) (video.File, error) {
	return a.Page(nil)
}
