// Package douyin 定义抖音的链接匹配和视频解析策略。
package douyin

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/preview"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
	"golang.org/x/net/publicsuffix"
)

// Parser 按抖音的平台规则选择媒体来源。
type Parser struct{ link.Rule }

// New 创建共享的抖音解析器，单次下载状态由请求持有。
func New() *Parser {
	return &Parser{link.Rule{
		ID:        "douyin",
		Hosts:     []string{"douyin.com", "iesdouyin.com"},
		Path:      regexp.MustCompile(`/video/|^/$|^/[^/]+/?$`),
		Valid:     valid,
		Video:     func(host, path string) bool { return douyinVideo.MatchString(path) },
		Short:     func(u *url.URL) bool { return u.Host == shortHost },
		QueryKey:  modalKey,
		Normalize: normalize,
	}}
}

var douyinVideo = regexp.MustCompile(`^/(share/)?video/[0-9]+/?$`)

func valid(host string, u *url.URL) bool {
	return (host == shortHost && link.ShortCode(u.Path)) || douyinVideo.MatchString(u.Path) || (u.Path == "/" && u.Query().Get(modalKey) != "")
}

func normalize(_, page *url.URL) error {
	id, err := videoID(page)
	if err != nil {
		return err
	}
	page.Host, page.Path, page.RawPath, page.RawQuery = pageHost, "/video/"+id, "", ""
	return nil
}

// Parse 先尝试配置的外部服务，再执行平台下载流程。
func (p *Parser) Parse(ctx context.Context, item link.Link, dir string, opts video.Options) (video.File, error) {
	return resolve.Run(ctx, p.Name(), item, dir, opts, p.resolve)
}

const (
	shortHost = "v.douyin.com"
	pageHost  = "www.douyin.com"
	shareHost = "www.iesdouyin.com"
	modalKey  = "modal_id"

	shareTimeout  = 12 * time.Second
	shareAttempts = 2
	maxIDDigits   = 20
)

const douyinMobileAgent = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"

func douyinPreview(a *resolve.Request) (preview.Result, error) {
	ctx, cancel := context.WithTimeout(a.Ctx, shareTimeout)
	defer cancel()

	// 1. 将匿名访客 Cookie 限定在本次请求内，跳转仅允许抖音分享域名。
	visitor := *a.Client
	visitor.Jar, _ = cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	visitor.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		switch req.URL.Host {
		case shortHost, pageHost, shareHost, "iesdouyin.com", "m.douyin.com":
			if req.URL.Scheme == "https" {
				return a.Client.CheckRedirect(req, via)
			}
		}
		return http.ErrUseLastResponse
	}

	// 2. 从短链落地页或原始链接取得视频编号。
	headers := http.Header{"User-Agent": {douyinMobileAgent}}
	u := a.Item.URL
	if u.Hostname() == shortHost {
		resp, err := network.Get(ctx, &visitor, u, headers)
		if err != nil {
			return preview.Result{}, err
		}
		u = resp.Request.URL
		resp.Body.Close()
	}
	id, err := videoID(u)
	if err != nil {
		return preview.Result{}, err
	}

	// 3. 读取移动分享页。首次返回访客 Cookie 时可带上它再次请求。
	page := &url.URL{Scheme: "https", Host: shareHost, Path: "/share/video/" + id + "/"}
	var result preview.Result
	for range shareAttempts {
		resp, err := network.Get(ctx, &visitor, page, headers)
		if err != nil {
			return result, err
		}
		var body bytes.Buffer
		err = bytelimit.Copy(&body, resp.Body, resolve.MaxPage)
		resp.Body.Close()
		if err != nil {
			return result, err
		}
		item, err := preview.DouyinVideo(body.Bytes(), id)
		if err == nil {
			return item, nil
		}
		if item.Title != "" || item.Author != "" {
			result = item
		}
		if len(visitor.Jar.Cookies(page)) == 0 {
			break
		}
	}
	return result, preview.ErrNoVideo
}

// resolve 优先读取移动分享页，再尝试 yt-dlp 和公开页面。
func (p *Parser) resolve(a *resolve.Request) (video.File, error) {
	mobile := *a
	mobile.Ctx = diagnostic.Strategy(a.Ctx, "mobile_share")
	start := time.Now()
	r, err := douyinPreview(&mobile)
	diagnostic.Record(mobile.Ctx, "metadata", start, video.Reason(err))
	a.Info = resolve.Metadata(a.Info, r)
	if err == nil {
		headers := http.Header{"Referer": {"https://" + shareHost + "/"}, "User-Agent": {douyinMobileAgent}}
		file, err := video.DownloadMP4(mobile.Ctx, a.Client, a.Info, r.MediaURL, headers, a.Dir, a.Opts.Limits)
		if resolve.Terminal(err) || errors.Is(err, video.ErrHelper) {
			return file, err
		}
	}
	return a.ExtractThenPage(resolve.Extractor{Names: "Douyin"})
}

func videoID(u *url.URL) (string, error) {
	id := strings.TrimPrefix(strings.TrimPrefix(strings.Trim(u.Path, "/"), "share/"), "video/")
	if id == "" {
		id = u.Query().Get(modalKey)
	}
	if id == "" || len(id) > maxIDDigits || strings.Trim(id, "0123456789") != "" {
		return "", video.ErrUnavailable
	}
	return id, nil
}
