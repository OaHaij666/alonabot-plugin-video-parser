package video

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
)

var extractorNames = map[string]string{
	"bilibili":  "BiliBili",
	"acfun":     "AcFunVideo",
	"douyin":    "Douyin",
	"weibo":     "Weibo,WeiboVideo",
	"xhs":       "XiaoHongShu",
	"zhihu":     "Zhihu",
	"tiktok":    "TikTok,vm.tiktok",
	"youtube":   "youtube",
	"instagram": "Instagram,InstagramIOS",
	"twitter":   "twitter",
}

func supportsExtractor(platform string) bool { return extractorNames[platform] != "" }

// yt-dlp returns header values as strings, while the HTTP client accepts a list
// of values. Decode only the innocuous headers used by media CDNs.
type extractorFormat struct {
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

func (f *extractorFormat) UnmarshalJSON(data []byte) error {
	type plain extractorFormat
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
		if value == "" || len(value) > 1024 || strings.ContainsAny(value, "\r\n\x00") {
			continue
		}
		if key == "Referer" || key == "Origin" {
			u, err := url.Parse(value)
			if err != nil || safehttp.CheckURL(u) != nil {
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

type extractorInfo struct {
	Title    string            `json:"title"`
	Uploader string            `json:"uploader"`
	Channel  string            `json:"channel"`
	Seconds  json.Number       `json:"duration"`
	IsLive   bool              `json:"is_live"`
	Formats  []extractorFormat `json:"formats"`
}

const extractorTemplate = `{"title":%(title)j,"uploader":%(uploader)j,"channel":%(channel)j,"duration":%(duration)j,"is_live":%(is_live)j,"formats":%(formats.:.{url,protocol,ext,vcodec,acodec,http_headers,height,tbr,filesize,filesize_approx})j}`

func (a *access) extract(ctx context.Context, item link.Link, info Info, dir string, opts Options) (File, error) {
	file := File{Info: info}
	if !supportsExtractor(item.Platform) || opts.Limits.Bytes <= 0 || opts.Limits.Duration <= 0 {
		return file, ErrUnavailable
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return file, err
	}
	page, err := a.extractorURL(ctx, item)
	if err != nil {
		return file, err
	}
	meta, err := a.extractorMetadata(ctx, item.Platform, page, dir)
	if err == nil {
		file.Info.Title = cleanMetadata(meta.Title)
		file.Info.Author = cleanMetadata(meta.Uploader)
		if file.Info.Author == "" {
			file.Info.Author = cleanMetadata(meta.Channel)
		}
		if duration, parseErr := time.ParseDuration(string(meta.Seconds) + "s"); parseErr == nil && duration > 0 {
			file.Info.Duration = duration
		}
		if meta.IsLive {
			return file, ErrUnavailable
		}
		if file.Info.Duration > opts.Limits.Duration {
			return file, ErrDuration
		}
		if item.Platform == "tiktok" {
			candidate, downloadErr := a.tiktokMP4(ctx, file, page, dir, opts.Limits)
			if downloadErr == nil || errors.Is(downloadErr, ErrDuration) || errors.Is(downloadErr, safehttp.ErrTooLarge) {
				return candidate, downloadErr
			}
		}
		file, err = a.downloadCandidates(ctx, file, rankedFormats(meta.Formats), dir, opts.Limits)
	}
	if item.Platform != "bilibili" || err == nil || errors.Is(err, ErrDuration) || ctx.Err() != nil {
		return file, err
	}
	candidate, progressiveErr := a.bilibiliProgressive(ctx, file, page, dir, opts.Limits)
	if progressiveErr == nil || !errors.Is(progressiveErr, ErrUnavailable) {
		return candidate, progressiveErr
	}
	return candidate, err
}

func cleanMetadata(raw string) string {
	clean := strings.Map(func(r rune) rune {
		if r < ' ' || r == '\u007f' {
			return ' '
		}
		return r
	}, raw)
	runes := []rune(strings.TrimSpace(clean))
	return string(runes[:min(len(runes), 240)])
}

func (a *access) extractorURL(ctx context.Context, item link.Link) (string, error) {
	if item.URL == nil || safehttp.CheckURL(item.URL) != nil {
		return "", ErrUnavailable
	}
	page := *item.URL
	host := page.Hostname()
	short := host == "b23.tv" || host == "t.cn" || host == "xhslink.com" || host == "xhslink.cn" ||
		host == "v.douyin.com" || item.Platform == "instagram" && strings.HasPrefix(page.Path, "/share/")
	if short {
		redirectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		resp, err := safehttp.Get(redirectCtx, a.client, &page, nil)
		if err != nil {
			return "", ErrUnavailable
		}
		_ = resp.Body.Close()
		resolved, ok := link.Parse(resp.Request.URL.String())
		if !ok || resolved.Platform != item.Platform {
			return "", ErrUnavailable
		}
		page = *resolved.URL
	}
	q := page.Query()
	switch item.Platform {
	case "bilibili":
		page.Host = "www.bilibili.com"
		part, err := strconv.Atoi(q.Get("p"))
		if err != nil || part < 1 {
			part = 1
		}
		page.RawQuery = url.Values{"p": {strconv.Itoa(part)}}.Encode()
	case "acfun":
		page.Host = "www.acfun.cn"
	case "douyin":
		id := strings.TrimPrefix(strings.TrimPrefix(strings.Trim(page.Path, "/"), "share/"), "video/")
		if id == "" {
			id = q.Get("modal_id")
		}
		if len(id) > 20 || strings.Trim(id, "0123456789") != "" || id == "" {
			return "", ErrUnavailable
		}
		page.Host, page.Path, page.RawPath, page.RawQuery = "www.douyin.com", "/video/"+id, "", ""
	case "xhs":
		page.Host = "www.xiaohongshu.com"
	case "youtube":
		if q.Has("list") {
			q.Del("list")
			q.Del("index")
			page.RawQuery = q.Encode()
		}
	}
	page.Fragment = ""
	return page.String(), nil
}

func (a *access) extractorMetadata(ctx context.Context, platform, page, dir string) (extractorInfo, error) {
	var meta extractorInfo
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	proxy, err := safehttp.Proxy(ctx, a.operatorProxy, a.dnsOverHTTPS)
	if err != nil {
		return meta, ErrBackend
	}
	args := []string{
		"--ignore-config", "--no-plugin-dirs", "--no-remote-components", "--no-js-runtimes", "--no-cache-dir",
		"--no-playlist", "--playlist-items", "1", "--no-check-formats", "--no-progress", "--no-warnings", "--simulate",
		"--socket-timeout", "8", "--retries", "0", "--extractor-retries", "0", "--proxy", proxy,
		"--use-extractors", exactExtractorNames(platform), "--output-na-placeholder", "null", "--print", extractorTemplate,
	}
	args = append(args, "--", page)
	if err := helperJSON(ctx, dir, "yt-dlp", 1<<20, &meta, args...); err != nil {
		return meta, err
	}
	return meta, nil
}

func exactExtractorNames(platform string) string {
	names := strings.Split(extractorNames[platform], ",")
	for i, name := range names {
		names[i] = "^" + strings.ReplaceAll(name, ".", `\.`) + "$"
	}
	return strings.Join(names, ",")
}

func rankedFormats(input []extractorFormat) []extractorFormat {
	formats := append([]extractorFormat(nil), input...)
	// Preserve yt-dlp's ordering for otherwise equivalent formats.
	sort.SliceStable(formats, func(i, j int) bool {
		left, right := formats[i], formats[j]
		if left.Height != right.Height {
			return left.Height > right.Height
		}
		return left.Bitrate > right.Bitrate
	})
	return formats
}

func (a *access) downloadCandidates(ctx context.Context, file File, formats []extractorFormat, dir string, limits Limits) (File, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var direct, hls []extractorFormat
	var lastErr error
	remember := func(err error) {
		if lastErr == nil || errors.Is(err, safehttp.ErrTooLarge) || !errors.Is(lastErr, safehttp.ErrTooLarge) {
			lastErr = err
		}
	}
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
			remember(safehttp.ErrTooLarge)
			continue
		}
		if split && bestAudio(formats, limits.Bytes-format.Size) == nil {
			// Some posts, including silent Instagram Reels, provide no audio format.
			// Keep their video when the source exposes no audio at all.
			if hasAudio(formats) {
				continue
			}
			format.ACodec = ""
		}
		direct = append(direct, format)
	}
	const attempts = 6
	hlsBudget := min(len(hls), 3)
	directBudget := min(len(direct), attempts-hlsBudget)
	hlsBudget = min(len(hls), attempts-directBudget)
	for _, format := range limitCandidates(direct, directBudget) {
		if ctx.Err() != nil {
			return file, ctx.Err()
		}
		candidate, err := a.tryDirect(ctx, file, format, formats, dir, limits)
		if err == nil || errors.Is(err, ErrDuration) || errors.Is(err, ErrHelper) {
			return candidate, err
		}
		remember(err)
	}
	for _, format := range limitCandidates(hls, hlsBudget) {
		if ctx.Err() != nil {
			return file, ctx.Err()
		}
		candidate, err := a.downloadHLS(ctx, file, format, dir, limits)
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

// Always retain the smallest variant when the full quality ladder exceeds the attempt budget.
func limitCandidates(formats []extractorFormat, count int) []extractorFormat {
	if count == 0 {
		return nil
	}
	if len(formats) <= count {
		return formats
	}
	out := append([]extractorFormat(nil), formats[:count-1]...)
	return append(out, formats[len(formats)-1])
}

func (f extractorFormat) direct() bool {
	return (f.Protocol == "http" || f.Protocol == "https") && strings.HasPrefix(f.URL, f.Protocol+"://")
}

func avc(codec string) bool {
	return strings.HasPrefix(codec, "avc1") || strings.HasPrefix(codec, "avc3") || codec == "h264"
}
func aac(codec string) bool { return strings.HasPrefix(codec, "mp4a.40.") || codec == "aac" }

func hasAudio(formats []extractorFormat) bool {
	for _, format := range formats {
		if format.ACodec != "" && format.ACodec != "none" {
			return true
		}
	}
	return false
}

func bestAudio(formats []extractorFormat, limit int64) *extractorFormat {
	var best *extractorFormat
	for i := range formats {
		f := &formats[i]
		if f.direct() && (f.Ext == "m4a" || f.Ext == "mp4") && f.VCodec == "none" && aac(f.ACodec) && f.Size <= limit && (best == nil || f.Bitrate > best.Bitrate) {
			best = f
		}
	}
	return best
}

func (a *access) tryDirect(ctx context.Context, file File, format extractorFormat, formats []extractorFormat, dir string, limits Limits) (File, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	path, size, err := a.downloadTrack(ctx, format, dir, limits.Bytes)
	if err != nil {
		return file, err
	}
	defer func() {
		if file.Path != path {
			_ = os.Remove(path)
		}
	}()
	if format.ACodec != "none" {
		file, err = verify(ctx, file, path, limits)
		return file, err
	}
	audio := bestAudio(formats, limits.Bytes-size)
	if audio == nil {
		return file, safehttp.ErrTooLarge
	}
	audioPath, _, err := a.downloadTrack(ctx, *audio, dir, limits.Bytes-size)
	if err != nil {
		return file, err
	}
	defer os.Remove(audioPath)
	return mergeMP4(ctx, file, dir, path, audioPath, limits)
}

func (a *access) downloadTrack(ctx context.Context, format extractorFormat, dir string, limit int64) (string, int64, error) {
	if limit <= 0 || format.Size > limit {
		return "", 0, safehttp.ErrTooLarge
	}
	u, err := url.Parse(format.URL)
	if err != nil || safehttp.CheckURL(u) != nil {
		return "", 0, ErrUnavailable
	}
	resp, err := safehttp.Get(ctx, a.client, u, extractorHeaders(format.Headers))
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.ContentLength > limit {
		return "", 0, safehttp.ErrTooLarge
	}
	out, err := os.CreateTemp(dir, "track-*.mp4")
	if err != nil {
		return "", 0, err
	}
	name := out.Name()
	copyErr := safehttp.Copy(out, resp.Body, limit)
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
