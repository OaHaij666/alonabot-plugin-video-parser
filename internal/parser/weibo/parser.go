// Package weibo 定义微博的链接匹配和视频解析策略。
package weibo

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
)

const (
	shortHost = "t.cn"
)

// New 将微博链接规则与允许的 yt-dlp 提取器绑定。
func New() *resolve.YTDLP {
	return &resolve.YTDLP{
		Rule: link.Rule{
			ID:    "weibo",
			Hosts: []string{"weibo.com", "weibo.cn", shortHost},
			Path:  regexp.MustCompile(`/status/|/detail/|/tv/|/show/|^/[0-9]+/[^/]+/?$|^/[^/]+/?$`),
			Valid: valid,
			Video: func(host, path string) bool {
				return strings.Contains(path, "/tv/") || strings.Contains(path, "/show") || host == shortHost
			},
			Short:    func(u *url.URL) bool { return u.Host == shortHost },
			QueryKey: "fid",
		},
		Extractor: resolve.Extractor{Names: "Weibo,WeiboVideo"},
	}
}

func valid(host string, u *url.URL) bool {
	return host == shortHost || strings.Count(strings.Trim(u.Path, "/"), "/") > 0 || (u.Path == "/show" && u.Query().Get("fid") != "")
}
