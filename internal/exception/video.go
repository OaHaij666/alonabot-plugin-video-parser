package exception

import (
	"context"
	"errors"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// 视频任务、文件准备和投递阶段的失败提示。
const (
	Duplicate       = "该视频正在处理，或刚在这个会话里处理过。"
	Busy            = "视频处理任务已满，请稍后重试。"
	Timeout         = "视频处理超时。"
	PrepareFailed   = "无法准备视频文件。"
	UploadFailed    = "无法将视频上传到 AlonaBot。"
	SendUnsupported = "当前会话无法发送视频。"
	Unconfirmed     = "未能确认视频是否已发出。"
	Rejected        = "聊天平台未接收该视频。"
)

// Fetch 将下载错误转换为会话提示，避免暴露请求地址和凭证。
func Fetch(ctx context.Context, err error) string {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, video.ErrDownloadBudget):
		return Timeout
	case errors.Is(err, bytelimit.ErrTooLarge):
		return "视频超出了设置的文件大小上限。"
	case errors.Is(err, video.ErrDuration):
		return "视频超出了设置的时长上限。"
	case errors.Is(err, video.ErrFormat):
		return "来源未提供兼容的 MP4 视频。"
	case errors.Is(err, video.ErrHelper):
		return "服务器缺少所需的视频处理工具。"
	case errors.Is(err, video.ErrRegionUnavailable):
		return "视频平台提示当前访问地区已停止服务。"
	case errors.Is(err, video.ErrBackend):
		return "配置的解析服务无法处理此链接。"
	default:
		return "此链接暂时没有可播放的视频。"
	}
}
