// Package preview 从公开的 HTML 和 JSON 文档中提取视频地址和元数据。
package preview

import (
	"bytes"
	"errors"
	"math"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrNoVideo 表示未找到可用的媒体地址。
var ErrNoVideo = errors.New("no direct video source in preview")

// ErrDocumentTooLarge 表示文档大小超过 [MaxDocumentBytes]。
var ErrDocumentTooLarge = errors.New("preview document too large")

// MaxDocumentBytes 是单份预览文档的字节数上限。
const MaxDocumentBytes = 8 << 20

const maxJSONDepth = 24

// Result 保存文档中声明的视频信息。时长未知时，Duration 为零。
// MediaURL 可能指向视频文件或播放列表。调用方须校验目标地址和每次重定向的地址，
// 并在下载时检查响应、限制传输字节数。
type Result struct {
	Title    string
	Author   string
	MediaURL string
	Duration time.Duration
}

// Extract 自动识别 JSON 或 HTML，提取首个可用的媒体地址。
// 若文档含相对链接，调用方应传入重定向后的页面地址 pageURL。
// 返回 [ErrNoVideo] 时，结果中仍可能包含标题、作者或时长。
func Extract(body []byte, pageURL *url.URL) (Result, error) {
	if len(body) > MaxDocumentBytes {
		return Result{}, ErrDocumentTooLarge
	}
	body = trimDocument(body)
	if len(body) > 0 && (body[0] == '{' || body[0] == '[') {
		return ExtractJSON(body, pageURL)
	}
	return ExtractHTML(body, pageURL)
}

func trimDocument(body []byte) []byte {
	return bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(body), []byte("\xef\xbb\xbf")))
}

func (r *Result) fillMetadata(fallback Result) {
	if r.Title == "" {
		r.Title = fallback.Title
	}
	if r.Author == "" {
		r.Author = fallback.Author
	}
	if r.Duration == 0 {
		r.Duration = fallback.Duration
	}
}

func (r Result) finish() (Result, error) {
	if r.MediaURL == "" {
		return r, ErrNoVideo
	}
	return r, nil
}

func absoluteMediaURL(raw string, pageURL *url.URL) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "#") || strings.ContainsAny(raw, "\\\r\n\t") {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Opaque != "" {
		return nil
	}
	if pageURL != nil {
		parsed = pageURL.ResolveReference(parsed)
	}
	if (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" || parsed.User != nil {
		return nil
	}
	parsed.Fragment = ""
	parsed.RawFragment = ""
	if pageURL != nil && parsed.Scheme == pageURL.Scheme && parsed.Host == pageURL.Host && parsed.EscapedPath() == pageURL.EscapedPath() && parsed.RawQuery == pageURL.RawQuery {
		return nil
	}
	return parsed
}

// mediaURL 筛选媒体地址。来源未明确声明为媒体时，须根据 MIME 类型或文件扩展名确认，
// 避免将 Open Graph 中的播放器页面误判为视频。
func mediaURL(raw, mime string, pageURL *url.URL, explicit bool) string {
	parsed := absoluteMediaURL(raw, pageURL)
	if parsed == nil {
		return ""
	}
	mime, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(mime)), ";")
	mime = strings.TrimSpace(mime)
	switch path.Ext(strings.ToLower(parsed.Path)) {
	case ".htm", ".html", ".xhtml", ".swf", ".png", ".jpg", ".jpeg", ".webp", ".avif", ".gif", ".svg", ".mp3", ".m4a", ".aac", ".wav", ".vtt", ".srt":
		return ""
	}
	if mime != "" && mime != "application/octet-stream" {
		if strings.HasPrefix(mime, "video/") || mime == "application/vnd.apple.mpegurl" || mime == "application/x-mpegurl" || mime == "application/dash+xml" {
			return parsed.String()
		}
		return ""
	}
	if explicit {
		return parsed.String()
	}
	switch path.Ext(strings.ToLower(parsed.Path)) {
	case ".mp4", ".m4v", ".webm", ".mov", ".mkv", ".flv", ".ogv", ".3gp", ".m3u8", ".mpd":
		return parsed.String()
	default:
		return ""
	}
}

var isoDuration = regexp.MustCompile(`^P(?:(\d+(?:\.\d+)?)D)?(?:T(?:(\d+(?:\.\d+)?)H)?(?:(\d+(?:\.\d+)?)M)?(?:(\d+(?:\.\d+)?)S)?)?$`)

func parseDuration(value string) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseFloat(value, 64); err == nil {
		return durationSeconds(seconds)
	}
	matches := isoDuration.FindStringSubmatch(value)
	if matches == nil || strings.HasSuffix(value, "T") {
		return 0
	}
	var seconds float64
	for i, units := range [...]float64{86400, 3600, 60, 1} {
		if n, err := strconv.ParseFloat(matches[i+1], 64); err == nil {
			seconds += n * units
		} else if matches[i+1] != "" {
			return 0
		}
	}
	return durationSeconds(seconds)
}

func durationSeconds(seconds float64) time.Duration {
	nanoseconds := seconds * float64(time.Second)
	if !(nanoseconds > 0 && nanoseconds < float64(math.MaxInt64)) {
		return 0
	}
	return time.Duration(nanoseconds)
}
