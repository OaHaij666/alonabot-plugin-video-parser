package task

import (
	"context"
	"errors"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/delivery"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// fetchFailure 将下载错误转换为会话提示，避免暴露请求地址和凭证。
func fetchFailure(ctx context.Context, err error) string {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return delivery.Timeout
	case errors.Is(err, bytelimit.ErrTooLarge):
		return "视频超出了设置的文件大小上限。"
	case errors.Is(err, video.ErrDuration):
		return "视频超出了设置的时长上限。"
	case errors.Is(err, video.ErrFormat):
		return "来源未提供兼容的 MP4 视频。"
	case errors.Is(err, video.ErrHelper):
		return "服务器缺少所需的视频处理工具。"
	case errors.Is(err, video.ErrBackend):
		return "配置的解析服务无法处理此链接。"
	default:
		return "此链接暂时没有可播放的视频。"
	}
}
