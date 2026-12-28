package video

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
)

// RunHelper 在 dir 中运行本机工具，将标准输出写入 output。
// 子进程使用独立的配置和缓存目录，避免继承宿主的代理设置和认证信息。
func RunHelper(ctx context.Context, dir, name string, output io.Writer, args ...string) (failure error) {
	start := time.Now()
	stage := "helper"
	switch name {
	case "ffmpeg":
		stage = "merge"
		if slices.Contains(args, "libx264") {
			stage = "encode"
		}
	case "ffprobe":
		stage = "probe"
	case "yt-dlp":
		stage = "extractor"
	}
	defer func() {
		reason := Reason(failure)
		if errors.Is(failure, ErrUnavailable) {
			reason = "helper_failed"
		}
		diagnostic.Record(ctx, stage, start, reason)
	}()
	binary, err := exec.LookPath(name)
	if err != nil {
		return ErrHelper
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = dir
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + dir,
		"USERPROFILE=" + dir,
		"XDG_CONFIG_HOME=" + dir,
		"XDG_CACHE_HOME=" + dir,
		"XDG_DATA_HOME=" + dir,
		"TMPDIR=" + dir,
		"TEMP=" + dir,
		"TMP=" + dir,
		"LANG=C.UTF-8",
		"PYTHONNOUSERSITE=1",
		"PYTHONIOENCODING=UTF-8",
	}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	cmd.Stdout = output
	cmd.WaitDelay = helperWaitDelay
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrUnavailable
	}
	return nil
}

// HelperJSON 将工具输出解码到 result，超过 limit 字节时取消工具并返回 ErrFormat。
func HelperJSON(ctx context.Context, dir, name string, limit int, result any, args ...string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	out := &boundedOutput{max: limit, stop: cancel}
	if err := RunHelper(ctx, dir, name, out, args...); err != nil {
		if out.tooLarge {
			return ErrFormat
		}
		return err
	}
	return json.Unmarshal(out.Bytes(), result)
}

type boundedOutput struct {
	bytes.Buffer
	max      int
	tooLarge bool
	stop     context.CancelFunc
}

// Write 在工具输出超限时取消命令，保留此前已接收的数据。
func (b *boundedOutput) Write(p []byte) (int, error) {
	if len(p) > b.max-b.Len() {
		b.tooLarge = true
		b.stop()
		return 0, bytelimit.ErrTooLarge
	}
	return b.Buffer.Write(p)
}

// FFmpeg 的 MOV 解封装器可读取外部引用。处理暂存的 MP4 时禁用外部引用，只允许本地文件协议。
func mp4Input() []string {
	return []string{"-protocol_whitelist", "file", "-f", "mp4", "-enable_drefs", "0", "-use_absolute_path", "0"}
}

// Verify 校验 MP4 的大小、音视频编码和时长。超时长时返回实测时长，仅在成功时设置路径。
func Verify(ctx context.Context, file File, path string, limits Limits) (File, error) {
	return verify(ctx, file, path, limits, false)
}

// verify 仅在来源明确提供音轨时要求输出有声，避免误拒原生静音视频。
func verify(ctx context.Context, file File, path string, limits Limits, requireAudio bool) (result File, failure error) {
	start := time.Now()
	defer func() { diagnostic.Record(ctx, "verify", start, Reason(failure)) }()
	// 1. 排除非普通文件、超大文件和缺少 MP4 文件头的输入。
	stat, err := os.Lstat(path)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() <= 0 {
		return file, ErrFormat
	}
	if limits.Bytes <= 0 || stat.Size() > limits.Bytes {
		return file, bytelimit.ErrTooLarge
	}
	if !mp4Header(path) {
		return file, ErrFormat
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return file, ErrFormat
	}

	// 2. 让 ffprobe 只读取本地媒体，获取容器和各轨道的信息。
	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	var probe struct {
		Format struct {
			Duration string `json:"duration"`
			Tags     struct {
				Brand string `json:"major_brand"`
			} `json:"tags"`
		} `json:"format"`
		Streams []struct {
			Codec       string `json:"codec_name"`
			Type        string `json:"codec_type"`
			Width       int    `json:"width"`
			Height      int    `json:"height"`
			Duration    string `json:"duration"`
			Disposition struct {
				Attached int `json:"attached_pic"`
			} `json:"disposition"`
		} `json:"streams"`
	}
	args := append([]string{"-v", "error", "-max_alloc", maxAllocation}, mp4Input()...)
	args = append(args, "-show_entries", "format=duration:format_tags=major_brand:stream=codec_name,codec_type,width,height,duration:stream_disposition=attached_pic", "-of", "json", "-i", absolute)
	if err := HelperJSON(probeCtx, filepath.Dir(absolute), "ffprobe", maxProbeBytes, &probe, args...); err != nil {
		if ctx.Err() != nil {
			return file, ctx.Err()
		}
		if errors.Is(err, ErrHelper) {
			return file, err
		}
		return file, ErrFormat
	}

	// 3. 排除封面后要求恰好一条 H.264 视频轨，以容器和各轨道的最长时长为准。
	duration, err := time.ParseDuration(probe.Format.Duration + "s")
	if err != nil || duration <= 0 || probe.Format.Tags.Brand == "qt  " {
		return file, ErrFormat
	}
	video := 0
	audio := false
	for _, stream := range probe.Streams {
		switch stream.Type {
		case "video":
			if stream.Disposition.Attached != 0 {
				continue
			}
			if stream.Codec != "h264" || stream.Width <= 0 || stream.Height <= 0 {
				return file, ErrFormat
			}
			video++
		case "audio":
			audio = true
			if stream.Codec != "aac" {
				return file, ErrFormat
			}
		}
		if length, err := time.ParseDuration(stream.Duration + "s"); err == nil && length > duration {
			duration = length
		}
	}
	if video != 1 || requireAudio && !audio {
		return file, ErrFormat
	}
	file.Info.Duration = duration
	if duration > limits.Duration {
		return file, ErrDuration
	}
	file.Path = path
	return file, nil
}

func mergeMP4(ctx context.Context, file File, dir, videoPath, audioPath string, limits Limits) (File, error) {
	out, err := os.CreateTemp(dir, "merged-*.mp4")
	if err != nil {
		return file, err
	}
	name := out.Name()
	defer func() {
		if file.Path != name {
			_ = os.Remove(name)
		}
	}()
	if err := out.Close(); err != nil {
		return file, err
	}
	ctx, cancel := context.WithTimeout(ctx, mergeTimeout)
	defer cancel()
	args := []string{"-nostdin", "-v", "error", "-max_alloc", maxAllocation, "-y"}
	for _, track := range []string{videoPath, audioPath} {
		args = append(args, mp4Input()...)
		args = append(args, "-i", track)
	}
	args = append(args, "-map", "0:v:0", "-map", "1:a:0", "-map_metadata", "-1", "-map_chapters", "-1", "-c", "copy", "-movflags", "+faststart", "-fs", strconv.FormatInt(limits.Bytes, 10), "-f", "mp4", name)
	if err := RunHelper(ctx, dir, "ffmpeg", nil, args...); err != nil {
		return file, err
	}
	file, err = verify(ctx, file, name, limits, true)
	return file, err
}
