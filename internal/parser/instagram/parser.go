// Package instagram 定义 Instagram 的链接匹配和视频解析策略。
package instagram

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
)

// New 将 Instagram 链接规则与允许的 yt-dlp 提取器绑定。
func New() *resolve.YTDLP {
	return &resolve.YTDLP{
		Rule: link.Rule{
			ID:    "instagram",
			Hosts: []string{"instagram.com"},
			Path:  regexp.MustCompile(`^/(p|reel|reels|tv|share)/[^/]+`),
			Video: func(host, path string) bool { return strings.Contains(path, "/reel") || strings.Contains(path, "/tv/") },
			Short: func(u *url.URL) bool { return strings.HasPrefix(u.Path, "/share/") },
		},
		Extractor: resolve.Extractor{Names: "Instagram,InstagramIOS"},
	}
}
