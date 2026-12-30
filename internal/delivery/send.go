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

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/exception"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// Send 上传并发送一个视频。非空的 confirm 在每次发送前执行；复核失败不补发。
// 返回值表示是否进入冷却及需要展示的失败提示，调用方负责记录复核失败原因。
func Send(ctx context.Context, c *sdk.ContinuationContext, file video.File, mode string, confirm func(context.Context) bool) (bool, string) {
	// 1. 将校验后的 MP4 上传到 Core，取得消息段可引用的媒体。
	fallback := mode == "video_fallback"
	if mode != "file" {
		mode = "video"
	}
	ctx = diagnostic.Strategy(ctx, mode)
	start := time.Now()
	f, err := os.Open(file.Path)
	if err != nil {
		diagnostic.Record(ctx, "upload", start, "open_failed")
		return false, exception.PrepareFailed
	}
	defer f.Close()
	ref, err := media.Upload(ctx, f, video.MIME)
	if err != nil {
		reason := diagnostic.Reason(err)
		if ctx.Err() != nil {
			reason = diagnostic.Reason(ctx.Err())
		}
		diagnostic.Record(ctx, "upload", start, reason)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return false, exception.Timeout
		}
		return false, exception.UploadFailed
	}

	diagnostic.Record(ctx, "upload", start, "ok")

	// 2. 两种格式使用同一次会话能力快照。原始模式允许尝试未知能力，补发则必须明确支持文件。
	start = time.Now()
	desc, err := c.MessageFormats(c.Session())
	if err != nil {
		diagnostic.Record(ctx, "delivery", start, "capability_failed")
		return false, exception.SendUnsupported
	}
	asFile := mode == "file"
	primary := message.StandardVideo
	if asFile {
		primary = message.StandardFile
	}
	status := message.PartNotAttempted
	if support(desc, primary) == message.SupportUnsupported {
		diagnostic.Record(ctx, "delivery", start, "unsupported")
	} else {
		if confirm != nil && !confirm(ctx) {
			return false, ""
		}
		status = sendSegment(ctx, c, mediaSegment(ref, file.Info.Duration, asFile), fallback || confirm != nil)
	}

	// 3. 仅明确不支持或拒收时复用已上传的媒体。附件结果即为最终结果，不能再次补发。
	if fallback && ctx.Err() == nil && (status == message.PartRejected || status == message.PartNotAttempted) && support(desc, message.StandardFile) == message.SupportSupported {
		if confirm != nil && !confirm(ctx) {
			return false, ""
		}
		status = sendSegment(diagnostic.Strategy(ctx, "file"), c, mediaSegment(ref, file.Info.Duration, true), true)
	}
	switch status {
	case message.PartAccepted:
		return true, ""
	case message.PartUnknown:
		return true, exception.Unconfirmed
	case message.PartRejected:
		return false, exception.Rejected
	default:
		if ctx.Err() != nil {
			return false, exception.Timeout
		}
		return false, exception.SendUnsupported
	}
}

// sendSegment 只发送一次。自动模式不能把传输错误、部分回执或未知回执误判为允许补发的拒收。
func sendSegment(ctx context.Context, c *sdk.ContinuationContext, segment message.Segment, automatic bool) message.PartStatus {
	start := time.Now()
	if ctx.Err() != nil {
		diagnostic.Record(ctx, "delivery", start, diagnostic.Reason(ctx.Err()))
		return message.PartNotAttempted
	}
	receipt, err := c.Send(segment)
	status := videoStatus(receipt)
	switch {
	case status == message.PartAccepted:
		diagnostic.Record(ctx, "delivery", start, "ok")
		return message.PartAccepted
	case status == message.PartUnknown || (receipt == nil && err == nil) || (automatic && !explicitRejection(receipt)):
		diagnostic.Record(ctx, "delivery", start, "unconfirmed")
		return message.PartUnknown
	default:
		reason := "rejected"
		if err != nil && receipt == nil {
			reason = "send_failed"
		}
		diagnostic.Record(ctx, "delivery", start, reason)
		return message.PartRejected
	}
}

// explicitRejection 要求整条消息明确拒收，同时没有确认送达的消息 ID 或矛盾的分段回执。
func explicitRejection(receipt *message.SendResult) bool {
	if receipt == nil || receipt.Status != message.SendRejected || receipt.PrimaryPlatformMessageID != "" || len(receipt.PlatformMessageIDs) > 0 {
		return false
	}
	for _, part := range receipt.PartResults {
		if part.Status != message.PartRejected || len(part.PlatformMessageIDs) > 0 {
			return false
		}
	}
	return true
}

func support(desc *message.OutboundDescription, format message.StandardFormat) message.SupportStatus {
	key := format.Key()
	for _, f := range desc.Formats {
		if f.Name == key.Name && f.Version == key.Version {
			return f.Status
		}
	}
	return message.SupportUnknown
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
