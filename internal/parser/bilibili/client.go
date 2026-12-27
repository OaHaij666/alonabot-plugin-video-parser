// Package bilibili 通过游客接口查询 B 站稿件和分 P 的播放地址。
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

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// Download 按分 P 下载公开的 HTML5 视频。调用方须传入带重定向检查的 safehttp 客户端并负责清理 dir。
func Download(ctx context.Context, client *http.Client, file video.File, canonicalURL, dir string, limits video.Limits) (video.File, error) {
	// 1. 从规范化链接提取稿件编号和分 P 序号。
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	api := &http.Client{Transport: client.Transport, Timeout: client.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	item, ok := link.Parse(canonicalURL)
	if !ok || item.Platform != "bilibili" || item.URL.Host != "www.bilibili.com" {
		return file, errors.New("bilibili: invalid video URL")
	}
	id := strings.TrimSuffix(item.URL.Path[len("/video/"):], "/")
	q := url.Values{}
	if strings.EqualFold(id[:2], "bv") {
		q.Set("bvid", "BV"+id[2:])
	} else {
		q.Set("aid", id[2:])
	}
	page := 1
	if v := item.URL.Query(); v.Has("p") {
		var err error
		page, err = strconv.Atoi(v.Get("p"))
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
	if err := get(ctx, api, "/x/web-interface/view", q, &view); err != nil {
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
		q.Set("fnval", "1")
		q.Set("platform", "html5")
		return downloadPart(ctx, api, client, file, dir, limits, q)
	}
	return file, fmt.Errorf("%w: bilibili page %d unavailable", video.ErrUnavailable, page)
}

func downloadPart(ctx context.Context, api, client *http.Client, file video.File, dir string, limits video.Limits, q url.Values) (video.File, error) {
	media := *client
	media.Jar = nil
	media.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !AllowedMediaURL(req.URL) {
			return http.ErrUseLastResponse
		}
		if err := client.CheckRedirect(req, via); err != nil {
			return err
		}
		req.Header.Set("Referer", "https://www.bilibili.com/")
		return nil
	}
	var lastErr error
	for _, quality := range []string{"64", "16"} {
		q.Set("qn", quality)
		stream, size, err := playURL(ctx, api, q)
		if ctx.Err() != nil {
			return file, ctx.Err()
		}
		if err != nil {
			if lastErr == nil || errors.Is(lastErr, video.ErrUnavailable) {
				lastErr = fmt.Errorf("%w: %w", video.ErrUnavailable, err)
			}
			continue
		}
		if size > limits.Bytes {
			lastErr = safehttp.ErrTooLarge
			continue
		}
		candidate, err := video.DownloadMP4(ctx, &media, file.Info, stream, http.Header{"Referer": {"https://www.bilibili.com/"}}, dir, limits)
		if err == nil || errors.Is(err, video.ErrDuration) || errors.Is(err, video.ErrHelper) {
			return candidate, err
		}
		if !errors.Is(lastErr, safehttp.ErrTooLarge) {
			lastErr = err
		}
	}
	return file, lastErr
}

func playURL(ctx context.Context, api *http.Client, q url.Values) (string, int64, error) {
	var play struct {
		DURL []struct {
			URL  string
			Size int64
		}
	}
	if err := get(ctx, api, "/x/player/playurl", q, &play); err != nil {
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
	if safehttp.CheckURL(u) != nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return strings.HasSuffix(host, ".bilivideo.com") || strings.HasSuffix(host, ".bilivideo.cn") || strings.HasSuffix(host, ".bilibili.com")
}

func get(ctx context.Context, api *http.Client, path string, q url.Values, out any) error {
	u := &url.URL{Scheme: "https", Host: "api.bilibili.com", Path: path, RawQuery: q.Encode()}
	resp, err := safehttp.Get(ctx, api, u, http.Header{"User-Agent": {"alonabot-plugin-video-parser"}, "Referer": {"https://www.bilibili.com/"}})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("bilibili: %s: %w", path, err)
	}
	defer resp.Body.Close()
	var body bytes.Buffer
	if err := safehttp.Copy(&body, resp.Body, 512<<10); err != nil {
		return err
	}
	var result struct {
		Code *int
		Data json.RawMessage
	}
	if json.Unmarshal(body.Bytes(), &result) != nil || result.Code == nil {
		return fmt.Errorf("bilibili: %s invalid response", path)
	}
	if *result.Code != 0 {
		return fmt.Errorf("bilibili: %s API code %d", path, *result.Code)
	}
	if json.Unmarshal(result.Data, out) != nil {
		return fmt.Errorf("bilibili: %s invalid data", path)
	}
	return nil
}
