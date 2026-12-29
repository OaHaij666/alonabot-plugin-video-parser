package ytdlp

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// TikTok 列出视频页和短链所需的提取器名称。
const TikTok = "TikTok,vm.tiktok"

// TikTokMP4 在同一个 yt-dlp 会话中读取页面并下载视频。
// 只选择通过 HTTPS 提供的音视频合一的 MP4，写入时限制文件大小。
func TikTokMP4(ctx context.Context, file video.File, page, dir string, options network.Options, limits video.Limits) (video.File, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	proxy, err := StartProxy(ctx, options)
	if err != nil {
		return file, fmt.Errorf("%w: %w", video.ErrBackend, err)
	}
	args := []string{
		"--ignore-config", "--no-plugin-dirs", "--no-remote-components", "--no-js-runtimes", "--no-cache-dir",
		"--no-playlist", "--playlist-items", "1", "--no-progress", "--no-warnings", "--downloader", "native",
		"--socket-timeout", streamSocketSeconds, "--retries", noRetries, "--extractor-retries", noRetries, "--proxy", proxy,
		"--use-extractors", exactExtractorNames(TikTok),
		"--format", "best[protocol=https][ext=mp4][vcodec^=h264][acodec^=aac]/best[protocol=https][ext=mp4][vcodec^=avc][acodec^=mp4a]",
		"--max-filesize", strconv.FormatInt(limits.Bytes, 10), "--output", "-",
	}
	if limits.Quality > 0 {
		args = append(args, "--format-sort", "res:"+strconv.Itoa(limits.Quality))
	}
	out, err := os.CreateTemp(dir, "tiktok-*.mp4")
	if err != nil {
		return file, err
	}
	defer func() {
		if file.Path != out.Name() {
			_ = os.Remove(out.Name())
		}
	}()
	writer := &limitedVideoOutput{dst: out, remaining: limits.Bytes, stop: cancel}
	err = video.RunHelper(ctx, dir, executable, writer, append(args, "--", page)...)
	closeErr := out.Close()
	if writer.overflow {
		return file, bytelimit.ErrTooLarge
	}
	if err != nil {
		return file, err
	}
	if closeErr != nil {
		return file, closeErr
	}
	file, err = video.Verify(ctx, file, out.Name(), limits)
	return file, err
}

type limitedVideoOutput struct {
	dst       io.Writer
	remaining int64
	stop      context.CancelFunc
	overflow  bool
}

// Write 在整块数据超出剩余字节数时取消下载，拒绝写入这一块。
func (w *limitedVideoOutput) Write(p []byte) (int, error) {
	if int64(len(p)) > w.remaining {
		w.overflow = true
		w.stop()
		return 0, bytelimit.ErrTooLarge
	}
	n, err := w.dst.Write(p)
	w.remaining -= int64(n)
	return n, err
}
