// Package heybox 从小黑盒公开帖子的页面元数据或正文播放器提取视频。
package heybox

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

const postPrefix = "/app/bbs/link/"

var postID = regexp.MustCompile(`^[a-zA-Z0-9]{1,64}$`)

// Parser 只处理带明确帖子编号的公开链接，图文帖不提示下载失败。
type Parser struct{ link.Rule }

// New 创建小黑盒解析器。链接匹配不检查本机是否安装浏览器。
func New() *Parser {
	return &Parser{link.Rule{
		ID:       "heybox",
		Hosts:    []string{"xiaoheihe.cn", "heybox.hk"},
		Path:     regexp.MustCompile(`^/(app/bbs/link/[a-zA-Z0-9]+|bbs/post_share|v3/bbs/app/api/web/share)/?$`),
		QueryKey: "link_id",
		Valid:    func(_ string, u *url.URL) bool { return postID.MatchString(idOf(u)) },
	}}
}

func idOf(u *url.URL) string {
	if id, ok := strings.CutPrefix(u.Path, postPrefix); ok {
		return strings.TrimSuffix(id, "/")
	}
	ids := u.Query()["link_id"]
	if len(ids) != 1 {
		return ""
	}
	return ids[0]
}

// Parse 只传递规范化的帖子地址，不向外部服务或浏览器转发分享跟踪参数。
func (p *Parser) Parse(ctx context.Context, item link.Link, dir string, opts video.Options) (video.File, error) {
	if item.URL == nil || item.Platform != p.Name() {
		return video.File{}, video.ErrUnavailable
	}
	if _, ok := p.Match(item.URL); !ok {
		return video.File{}, video.ErrUnavailable
	}
	item.URL = &url.URL{Scheme: "https", Host: "www.xiaoheihe.cn", Path: postPrefix + idOf(item.URL)}
	return resolve.Run(ctx, p.Name(), item, dir, opts, resolvePost)
}

// resolvePost 先用游客接口查询公开帖子，接口没有给出视频时再回退公开页面。
func resolvePost(a *resolve.Request) (video.File, error) {
	file := video.File{Info: a.Info}
	client := *a.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	guest := guestClient{ctx: a.Ctx, client: &client, now: time.Now}
	media, title, err := fetchGuestVideo(guest, idOf(a.Item.URL))
	if err == nil {
		if title != "" && a.Info.Title == "" {
			a.Info.Title = title
			file.Info = a.Info
		}
		if mediaURL, err := url.Parse(media); err == nil && strings.HasSuffix(strings.ToLower(mediaURL.Path), ".m3u8") {
			return video.Download(a.Ctx, &client, a.Info, []video.Format{{URL: media, Protocol: "m3u8", Ext: "m3u8"}}, a.Dir, a.Opts.Limits)
		}
		return video.DownloadMP4(a.Ctx, &client, a.Info, media, nil, a.Dir, a.Opts.Limits)
	}
	if errors.Is(err, errNoVideo) || errors.Is(err, errCaptcha) {
		// 接口已确认没有视频或需要用户验证：安静返回，不重试也不做页面推断。
		return file, video.ErrUnavailable
	}
	// 接口不可达时回退公开页面，仅在空壳页尝试一次浏览器渲染。
	resp, err := network.Get(a.Ctx, &client, a.Item.URL, nil)
	if err != nil {
		return file, video.ErrUnavailable
	}
	var buf bytes.Buffer
	err = bytelimit.Copy(&buf, resp.Body, resolve.MaxPage)
	resp.Body.Close()
	if err != nil {
		return file, err
	}
	media, shell := extract(buf.Bytes())
	if shell && !a.Opts.DisableBrowser && a.Ctx.Err() == nil {
		body, err := render(a.Ctx, a.Item.URL.String(), a.Opts.BrowserPath, a.Dir, a.Opts.Network)
		if err != nil {
			return file, err
		}
		media, _ = extract(body)
	}
	if err := a.Ctx.Err(); err != nil {
		return file, err
	}
	if media == "" {
		return file, video.ErrUnavailable
	}
	return video.DownloadMP4(a.Ctx, &client, a.Info, media, nil, a.Dir, a.Opts.Limits)
}

// extract 忽略脚本、评论、推荐和封面。第二个返回值只标记尚未渲染的空页面。
func extract(body []byte) (string, bool) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return "", false
	}
	var shell bool
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "div":
			if attr(n, "id") == "app" && n.FirstChild == nil {
				shell = true
			}
		case "meta":
			if n.Parent.Data == "head" && (attr(n, "property") == "og:video" || attr(n, "property") == "og:video:secure_url") {
				if raw := attr(n, "content"); validMedia(raw) {
					return raw, false
				}
			}
		case "video":
			if !inPost(n) {
				continue
			}
			if raw := attr(n, "src"); validMedia(raw) {
				return raw, false
			}
			for child := range n.ChildNodes() {
				if child.Type == html.ElementNode && child.Data == "source" {
					if raw := attr(child, "src"); validMedia(raw) {
						return raw, false
					}
				}
			}
		}
	}
	return "", shell
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// inPost 要求播放器属于正文，即便评论嵌在文章节点内也不采用。
func inPost(n *html.Node) bool {
	post := false
	for parent := range n.Ancestors() {
		label := strings.ToLower(attr(parent, "id") + " " + attr(parent, "class"))
		if parent.Data == "aside" || strings.Contains(label, "comment") || strings.Contains(label, "reply") || strings.Contains(label, "recommend") || strings.Contains(label, "related") {
			return false
		}
		if parent.Data == "article" || strings.Contains(label, "post-content") || strings.Contains(label, "link-content") || strings.Contains(label, "post-video") {
			post = true
		}
	}
	return post
}

func validMedia(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "videoheybox.max-c.com" && u.User == nil && strings.HasSuffix(strings.ToLower(u.Path), ".mp4")
}
