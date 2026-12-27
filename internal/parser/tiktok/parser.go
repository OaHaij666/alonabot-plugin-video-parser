// Package tiktok 定义 TikTok 的链接匹配和视频解析策略。
package tiktok

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/ytdlp"
)

// New 将 TikTok 链接规则与允许的 yt-dlp 提取器绑定。
func New() *resolve.YTDLP {
	return &resolve.YTDLP{
		Rule: link.Rule{
			ID:    "tiktok",
			Hosts: []string{"tiktok.com"},
			Path:  regexp.MustCompile(`/video/|^/t/|^/[^/]+/?$`),
			Valid: valid,
			Video: func(host, path string) bool { return strings.Contains(path, "/video/") },
		},
		Extractor: resolve.Extractor{Names: ytdlp.TikTok, First: ytdlp.TikTokMP4},
	}
}

func valid(host string, u *url.URL) bool {
	return strings.Contains(u.Path, "/video/") || strings.HasPrefix(u.Path, "/t/") || ((host == "vm.tiktok.com" || host == "vt.tiktok.com") && link.ShortCode(u.Path))
}
