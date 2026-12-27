package parser

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// extractorURL 展开短链并核对最终平台，返回独立的网址副本供提取器使用。
func (a *access) extractorURL(ctx context.Context, item link.Link) (*url.URL, error) {
	if item.URL == nil || safehttp.CheckURL(item.URL) != nil {
		return nil, video.ErrUnavailable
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
			return nil, video.ErrUnavailable
		}
		_ = resp.Body.Close()
		resolved, ok := link.Parse(resp.Request.URL.String())
		if !ok || resolved.Platform != item.Platform {
			return nil, video.ErrUnavailable
		}
		page = *resolved.URL
	}
	q := page.Query()
	switch item.Platform {
	case "bilibili":
		page.Host = "www.bilibili.com"
		part, err := strconv.Atoi(q.Get("p"))

		// 短链跳转可能丢失分 P，优先保留用户在短链上指定的后续分集。
		if host == "b23.tv" {
			if requested, e := strconv.Atoi(item.URL.Query().Get("p")); e == nil && requested > 1 {
				part, err = requested, nil
			}
		}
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
			return nil, video.ErrUnavailable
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
	return &page, nil
}
