// Package delivery 负责媒体上传、会话能力检查和发送回执判定。
package delivery

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/media"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

const (
	// Timeout 提示下载或投递超时。
	Timeout = "视频处理超时。"
	// PrepareFailed 提示临时目录或文件无法访问。
	PrepareFailed = "无法准备视频文件。"
	unconfirmed   = "未能确认视频是否已发出。"
)

// Send 上传并发送一个视频。返回值表示是否进入冷却及需要展示的失败提示。
func Send(ctx context.Context, c *sdk.ContinuationContext, file video.File, asFile bool) (bool, string) {
	// 1. 将校验后的 MP4 上传到 Core，取得消息段可引用的媒体。
	f, err := os.Open(file.Path)
	if err != nil {
		return false, PrepareFailed
	}
	defer f.Close()
	ref, err := media.Upload(ctx, f, video.MIME)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return false, Timeout
		}
		return false, "无法将视频上传到 AlonaBot。"
	}

	// 2. 发送前检查当前会话是否支持目标格式。
	segment := mediaSegment(ref, file.Info.Duration, asFile)
	status, err := segmentSupported(c, segment)
	if err != nil || status == message.SupportUnsupported {
		return false, "当前会话无法发送视频。"
	}
	if ctx.Err() != nil {
		return false, Timeout
	}

	// 3. 根据回执决定冷却时间。结果未知时避免重复投递，明确拒收时允许重试。
	receipt, err := c.Send(segment)
	switch videoStatus(receipt) {
	case message.PartAccepted:
		return true, ""
	case message.PartUnknown:
		return true, unconfirmed
	}
	if err == nil && receipt == nil {
		return true, unconfirmed
	}
	return false, "聊天平台未接收该视频。"
}

// segmentSupported 使用 SDK 的格式名和版本匹配会话能力，缺少声明时允许尝试发送。
func segmentSupported(c *sdk.ContinuationContext, segment message.Segment) (message.SupportStatus, error) {
	desc, err := c.MessageFormats(c.Session())
	if err != nil {
		return message.SupportUnknown, err
	}
	key := message.StandardVideo.Key()
	if _, ok := segment.(message.FileSegment); ok {
		key = message.StandardFile.Key()
	}
	for _, format := range desc.Formats {
		if format.Name == key.Name && format.Version == key.Version {
			return format.Status, nil
		}
	}
	return message.SupportUnknown, nil
}

// videoStatus 按首个消息段判断视频是否送达，忽略附带说明的独立失败。
func videoStatus(receipt *message.SendResult) message.PartStatus {
	if receipt == nil {
		return message.PartNotAttempted
	}
	if receipt.Status == message.SendAccepted {
		return message.PartAccepted
	}
	// OneBot 的视频和说明可能共用索引，以先发送的视频回执为准。
	for _, part := range receipt.PartResults {
		for _, index := range part.SegmentIndexes {
			if index == 0 {
				return part.Status
			}
		}
	}
	if receipt.Status == message.SendUnknown {
		return message.PartUnknown
	}
	return message.PartRejected
}

// mediaSegment 构造单段视频消息或 MP4 附件。
func mediaSegment(ref *message.MediaRef, duration time.Duration, asFile bool) message.Segment {
	if asFile {
		return message.FileSegment{Source: ref.Source(), Filename: video.Filename, MIME: video.MIME}
	}
	return message.VideoSegment{Source: ref.Source(), Duration: duration}
}
