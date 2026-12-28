package video

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
)

type access struct {
	client       *http.Client
	requireAudio bool
}

// Format 描述一个媒体候选项，可以是完整视频、单独的音视频轨或 HLS 播放列表。
type Format struct {
	URL        string      `json:"url"`
	Protocol   string      `json:"protocol"`
	Ext        string      `json:"ext"`
	VCodec     string      `json:"vcodec"`
	ACodec     string      `json:"acodec"`
	Headers    http.Header `json:"-"`
	Width      int         `json:"width"`
	Height     int         `json:"height"`
	Bitrate    float64     `json:"tbr"`
	Size       int64       `json:"filesize"`
	ApproxSize int64       `json:"filesize_approx"`
}

// UnmarshalJSON 将 yt-dlp 的单值请求头转换为 HTTP 头并过滤。解码失败时 f 可能已部分更新。
func (f *Format) UnmarshalJSON(data []byte) error {
	type plain Format
	raw := struct {
		*plain
		Headers map[string]string `json:"http_headers"`
	}{plain: (*plain)(f)}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	f.Headers = make(http.Header)
	for key, value := range raw.Headers {
		f.Headers.Set(key, value)
	}
	f.Headers = extractorHeaders(f.Headers)
	return nil
}

func extractorHeaders(headers http.Header) http.Header {
	clean := make(http.Header)
	for _, key := range []string{"User-Agent", "Referer", "Origin", "Accept"} {
		value := headers.Get(key)
		if value == "" || len(value) > maxHeaderValueBytes || strings.ContainsAny(value, "\r\n\x00") {
			continue
		}
		if key == "Referer" || key == "Origin" {
			u, err := url.Parse(value)
			if err != nil || network.CheckURL(u) != nil {
				continue
			}
			value = u.Scheme + "://" + u.Host + "/"
			if key == "Origin" {
				value = strings.TrimSuffix(value, "/")
			}
		}
		clean.Set(key, value)
	}
	return clean
}

func rankedFormats(input []Format) []Format {
	formats := append([]Format(nil), input...)
	// 视频高度和码率相同时保留 yt-dlp 的原始顺序。
	sort.SliceStable(formats, func(i, j int) bool {
		left, right := formats[i], formats[j]
		if left.Height != right.Height {
			return left.Height > right.Height
		}
		return left.Bitrate > right.Bitrate
	})
	return formats
}

// ErrDownloadBudget 表示任务只剩后续处理的预留时间，不能再尝试其他解析策略。
var ErrDownloadBudget = fmt.Errorf("download budget exhausted: %w", context.DeadlineExceeded)

// Download 先尝试直链和分轨合并，再尝试 HLS。调用方提供仅允许访问公网的客户端和独立的输出目录。
func Download(ctx context.Context, client *http.Client, info Info, formats []Format, dir string, limits Limits) (File, error) {
	// 检查已知时长并对候选格式排序。
	file := File{Info: info}
	if info.Duration > limits.Duration {
		return file, ErrDuration
	}
	a := access{client: client, requireAudio: hasAudio(formats)}
	formats = rankedFormats(formats)
	// 为上传和投递留出任务剩余时间的十分之一，最多三秒；不延长原有下载上限。
	budget := formatTimeout
	cause := context.DeadlineExceeded
	if deadline, ok := ctx.Deadline(); ok {
		left := time.Until(deadline)
		if available := left - min(left/10, 3*time.Second); available <= budget {
			budget, cause = available, ErrDownloadBudget
		}
	}
	ctx, cancel := context.WithTimeoutCause(ctx, budget, cause)
	defer cancel()
	candidate, err := a.downloadCandidates(ctx, file, formats, dir, limits)
	input := limits.inputLimits()
	if !errors.Is(err, bytelimit.ErrTooLarge) || input.Bytes <= limits.Bytes || ctx.Err() != nil {
		return candidate, err
	}
	// 只在普通候选均未成功且遇到大小限制后，允许额外一轮受限取件。
	candidate, err = a.downloadCandidates(ctx, file, formats, dir, input)
	if err != nil {
		return candidate, err
	}
	return finishInput(ctx, candidate, dir, limits)
}

func (a *access) downloadCandidates(ctx context.Context, file File, formats []Format, dir string, limits Limits) (File, error) {
	var complete, direct, hls []Format
	var lastErr error
	remember := func(err error) {
		if lastErr == nil || errors.Is(err, bytelimit.ErrTooLarge) || !errors.Is(lastErr, bytelimit.ErrTooLarge) {
			lastErr = err
		}
	}

	// 1. 按封装、编码和大小筛选候选，分别收集 HLS 和直链。
	for _, format := range formats {
		if (format.Protocol == "m3u8" || format.Protocol == "m3u8_native") && (format.VCodec == "" || avc(format.VCodec)) && (format.ACodec == "" || format.ACodec == "none" || aac(format.ACodec)) {
			hls = append(hls, format)
		}
	}
	for _, format := range formats {
		if ctx.Err() != nil {
			return file, context.Cause(ctx)
		}
		if !format.direct() || format.Ext != "mp4" || !avc(format.VCodec) && format.VCodec != "" {
			continue
		}
		split := format.ACodec == "none"
		if !split && !aac(format.ACodec) && format.ACodec != "" {
			continue
		}
		if format.Size > limits.Bytes {
			remember(bytelimit.ErrTooLarge)
			continue
		}
		if split && len(audioChoices(formats, limits.Bytes-format.Size)) == 0 {
			// 部分 Instagram 短视频本身无声。仅在来源未提供任何音轨时保留纯视频。
			if a.requireAudio {
				if len(audioChoices(formats, limits.inputLimits().Bytes)) > 0 {
					remember(bytelimit.ErrTooLarge)
				}
				continue
			}
			format.ACodec = ""
		}
		if aac(format.ACodec) {
			complete = append(complete, format)
		} else {
			direct = append(direct, format)
		}
	}

	// 2. 在直链与 HLS 之间分配尝试次数，优先下载直链。
	// 完整带声 MP4 不需要第二次取件或合并；各组内仍按高度和码率降序。
	direct = append(complete, direct...)
	if limits.Quality > 0 {
		preferQuality(direct, limits.Quality)
		preferQuality(hls, limits.Quality)
	}
	if slog.Default().Enabled(ctx, slog.LevelDebug) {
		var levels []int
		for _, group := range [][]Format{direct, hls} {
			for _, f := range group {
				if edge := f.shortEdge(); edge > 0 {
					levels = append(levels, edge)
				}
			}
		}
		slices.Sort(levels)
		slog.DebugContext(ctx, "可用视频档位", "short_edges", slices.Compact(levels), "quality_limit", limits.Quality, "input_bytes", limits.Bytes)
	}
	const attempts = 6
	hlsBudget := min(len(hls), maxHLSAttempts)
	directBudget := min(len(direct), attempts-hlsBudget)
	hlsBudget = min(len(hls), attempts-directBudget)
	if limits.Quality > 0 {
		// 偏好模式末项可能是最高的超额档，不能覆盖优先级更高的低档候选。
		direct, hls = direct[:directBudget], hls[:hlsBudget]
	} else {
		direct = limitCandidates(direct, directBudget)
		hls = limitCandidates(hls, hlsBudget)
	}
	candidates := append(direct, hls...)
	if limits.Quality > 0 {
		// 保持原有组内顺序，跨封装按短边偏好选档，防止高档直链挤掉合适的 HLS。
		preferQuality(candidates, limits.Quality)
	}
	for i, format := range candidates {
		if ctx.Err() != nil {
			return file, context.Cause(ctx)
		}
		start := time.Now()
		attempt, stop := attemptContext(ctx, i+1 < len(direct)+len(hls))
		var candidate File
		var err error
		stage := "download_direct"
		if format.direct() {
			candidate, err = a.tryDirect(attempt, file, format, formats, dir, limits)
		} else {
			stage = "download_hls"
			candidate, err = a.downloadHLS(attempt, file, format, dir, limits)
		}
		stop()
		diagnostic.Record(ctx, stage, start, Reason(err))
		if err == nil {
			reason := "auto"
			if limits.Quality > 0 {
				switch edge := format.shortEdge(); {
				case edge == 0:
					reason = "unknown_resolution"
				case edge == limits.Quality:
					reason = "preferred"
				case edge < limits.Quality:
					reason = "lower_available"
				default:
					reason = "higher_only"
				}
			}
			slog.DebugContext(ctx, "视频选流结果", "reason", reason, "quality_limit", limits.Quality, "selected_short_edge", format.shortEdge(), "strategy", stage, "candidate_index", i, "input_bytes", limits.Bytes)
		}
		if err == nil || errors.Is(err, ErrDuration) || errors.Is(err, ErrHelper) {
			return candidate, err
		}
		remember(err)
	}
	if ctx.Err() != nil {
		return file, context.Cause(ctx)
	}
	if lastErr != nil {
		return file, lastErr
	}
	return file, ErrUnavailable
}

// shortEdge 横竖屏按短边比较，旧提取器只有高度时沿用高度。
func (f Format) shortEdge() int {
	if f.Width > 0 && f.Height > 0 {
		return min(f.Width, f.Height)
	}
	return max(0, f.Height)
}

// preferQuality 优先选择不超过偏好且最接近的档位；缺少合适档位时尝试未知和最小超额档。
func preferQuality(formats []Format, limit int) {
	rank := func(f Format) int {
		edge := f.shortEdge()
		if edge <= limit {
			return -edge
		}
		return edge
	}
	sort.SliceStable(formats, func(i, j int) bool { return rank(formats[i]) < rank(formats[j]) })
}

// limitCandidates 截取候选列表时为排名最后的格式留一次尝试机会。
func limitCandidates(formats []Format, count int) []Format {
	if count == 0 {
		return nil
	}
	if len(formats) <= count {
		return formats
	}
	out := append([]Format(nil), formats[:count-1]...)
	return append(out, formats[len(formats)-1])
}

func (f Format) direct() bool {
	return (f.Protocol == "http" || f.Protocol == "https") && strings.HasPrefix(f.URL, f.Protocol+"://")
}

func avc(codec string) bool {
	return strings.HasPrefix(codec, "avc1") || strings.HasPrefix(codec, "avc3") || codec == "h264"
}
func aac(codec string) bool { return strings.HasPrefix(codec, "mp4a.40.") || codec == "aac" }

func hasAudio(formats []Format) bool {
	for _, format := range formats {
		if format.ACodec != "" && format.ACodec != "none" {
			return true
		}
	}
	return false
}

// attemptContext 为备用候选留出三分之一时间。剩余不足两段五秒的拨号窗口时，
// 不再继续切分，避免后续候选只分到数百毫秒；快速失败仍可继续回退。
func attemptContext(ctx context.Context, more bool) (context.Context, context.CancelFunc) {
	if deadline, ok := ctx.Deadline(); ok && more {
		left := time.Until(deadline)
		const minAttempt = 5 * time.Second
		if left >= 2*minAttempt {
			return context.WithDeadline(ctx, deadline.Add(-max(left/3, minAttempt)))
		}
	}
	return context.WithCancel(ctx)
}

// audioChoices 从已排序的候选中保留最多两个不同的 AAC 地址，限制单次视频下载的重试成本。
func audioChoices(formats []Format, limit int64) []Format {
	var choices []Format
	for _, f := range formats {
		if !f.direct() || (f.Ext != "m4a" && f.Ext != "mp4") || f.VCodec != "none" || !aac(f.ACodec) || f.Size > limit {
			continue
		}
		if len(choices) > 0 && choices[0].URL == f.URL {
			continue
		}
		choices = append(choices, f)
		if len(choices) == 2 {
			break
		}
	}
	return choices
}

func (a *access) tryDirect(ctx context.Context, file File, format Format, formats []Format, dir string, limits Limits) (File, error) {
	ctx, cancel := context.WithTimeout(ctx, trackTimeout)
	defer cancel()
	// 只有两个轨道都有明确大小时才预留音轨额度，估算值不用于并行决策。
	var choices []Format
	if format.ACodec == "none" && format.Size > 0 && format.Size < limits.Bytes {
		choices = audioChoices(formats, limits.Bytes-format.Size)
	}
	var v, firstAudio trackResult
	parallel := len(choices) > 0 && choices[0].Size > 0
	if parallel {
		v, firstAudio = a.fetchPair(ctx, format, choices[0], dir, limits.Bytes, len(choices) > 1)
		if firstAudio.path != "" {
			// 视频失败或任务在合并前取消时仍须回收已完成的音轨。
			defer func() {
				if firstAudio.path != "" {
					_ = os.Remove(firstAudio.path)
				}
			}()
		}
	} else {
		v = a.fetchTrack(ctx, "fetch_video", format, dir, limits.Bytes)
	}
	if v.err != nil {
		return file, v.err
	}
	defer func() {
		if file.Path != v.path {
			_ = os.Remove(v.path)
		}
	}()
	if format.ACodec != "none" {
		var err error
		file, err = verify(ctx, file, v.path, limits, a.requireAudio)
		return file, err
	}
	// 串行路径按视频实际大小选音轨。并行路径若失败，复用视频轨且不重复请求首选地址。
	if !parallel {
		choices = audioChoices(formats, limits.Bytes-v.size)
	}
	if len(choices) == 0 {
		return file, bytelimit.ErrTooLarge
	}
	var err error
	for i, audio := range choices {
		if ctx.Err() != nil {
			return file, context.Cause(ctx)
		}
		track := firstAudio
		firstAudio.path = ""
		if !parallel || i > 0 {
			attempt, stop := attemptContext(ctx, i+1 < len(choices))
			track = a.fetchTrack(attempt, "fetch_audio", audio, dir, limits.Bytes-v.size)
			stop()
		}
		err = track.err
		if err != nil {
			continue
		}
		var merged File
		merged, err = mergeMP4(ctx, file, dir, v.path, track.path, limits)
		_ = os.Remove(track.path)
		if !errors.Is(err, ErrUnavailable) && !errors.Is(err, ErrFormat) {
			return merged, err
		}
	}
	return file, err
}

type trackResult struct {
	path string
	size int64
	err  error
}

// fetchPair 只并行一对已知大小的轨道；调用方接管所有成功的文件，即使另一轨失败。
// 视频失败立即取消音频；若还有备用音轨，首选音频失败不应中断视频。
func (a *access) fetchPair(ctx context.Context, video, audio Format, dir string, limit int64, hasBackup bool) (trackResult, trackResult) {
	ctx, abort := context.WithCancelCause(ctx)
	defer abort(nil)
	done := make(chan trackResult, 1)
	go func() {
		track := a.fetchTrack(ctx, "fetch_audio", audio, dir, audio.Size)
		if track.err != nil && !hasBackup {
			abort(track.err)
		}
		done <- track
	}()
	v := a.fetchTrack(ctx, "fetch_video", video, dir, limit-audio.Size)
	if v.err != nil {
		abort(v.err)
	}
	// 取消也必须等待写入结束，避免任务目录提前清理。
	sound := <-done
	if errors.Is(v.err, context.Canceled) {
		v.err = context.Cause(ctx)
	}
	return v, sound
}

// fetchTrack 按实际取件时间记录单轨结果，成功文件交由调用方清理。
func (a *access) fetchTrack(ctx context.Context, stage string, format Format, dir string, limit int64) trackResult {
	start := time.Now()
	path, size, err := a.downloadTrack(ctx, format, dir, limit)
	diagnostic.Record(ctx, stage, start, Reason(err))
	return trackResult{path, size, err}
}

func (a *access) downloadTrack(ctx context.Context, format Format, dir string, limit int64) (string, int64, error) {
	if limit <= 0 || format.Size > limit {
		return "", 0, bytelimit.ErrTooLarge
	}
	u, err := url.Parse(format.URL)
	if err != nil {
		return "", 0, ErrUnavailable
	}
	resp, err := network.Get(ctx, a.client, u, extractorHeaders(format.Headers))
	if errors.Is(err, network.ErrInvalidURL) {
		return "", 0, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.ContentLength > limit {
		return "", 0, bytelimit.ErrTooLarge
	}
	out, err := os.CreateTemp(dir, "track-*.mp4")
	if err != nil {
		return "", 0, err
	}
	name := out.Name()
	copyErr := bytelimit.Copy(out, resp.Body, limit)
	stat, statErr := out.Stat()
	if err := errors.Join(copyErr, statErr, out.Close()); err != nil {
		_ = os.Remove(name)
		return "", 0, err
	}
	if !mp4Header(name) {
		_ = os.Remove(name)
		return "", 0, fmt.Errorf("video track is not MP4: %w", ErrFormat)
	}
	return name, stat.Size(), nil
}

// CleanMetadata 将 ASCII 控制字符替换为空格，去掉首尾空白后最多保留 240 个字符。
func CleanMetadata(raw string) string {
	clean := strings.Map(func(r rune) rune {
		if r < ' ' || r == '\u007f' {
			return ' '
		}
		return r
	}, raw)
	runes := []rune(strings.TrimSpace(clean))
	return string(runes[:min(len(runes), maxMetadataRunes)])
}
