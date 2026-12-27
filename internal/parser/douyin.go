package parser

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/preview"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
	"golang.org/x/net/publicsuffix"
)

const douyinMobileAgent = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"

func (a *access) douyinPreview(ctx context.Context, item link.Link) (preview.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	// Use only the platform's ordinary, per-request anonymous visitor session.
	visitor := *a.client
	visitor.Jar, _ = cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	visitor.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		switch req.URL.Host {
		case "v.douyin.com", "www.douyin.com", "www.iesdouyin.com", "iesdouyin.com", "m.douyin.com":
			if req.URL.Scheme == "https" {
				return a.client.CheckRedirect(req, via)
			}
		}
		return http.ErrUseLastResponse
	}
	headers := http.Header{"User-Agent": {douyinMobileAgent}}
	u := item.URL
	if u.Hostname() == "v.douyin.com" {
		resp, err := safehttp.Get(ctx, &visitor, u, headers)
		if err != nil {
			return preview.Result{}, err
		}
		u = resp.Request.URL
		resp.Body.Close()
	}
	id := strings.TrimPrefix(strings.TrimPrefix(strings.Trim(u.Path, "/"), "share/"), "video/")
	if id == "" {
		id = u.Query().Get("modal_id")
	}
	if id == "" || len(id) > 20 || strings.Trim(id, "0123456789") != "" {
		return preview.Result{}, video.ErrUnavailable
	}
	page := &url.URL{Scheme: "https", Host: "www.iesdouyin.com", Path: "/share/video/" + id + "/"}
	var result preview.Result
	for range 2 {
		resp, err := safehttp.Get(ctx, &visitor, page, headers)
		if err != nil {
			return result, err
		}
		var body bytes.Buffer
		err = safehttp.Copy(&body, resp.Body, maxPage)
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

func (a *access) douyin() (video.File, error) {
	if file, err, done := a.external(); done {
		return file, err
	}
	r, err := a.douyinPreview(a.ctx, a.item)
	a.info = metadata(a.info, r)
	if err == nil {
		headers := http.Header{"Referer": {"https://www.iesdouyin.com/"}, "User-Agent": {douyinMobileAgent}}
		file, err := video.DownloadMP4(a.ctx, a.client, a.info, r.MediaURL, headers, a.dir, a.opts.Limits)
		if terminal(err) || errors.Is(err, video.ErrHelper) {
			return file, err
		}
	}
	return a.extractThenPage(extractor{names: "Douyin"})
}
