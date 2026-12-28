// Package bilibili 查询 B 站稿件和分 P 的播放地址，并支持管理员主动登录。
package bilibili

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// Download 按分 P 下载公开的 HTML5 视频。调用方须提供仅允许访问公网且会检查重定向的客户端，并负责清理 dir。
func Download(ctx context.Context, client *http.Client, file video.File, canonicalURL, dir string, limits video.Limits) (video.File, error) {
	return download(ctx, client, file, canonicalURL, dir, limits, "")
}

// download 复用游客流程，只有播放地址接口可收到经过校验的会话值。
func download(ctx context.Context, client *http.Client, file video.File, canonicalURL, dir string, limits video.Limits, session string) (video.File, error) {
	// 1. 从规范化链接提取稿件编号和分 P 序号。
	ctx, cancel := context.WithTimeout(ctx, publicTimeout)
	defer cancel()
	api := fixedOriginClient(client)
	u, ok := link.URL(canonicalURL)
	if !ok || u.Host != pageHost || !biliVideo.MatchString(u.Path) {
		return file, errors.New("bilibili: invalid video URL")
	}
	id := strings.TrimSuffix(u.Path[len("/video/"):], "/")
	q := url.Values{}
	if strings.EqualFold(id[:2], "bv") {
		q.Set("bvid", "BV"+id[2:])
	} else {
		q.Set("aid", id[2:])
	}
	page := 1
	if v := u.Query(); v.Has(partKey) {
		var err error
		page, err = strconv.Atoi(v.Get(partKey))
		if err != nil || page < 1 {
			return file, errors.New("bilibili: invalid page")
		}
	}

	// 2. 查询稿件详情，取得各分 P 对应的 CID 和时长。
	var view struct {
		Title string
		Owner struct{ Name string }
		Pages []struct {
			CID      int64
			Page     int
			Duration int64
		}
	}
	if err := get(ctx, api, viewPath, q, "", &view); err != nil {
		return file, fmt.Errorf("%w: %w", video.ErrUnavailable, err)
	}

	// 3. 仅为选中的分 P 请求播放地址，保留已有的标题和作者。
	for _, part := range view.Pages {
		if part.Page != page {
			continue
		}
		if part.CID <= 0 || part.Duration <= 0 {
			return file, fmt.Errorf("%w: invalid part metadata", video.ErrUnavailable)
		}
		if part.Duration > int64(limits.Duration/time.Second) {
			return file, video.ErrDuration
		}
		if file.Info.Title == "" {
			file.Info.Title = video.CleanMetadata(view.Title)
		}
		if file.Info.Author == "" {
			file.Info.Author = video.CleanMetadata(view.Owner.Name)
		}
		if file.Info.Duration == 0 {
			file.Info.Duration = time.Duration(part.Duration) * time.Second
		}
		q.Set("cid", strconv.FormatInt(part.CID, 10))
		q.Set("fnval", mp4Flag)
		q.Set("platform", "html5")
		return downloadPart(ctx, api, client, file, dir, limits, q, session)
	}
	return file, fmt.Errorf("%w: bilibili page %d unavailable", video.ErrUnavailable, page)
}

func downloadPart(ctx context.Context, api, client *http.Client, file video.File, dir string, limits video.Limits, q url.Values, session string) (video.File, error) {
	media := *client
	media.Jar = nil
	media.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !AllowedMediaURL(req.URL) {
			return http.ErrUseLastResponse
		}
		if err := client.CheckRedirect(req, via); err != nil {
			return err
		}
		req.Header.Set("Referer", referer)
		return nil
	}
	var lastErr error
	qualities := []string{quality720p, quality360p}
	if limits.Quality > 0 && limits.Quality < 720 {
		qualities = []string{quality360p, quality720p}
	}
	// 两档都无法直接发送时，才对不超过输入硬限制的较小来源尝试压缩。
	var oversized string
	var smallest int64
	normal := limits
	normal.InputBytes = 0
	for _, quality := range qualities {
		q.Set("qn", quality)
		stream, size, err := playURL(ctx, api, q, session)
		if ctx.Err() != nil {
			return file, ctx.Err()
		}
		if err != nil {
			if lastErr == nil || errors.Is(lastErr, video.ErrUnavailable) {
				lastErr = fmt.Errorf("%w: %w", video.ErrUnavailable, err)
			}
			continue
		}
		var candidate video.File
		if size > limits.Bytes {
			err = bytelimit.ErrTooLarge
		} else {
			candidate, err = video.DownloadMP4(ctx, &media, file.Info, stream, http.Header{"Referer": {referer}}, dir, normal)
		}
		if errors.Is(err, bytelimit.ErrTooLarge) && limits.InputBytes > limits.Bytes && size <= limits.InputBytes && (oversized == "" || size > 0 && (smallest == 0 || size < smallest)) {
			oversized, smallest = stream, size
		}
		if err == nil || errors.Is(err, video.ErrDuration) || errors.Is(err, video.ErrHelper) {
			return candidate, err
		}
		if !errors.Is(lastErr, bytelimit.ErrTooLarge) {
			lastErr = err
		}
	}
	if oversized != "" {
		return video.DownloadMP4(ctx, &media, file.Info, oversized, http.Header{"Referer": {referer}}, dir, limits)
	}
	return file, lastErr
}

func playURL(ctx context.Context, api *http.Client, q url.Values, session string) (string, int64, error) {
	var play struct {
		DURL []struct {
			URL  string
			Size int64
		}
	}
	if err := get(ctx, api, playPath, q, session, &play); err != nil {
		return "", 0, err
	}
	if len(play.DURL) != 1 {
		return "", 0, fmt.Errorf("bilibili: expected one public stream, got %d", len(play.DURL))
	}
	stream := play.DURL[0]
	u, err := url.Parse(stream.URL)
	if err != nil || !AllowedMediaURL(u) || stream.Size < 0 {
		return "", 0, errors.New("bilibili: invalid public stream")
	}
	return stream.URL, stream.Size, nil
}

// AllowedMediaURL 检查媒体地址是否属于允许的域名，首次请求和每次重定向都要检查。
func AllowedMediaURL(u *url.URL) bool {
	if network.CheckURL(u) != nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return strings.HasSuffix(host, ".bilivideo.com") || strings.HasSuffix(host, ".bilivideo.cn") || strings.HasSuffix(host, ".bilibili.com")
}

// fixedOriginClient 复用已校验的传输，不继承 Cookie Jar，也不跟随重定向。
func fixedOriginClient(client *http.Client) *http.Client {
	return &http.Client{Transport: client.Transport, Timeout: client.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func get(ctx context.Context, api *http.Client, path string, q url.Values, session string, out any) error {
	headers := http.Header{"Referer": {referer}}
	if path != dynamicPath {
		headers.Set("User-Agent", "alonabot-plugin-video-parser")
	}
	if (path == playPath || path == dynamicPath || path == sessionStatusPath) && session != "" {
		headers.Set("Cookie", (&http.Cookie{Name: sessionCookie, Value: session}).String())
	}
	_, err := apiGet(ctx, api, apiHost, path, q, headers, out)
	return err
}

type apiCodeError struct {
	path string
	code int
}

func (e apiCodeError) Error() string { return fmt.Sprintf("bilibili: %s API code %d", e.path, e.code) }

// apiGet 只由包内固定的 B 站 API 调用，返回响应头供扫码成功时读取已签发的 Cookie。
func apiGet(ctx context.Context, api *http.Client, host, path string, q url.Values, headers http.Header, out any) (http.Header, error) {
	u := &url.URL{Scheme: "https", Host: host, Path: path, RawQuery: q.Encode()}
	resp, err := network.Get(ctx, api, u, headers)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("bilibili: %s: %w", path, err)
	}
	defer resp.Body.Close()
	var body bytes.Buffer
	if err := bytelimit.Copy(&body, resp.Body, maxAPIBytes); err != nil {
		return nil, err
	}
	var result struct {
		Code *int
		Data json.RawMessage
	}
	if json.Unmarshal(body.Bytes(), &result) != nil || result.Code == nil {
		return nil, fmt.Errorf("bilibili: %s invalid response", path)
	}
	if *result.Code != 0 {
		return nil, apiCodeError{path: path, code: *result.Code}
	}
	if json.Unmarshal(result.Data, out) != nil {
		return nil, fmt.Errorf("bilibili: %s invalid data", path)
	}
	return resp.Header, nil
}
