package bilibili

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// Parser 按 B 站的平台规则选择媒体来源。
type Parser struct{ link.Rule }

// New 创建共享的 B 站解析器，单次下载状态由请求持有。
func New() *Parser {
	return &Parser{link.Rule{
		ID:        "bilibili",
		Aliases:   []string{"b站", "b 站", "哔哩哔哩"},
		Hosts:     []string{"bilibili.com", shortHost},
		Path:      regexp.MustCompile(`/video/|^/[^/]+/?$`),
		Valid:     valid,
		Video:     func(host, path string) bool { return host != shortHost },
		Short:     func(u *url.URL) bool { return u.Host == shortHost },
		QueryKey:  partKey,
		Normalize: normalize,
		WorkKey:   workKey,
	}}
}

var biliVideo = regexp.MustCompile(`(?i)^/video/(BV[0-9A-Za-z]{10}|av[0-9]+)/?$`)

// partNumber 不将非法、溢出或重复的显式分集参数默认为第一集。
func partNumber(u *url.URL) (int, bool) {
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return 0, false
	}
	if !q.Has(partKey) {
		return 1, true
	}
	raw := q.Get(partKey)
	if len(q[partKey]) != 1 || raw == "" || strings.Trim(raw, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(raw)
	return n, err == nil && n > 0
}

func valid(host string, u *url.URL) bool {
	if _, ok := partNumber(u); !ok {
		return false
	}
	if host == shortHost {
		return link.ShortCode(u.Path)
	}
	return biliVideo.MatchString(u.Path)
}

// workKey 对明确的稿件编号统一移动端、桌面端、路径斜杠和默认分 P；短链不猜测目标。
func workKey(u *url.URL) string {
	if u.Host == shortHost {
		return ""
	}
	id := biliVideo.FindStringSubmatch(u.Path)
	if id == nil {
		return ""
	}
	part, _ := partNumber(u)
	return strings.ToLower(id[1][:2]) + id[1][2:] + ":" + strconv.Itoa(part)
}

func normalize(original, page *url.URL) error {
	if page.Host == shortHost || !biliVideo.MatchString(page.Path) {
		return errors.New("bilibili: missing video page")
	}
	part, ok := partNumber(page)
	if original.Host == shortHost && original.Query().Has(partKey) {
		part, ok = partNumber(original)
	}
	if !ok {
		return errors.New("bilibili: invalid video part")
	}
	page.Host = pageHost
	page.RawQuery = url.Values{partKey: {strconv.Itoa(part)}}.Encode()
	return nil
}

// Parse 先尝试配置的外部服务，再执行平台下载流程。
func (p *Parser) Parse(ctx context.Context, item link.Link, dir string, opts video.Options) (video.File, error) {
	file, err := resolve.Run(ctx, p.Name(), item, dir, opts, p.resolve)
	if err == nil && item.URL.Query().Has(partKey) {
		part, _ := partNumber(item.URL)
		file.Info.Title = partTitle(strconv.Itoa(part), file.Info.Title)
	}
	return file, err
}

// resolve 展开短链后按分 P 提取，必要时尝试游客接口。
func (p *Parser) resolve(a *resolve.Request) (video.File, error) {
	page, err := a.ExtractorURL()
	if err != nil {
		return video.File{Info: a.Info}, err
	}
	file, err := a.ExtractPage(resolve.Extractor{Names: "BiliBili", Fallback: Download}, page.String())

	if err == nil && a.Item.IsShort() && !a.Item.URL.Query().Has(partKey) && page.Query().Get(partKey) != "1" {
		file.Info.Title = partTitle(page.Query().Get(partKey), file.Info.Title)
	}
	// 通用页面可能只给出第一集的地址。其他分 P 解析失败时直接返回，避免发错视频。
	if resolve.Terminal(err) || page.Query().Get(partKey) != "1" {
		return file, err
	}
	a.Info, a.ExtractorErr = file.Info, err
	return a.Page(nil)
}

// partTitle 只展示已经选定的分集编号，不回显分享链接。
func partTitle(part, title string) string { return strings.TrimSpace("P" + part + " " + title) }
