// Package twitter 定义 X 的链接匹配和视频解析策略。
package twitter

import (
	"regexp"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
)

// New 将 X 链接规则与允许的 yt-dlp 提取器绑定。
func New() *resolve.YTDLP {
	return &resolve.YTDLP{
		Rule: link.Rule{
			ID:    "twitter",
			Hosts: []string{"x.com", "twitter.com"},
			Path:  regexp.MustCompile(`^/[^/]+/status/[0-9]+|^/i/web/status/[0-9]+`),
		},
		Extractor: resolve.Extractor{Names: "twitter"},
	}
}
