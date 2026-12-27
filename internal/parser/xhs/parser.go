// Package xhs 定义小红书的链接匹配和视频解析策略。
package xhs

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
)

// New 将小红书链接规则与允许的 yt-dlp 提取器绑定。
func New() *resolve.YTDLP {
	return &resolve.YTDLP{
		Rule: link.Rule{
			ID:        "xhs",
			Hosts:     []string{"xiaohongshu.com", "xhslink.com", "xhslink.cn"},
			Path:      regexp.MustCompile(`/explore/|/discovery/item/|^/a/|^/m/|^/o/|^/[^/]+/?$`),
			Valid:     valid,
			Short:     func(u *url.URL) bool { return u.Host == "xhslink.com" || u.Host == "xhslink.cn" },
			Normalize: normalize,
		},
		Extractor: resolve.Extractor{Names: "XiaoHongShu"},
	}
}

func valid(host string, u *url.URL) bool {
	return host == "xhslink.com" || host == "xhslink.cn" || strings.Contains(u.Path, "/explore/") || strings.Contains(u.Path, "/discovery/item/")
}

func normalize(_, page *url.URL) error {
	page.Host = "www.xiaohongshu.com"
	return nil
}
