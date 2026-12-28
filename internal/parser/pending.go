package parser

import (
	"context"
	"regexp"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// pending 保留仅识别的平台，使直接查询可以区分未支持下载和无效链接。
type pending struct{ link.Rule }

// CanResolve 让自动解析跳过该链接。
func (*pending) CanResolve() bool { return false }

// Parse 在建立网络连接前报告该平台尚未实现下载。
func (*pending) Parse(context.Context, link.Link, string, video.Options) (video.File, error) {
	return video.File{}, video.ErrPlatformPending
}

func channels() *pending {
	return &pending{link.Rule{ID: "channels", Hosts: []string{"weixin.qq.com"}, Path: regexp.MustCompile(`^/(sph|finder-preview/pages/sph|finder|cgi-bin|web)(/.*)?$`)}}
}

func heybox() *pending {
	return &pending{link.Rule{ID: "heybox", Hosts: []string{"xiaoheihe.cn", "heybox.hk"}, Path: regexp.MustCompile(`/bbs/|/share/|/app/bbs|^/[^/]+/?$`)}}
}
