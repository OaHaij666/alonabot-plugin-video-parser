package resolve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/preview"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// MaxPage 限制解析器读入内存的页面字节数。
const MaxPage = 4 << 20

// ReadPageWithHeaders 返回预览和最终页面的来源地址。缺少媒体链接时仍可保留标题和作者。
func (a *Request) ReadPageWithHeaders(ctx context.Context, page *url.URL, headers http.Header) (result preview.Result, ref string, failure error) {
	start := time.Now()
	defer func() {
		reason := video.Reason(failure)
		if errors.Is(failure, preview.ErrNoVideo) {
			reason = "no_video"
		}
		diagnostic.Record(ctx, "metadata", start, reason)
	}()
	resp, err := network.Get(ctx, a.Client, page, headers)
	if err != nil {
		return preview.Result{}, "", err
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	if err := bytelimit.Copy(&buf, resp.Body, MaxPage); err != nil {
		return preview.Result{}, "", err
	}
	if a.Item.Platform == "tiktok" && preview.TikTokServiceNotice(resp.Request.URL, buf.Bytes()) {
		return preview.Result{}, "", video.ErrRegionUnavailable
	}
	r, err := preview.Extract(buf.Bytes(), resp.Request.URL)
	return r, resp.Request.URL.Scheme + "://" + resp.Request.URL.Host + "/", err
}

// Metadata 只使用预览结果填充缺少的标题、作者和时长。
func Metadata(info video.Info, r preview.Result) video.Info {
	if info.Title == "" {
		info.Title = r.Title
	}
	if info.Author == "" {
		info.Author = r.Author
	}
	if info.Duration == 0 {
		info.Duration = r.Duration
	}
	return info
}

// resolve 只向配置的 HTTPS 服务发送令牌，禁止携带凭证跟随重定向。
func (a *Request) resolve(ctx context.Context, item link.Link, opts video.Options) (preview.Result, error) {
	u, err := url.Parse(opts.Endpoint)
	if err != nil || u.Scheme != "https" || network.CheckURL(u) != nil {
		return preview.Result{}, video.ErrBackend
	}
	body, err := json.Marshal(map[string]string{"platform": item.Platform, "url": item.URL.String()})
	if err != nil {
		return preview.Result{}, video.ErrBackend
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return preview.Result{}, video.ErrBackend
	}
	req.Header.Set("Content-Type", "application/json")
	if opts.Token != "" {
		req.Header.Set("Authorization", "Bearer "+opts.Token)
	}
	client := *a.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := network.Do(&client, req)
	if err != nil {
		return preview.Result{}, video.ErrBackend
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return preview.Result{}, video.ErrBackend
	}
	var buf bytes.Buffer
	if err := bytelimit.Copy(&buf, resp.Body, maxResolverBytes); err != nil {
		return preview.Result{}, video.ErrBackend
	}
	var result struct {
		Title    string `json:"title"`
		Author   string `json:"author"`
		MediaURL string `json:"video_url"`
		Seconds  int64  `json:"duration_seconds"`
	}
	if err := json.Unmarshal(buf.Bytes(), &result); err != nil || result.MediaURL == "" || result.Seconds < 0 || result.Seconds > maxResolverSeconds {
		return preview.Result{}, video.ErrBackend
	}
	return preview.Result{Title: result.Title, Author: result.Author, MediaURL: result.MediaURL, Duration: time.Duration(result.Seconds) * time.Second}, nil
}
