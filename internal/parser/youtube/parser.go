// Package youtube 定义 YouTube 的链接匹配和视频解析策略。
package youtube

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
)

const (
	shortHost   = "youtu.be"
	videoKey    = "v"
	playlistKey = "list"
)

// New 将 YouTube 链接规则与允许的 yt-dlp 提取器绑定。
func New() *resolve.YTDLP {
	return &resolve.YTDLP{
		Rule: link.Rule{
			ID:        "youtube",
			Hosts:     []string{"youtube.com", shortHost},
			Path:      regexp.MustCompile(`^/(watch|shorts/[^/]+|live/[^/]+|embed/[^/]+|[^/]{11})/?$`),
			Valid:     valid,
			Video:     func(host, path string) bool { return true },
			QueryKey:  videoKey,
			Normalize: normalize,
		},
		Extractor: resolve.Extractor{Names: "youtube"},
	}
}

var youtubeID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

func valid(host string, u *url.URL) bool {
	if host == shortHost {
		return youtubeID.MatchString(strings.Trim(u.Path, "/"))
	}
	if strings.TrimSuffix(u.Path, "/") == "/watch" {
		return youtubeID.MatchString(u.Query().Get(videoKey))
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	return len(parts) == 2 && youtubeID.MatchString(parts[1])
}

func normalize(_, page *url.URL) error {
	q := page.Query()
	if q.Has(playlistKey) {
		q.Del(playlistKey)
		q.Del("index")
		page.RawQuery = q.Encode()
	}
	return nil
}
