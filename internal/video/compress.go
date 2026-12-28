package video

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
)

// 整个进程只允许一次转码，排队、探测和校验也受同一时间预算约束。
var compressionSlot = make(chan struct{}, 1)

// Compress 将已通过 Verify 但超过发送上限的本地 MP4 压缩一次。
// 源文件始终由调用方清理；成功后调用方还需清理新文件，失败时不返回任何路径。
func Compress(ctx context.Context, file File, dir string, limits Limits) (output File, failure error) {
	empty := File{Info: file.Info}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	// 解析器依靠父任务的预算原因决定是否仍允许回退，不能将其降为单次工具超时。
	defer func() {
		if failure != nil && ctx.Err() != nil {
			failure = context.Cause(ctx)
		}
	}()
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	// 1. 在运行任何子进程前执行独立于配置的输入硬限制。
	st, err := os.Lstat(file.Path)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= limits.Bytes || file.Info.Duration <= 0 {
		return empty, ErrFormat
	}
	if limits.Bytes <= 0 || st.Size() > min(limits.InputBytes, 200<<20) {
		return empty, bytelimit.ErrTooLarge
	}
	if file.Info.Duration > limits.Duration {
		return empty, ErrDuration
	}
	input, err := filepath.Abs(file.Path)
	if err != nil {
		return empty, err
	}
	select {
	case compressionSlot <- struct{}{}:
		defer func() { <-compressionSlot }()
	case <-ctx.Done():
		return empty, ctx.Err()
	}

	// 2. 保留封装及瞬时码率余量；低于最低视频码率时不以截短视频换取达标。
	source, err := probeTracks(ctx, input)
	if err != nil {
		return empty, err
	}
	const audioRate = 64000
	rate := float64(limits.Bytes) * 8 * 0.85 / file.Info.Duration.Seconds()
	if source.audio > 0 {
		rate -= audioRate
	}
	if rate < 96000 {
		return empty, bytelimit.ErrTooLarge
	}
	bitrate := int64(min(rate, 2500000))
	out, err := os.CreateTemp(dir, "compressed-*.mp4")
	if err != nil {
		return empty, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(out.Name())
		}
	}()

	// 3. 限制解码、缩放和编码线程。用管道硬限制写入，不使用可能正常退出但截断文件的 -fs。
	// 长片可用码率偏低时避免用有限的 CPU 编码过多像素，不放大小画面。
	scale := `scale=w='min(iw,if(gte(iw,ih),1280,720))':h='min(ih,if(gte(iw,ih),720,1280))':force_original_aspect_ratio=decrease:force_divisible_by=2`
	if bitrate < 800000 {
		scale = `scale=w='min(iw,if(gte(iw,ih),640,360))':h='min(ih,if(gte(iw,ih),360,640))':force_original_aspect_ratio=decrease:force_divisible_by=2`
	}
	args := append([]string{"-nostdin", "-v", "error", "-xerror", "-max_alloc", maxAllocation, "-filter_threads", "1", "-threads", "1"}, mp4Input()...)
	args = append(args, "-i", input, "-map", "0:V:0", "-map", "0:a:0?", "-map_metadata", "-1", "-map_chapters", "-1",
		"-vf", scale,
		"-c:v", "libx264", "-threads:v", "1", "-preset", "superfast", "-pix_fmt", "yuv420p", "-b:v", strconv.FormatInt(bitrate, 10), "-maxrate", strconv.FormatInt(bitrate, 10), "-bufsize", strconv.FormatInt(bitrate*2, 10),
		"-c:a", "aac", "-threads:a", "1", "-ac", "2", "-b:a", strconv.Itoa(audioRate), "-movflags", "+frag_keyframe+empty_moov+default_base_moof", "-frag_duration", "1000000", "-f", "mp4", "pipe:1")
	encode, stop := context.WithCancel(ctx)
	writer := &compressionWriter{file: out, left: limits.Bytes, stop: stop}
	err = RunHelper(encode, dir, "ffmpeg", writer, args...)
	stop()
	closeErr := out.Close()
	if ctx.Err() != nil {
		return empty, ctx.Err()
	}
	if writer.err != nil {
		return empty, writer.err
	}
	if err != nil || closeErr != nil {
		return empty, errors.Join(err, closeErr)
	}

	// 4. 复核发送限制和每条轨道的时长，避免一条完整音轨掩盖另一条被截断的视频轨。
	limits.InputBytes = 0
	result, err := verify(ctx, empty, out.Name(), limits, source.audio > 0)
	if err != nil {
		return empty, err
	}
	target, err := probeTracks(ctx, out.Name())
	if err != nil {
		return empty, err
	}
	if (result.Info.Duration-file.Info.Duration).Abs() > time.Second/4 || !source.matches(target) {
		return empty, ErrFormat
	}
	if ctx.Err() != nil {
		return empty, ctx.Err()
	}
	keep = true
	return result, nil
}

type compressionWriter struct {
	file *os.File
	left int64
	stop context.CancelFunc
	err  error
}

// Write 写满后拒绝下一块并取消 FFmpeg，保留原始失败原因供进程退出后读取。
func (w *compressionWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.left {
		w.err = bytelimit.ErrTooLarge
		w.stop()
		return 0, w.err
	}
	n, err := w.file.Write(p)
	w.left -= int64(n)
	if err != nil {
		w.err = err
		w.stop()
	}
	return n, err
}

type trackLengths struct{ video, audio time.Duration }

// matches 容许重编码的帧边界与 AAC 延迟误差，但音轨不能消失或凭空出现。
func (src trackLengths) matches(dst trackLengths) bool {
	const slack = time.Second / 4
	return (src.audio == 0) == (dst.audio == 0) && (src.audio-dst.audio).Abs() <= slack && (src.video-dst.video).Abs() <= slack
}

// probeTracks 只比较实际映射的首条音轨及非封面视频轨，不接受无法校验时长的流。
func probeTracks(ctx context.Context, path string) (trackLengths, error) {
	var lengths trackLengths
	absolute, err := filepath.Abs(path)
	if err != nil {
		return lengths, err
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	var probe struct {
		Streams []struct {
			Type        string `json:"codec_type"`
			Duration    string
			Disposition struct {
				Cover int `json:"attached_pic"`
			}
		}
	}
	args := append([]string{"-v", "error", "-max_alloc", maxAllocation, "-threads", "1"}, mp4Input()...)
	args = append(args, "-show_entries", "stream=codec_type,duration:stream_disposition=attached_pic", "-of", "json", "-i", absolute)
	if err := HelperJSON(ctx, filepath.Dir(absolute), "ffprobe", maxProbeBytes, &probe, args...); err != nil {
		return lengths, err
	}
	for _, s := range probe.Streams {
		if s.Disposition.Cover != 0 || s.Type != "video" && (s.Type != "audio" || lengths.audio != 0) {
			continue
		}
		d, err := time.ParseDuration(s.Duration + "s")
		if err != nil || d <= 0 {
			return lengths, ErrFormat
		}
		if s.Type == "audio" {
			lengths.audio = d
		} else {
			lengths.video = d
		}
	}
	if lengths.video <= 0 {
		return lengths, ErrFormat
	}
	return lengths, nil
}
