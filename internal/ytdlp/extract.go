// Package ytdlp 按平台限定的提取器列表调用本机 yt-dlp。
//
// [Extract] 只读取元数据和候选格式。[TikTokMP4] 在同一会话中读取页面和媒体。
package ytdlp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// Metadata 保存单个视频的提取结果，候选格式仍需按下载限制筛选。
type Metadata struct {
	Title    string         `json:"title"`
	Uploader string         `json:"uploader"`
	Channel  string         `json:"channel"`
	Seconds  json.Number    `json:"duration"`
	IsLive   bool           `json:"is_live"`
	Formats  []video.Format `json:"formats"`
}

const extractorTemplate = `{"title":%(title)j,"uploader":%(uploader)j,"channel":%(channel)j,"duration":%(duration)j,"is_live":%(is_live)j,"formats":%(formats.:.{url,protocol,ext,vcodec,acodec,http_headers,width,height,tbr,filesize,filesize_approx})j}`

// Extract 仅启用 names 中以逗号分隔的提取器，读取首个条目的元数据。
func Extract(ctx context.Context, names, page, dir string, options network.Options) (Metadata, error) {
	var meta Metadata
	ctx, cancel := context.WithTimeout(ctx, extractTimeout)
	defer cancel()
	proxy, err := startProxy(ctx, options)
	if err != nil {
		return meta, fmt.Errorf("%w: %w", video.ErrBackend, err)
	}
	args := []string{
		"--ignore-config", "--no-plugin-dirs", "--no-remote-components", "--no-js-runtimes", "--no-cache-dir",
		"--no-playlist", "--playlist-items", "1", "--no-check-formats", "--no-progress", "--no-warnings", "--simulate",
		"--socket-timeout", metadataSocketSeconds, "--retries", noRetries, "--extractor-retries", noRetries, "--proxy", proxy,
		"--use-extractors", exactExtractorNames(names), "--output-na-placeholder", "null", "--print", extractorTemplate,
	}
	args = append(args, "--", page)
	if err := video.HelperJSON(ctx, dir, executable, maxMetadataBytes, &meta, args...); err != nil {
		return meta, err
	}
	return meta, nil
}

// exactExtractorNames 将平台名称限定为整项匹配，避免前缀相同的提取器接管请求。
func exactExtractorNames(extractors string) string {
	names := strings.Split(extractors, ",")
	for i, name := range names {
		names[i] = "^" + strings.ReplaceAll(name, ".", `\.`) + "$"
	}
	return strings.Join(names, ",")
}
