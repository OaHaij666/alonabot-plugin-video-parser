package delivery

import (
	"strings"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

func TestSummary(t *testing.T) {
	for _, tc := range []struct {
		info video.Info
		want string
	}{
		{video.Info{URL: "https://cdn.example/temporary?sign=secret"}, ""},
		{video.Info{Title: "  海边\r\n日落\u202e", Author: "\x00小\t舟\u0085", Duration: 83*time.Second + 5*time.Millisecond}, "标题：海边 日落 · 作者：小 舟 · 时长：1分23秒"},
		{video.Info{Title: "  ", Author: "作者甲", Duration: -1}, "作者：作者甲"},
		{video.Info{Title: "3.14", Duration: time.Millisecond}, "标题：3.14 · 时长：不足1秒"},
		{video.Info{Duration: time.Hour + 123*time.Second}, "时长：1小时2分3秒"},
		{video.Info{Title: strings.Repeat("画", 300)}, "标题：" + strings.Repeat("画", 240)},
	} {
		if got := Summary(tc.info); got != tc.want {
			t.Errorf("Summary = %q, want %q", got, tc.want)
		}
	}
}

func TestSummaryOmitsSensitiveFields(t *testing.T) {
	for _, unsafe := range []string{
		"作品 https://cdn.example/movie.mp4?sign=secret",
		"//cdn.example/private", "cdn.example/secret", "/temporary/hidden.m3u8",
		"ht\u200btps://example.org/secret", "https%3A%2F%2Fcdn.example",
		"?X-Amz-Signature=secret", "token = secret", "sign\n=secret", "key%3Dsecret",
		strings.Repeat("画", 240) + "&signature=secret",
	} {
		if got := Summary(video.Info{Title: unsafe, Author: unsafe, Duration: 3 * time.Second}); got != "时长：3秒" {
			t.Fatal("摘要泄露了不应展示的字段")
		}
	}
}
