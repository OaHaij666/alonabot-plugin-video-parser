// Package acfun 定义 AcFun 的链接匹配和视频解析策略。
package acfun

import (
	"net/url"
	"regexp"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
)

// New 将 AcFun 链接规则与允许的 yt-dlp 提取器绑定。
func New() *resolve.YTDLP {
	return &resolve.YTDLP{
		Rule: link.Rule{
			ID:        "acfun",
			Hosts:     []string{"acfun.cn"},
			Path:      regexp.MustCompile(`^/(v|video)/ac[0-9]+(_[0-9]+)?/?$`),
			Video:     func(host, path string) bool { return true },
			Normalize: normalize,
		},
		Extractor: resolve.Extractor{Names: "AcFunVideo"},
	}
}

func normalize(_, page *url.URL) error {
	page.Host = "www.acfun.cn"
	return nil
}
