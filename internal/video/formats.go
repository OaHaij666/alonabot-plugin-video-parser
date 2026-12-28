package video

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
)

type access struct{ client *http.Client }

// Format 描述一个媒体候选项，可以是完整视频、单独的音视频轨或 HLS 播放列表。
type Format struct {
	URL        string      `json:"url"`
	Protocol   string      `json:"protocol"`
	Ext        string      `json:"ext"`
	VCodec     string      `json:"vcodec"`
	ACodec     string      `json:"acodec"`
	Headers    http.Header `json:"-"`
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

// Download 先尝试直链和分轨合并，再尝试 HLS。调用方提供仅允许访问公网的客户端和独立的输出目录。
func Download(ctx context.Context, client *http.Client, info Info, formats []Format, dir string, limits Limits) (File, error) {
	// 1. 检查已知时长并对候选格式排序。
	file := File{Info: info}
	if info.Duration > limits.Duration {
		return file, ErrDuration
	}
	a := access{client: client}
	formats = rankedFormats(formats)
	ctx, cancel := context.WithTimeout(ctx, formatTimeout)
	defer cancel()
	var direct, hls []Format
	var lastErr error
	remember := func(err error) {
		if lastErr == nil || errors.Is(err, bytelimit.ErrTooLarge) || !errors.Is(lastErr, bytelimit.ErrTooLarge) {
			lastErr = err
		}
	}

	// 2. 按封装、编码和大小筛选候选，分别收集 HLS 和直链。
	for _, format := range formats {
		if (format.Protocol == "m3u8" || format.Protocol == "m3u8_native") && (format.VCodec == "" || avc(format.VCodec)) && (format.ACodec == "" || format.ACodec == "none" || aac(format.ACodec)) {
			hls = append(hls, format)
		}
	}
	for _, format := range formats {
		if ctx.Err() != nil {
			return file, ctx.Err()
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
		if split && bestAudio(formats, limits.Bytes-format.Size) == nil {
			// 部分 Instagram 短视频本身无声。仅在来源未提供任何音轨时保留纯视频。
			if hasAudio(formats) {
				continue
			}
			format.ACodec = ""
		}
		direct = append(direct, format)
	}

	// 3. 在直链与 HLS 之间分配尝试次数，优先下载直链。
	const attempts = 6
	hlsBudget := min(len(hls), maxHLSAttempts)
	directBudget := min(len(direct), attempts-hlsBudget)
	hlsBudget = min(len(hls), attempts-directBudget)
	for _, format := range limitCandidates(direct, directBudget) {
		if ctx.Err() != nil {
			return file, ctx.Err()
		}
		start := time.Now()
		candidate, err := a.tryDirect(ctx, file, format, formats, dir, limits)
		diagnostic.Record(ctx, "download_direct", start, Reason(err))
		if err == nil || errors.Is(err, ErrDuration) || errors.Is(err, ErrHelper) {
			return candidate, err
		}
		remember(err)
	}
	for _, format := range limitCandidates(hls, hlsBudget) {
		if ctx.Err() != nil {
			return file, ctx.Err()
		}
		start := time.Now()
		candidate, err := a.downloadHLS(ctx, file, format, dir, limits)
		diagnostic.Record(ctx, "download_hls", start, Reason(err))
		if err == nil || errors.Is(err, ErrDuration) || errors.Is(err, ErrHelper) {
			return candidate, err
		}
		remember(err)
	}
	if ctx.Err() != nil {
		return file, ctx.Err()
	}
	if lastErr != nil {
		return file, lastErr
	}
	return file, ErrUnavailable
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

func bestAudio(formats []Format, limit int64) *Format {
	var best *Format
	for i := range formats {
		f := &formats[i]
		if f.direct() && (f.Ext == "m4a" || f.Ext == "mp4") && f.VCodec == "none" && aac(f.ACodec) && f.Size <= limit && (best == nil || f.Bitrate > best.Bitrate) {
			best = f
		}
	}
	return best
}

func (a *access) tryDirect(ctx context.Context, file File, format Format, formats []Format, dir string, limits Limits) (File, error) {
	ctx, cancel := context.WithTimeout(ctx, trackTimeout)
	defer cancel()
	start := time.Now()
	path, size, err := a.downloadTrack(ctx, format, dir, limits.Bytes)
	diagnostic.Record(ctx, "fetch_video", start, Reason(err))
	if err != nil {
		return file, err
	}
	defer func() {
		if file.Path != path {
			_ = os.Remove(path)
		}
	}()
	if format.ACodec != "none" {
		file, err = Verify(ctx, file, path, limits)
		return file, err
	}
	audio := bestAudio(formats, limits.Bytes-size)
	if audio == nil {
		return file, bytelimit.ErrTooLarge
	}
	start = time.Now()
	audioPath, _, err := a.downloadTrack(ctx, *audio, dir, limits.Bytes-size)
	diagnostic.Record(ctx, "fetch_audio", start, Reason(err))
	if err != nil {
		return file, err
	}
	defer os.Remove(audioPath)
	return mergeMP4(ctx, file, dir, path, audioPath, limits)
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
