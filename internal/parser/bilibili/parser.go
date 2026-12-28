package bilibili

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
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
		Path:      regexp.MustCompile(`/video/|^/opus/|^/[^/]+/?$`),
		Valid:     valid,
		Video:     func(_ string, path string) bool { return biliVideo.MatchString(path) },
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
	if dynamicID(host, u.Path) != "" {
		return !u.Query().Has(partKey)
	}
	return biliVideo.MatchString(u.Path)
}

// workKey 对明确的稿件编号统一移动端、桌面端、路径斜杠和默认分 P；短链不猜测目标。
func workKey(u *url.URL) string {
	if u.Host == shortHost {
		return ""
	}
	if id := dynamicID(u.Host, u.Path); id != "" {
		return "dynamic:" + id
	}
	id := biliVideo.FindStringSubmatch(u.Path)
	if id == nil {
		return ""
	}
	part, _ := partNumber(u)
	return strings.ToLower(id[1][:2]) + id[1][2:] + ":" + strconv.Itoa(part)
}

func normalize(original, page *url.URL) error {
	if id := dynamicID(page.Host, page.Path); id != "" {
		if original.Query().Has(partKey) {
			return errors.New("bilibili: dynamic link cannot select a part")
		}
		page.Host, page.Path, page.RawPath, page.RawQuery, page.ForceQuery = dynamicHost, "/"+id, "", "", false
		return nil
	}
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

// Parse 以游客身份解析，动态和短链先定位视频，再尝试下载。
func (p *Parser) Parse(ctx context.Context, item link.Link, dir string, opts video.Options) (video.File, error) {
	return p.ParseWithSession(ctx, item, dir, opts, "", nil)
}

// ParseWithSession 只允许管理员私聊传入非空凭证。claim 在短链或动态确认稿件后、下载前调用；
// 返回 false 会静默跳过已在处理或冷却中的原稿件。外部服务和游客策略不接收凭证。
func (p *Parser) ParseWithSession(ctx context.Context, item link.Link, dir string, opts video.Options, raw string, claim func(link.Link) bool) (video.File, error) {
	session, _ := sessionValue(raw) // 配置保存时已校验；异常值按游客处理。
	// 先确认图文混排分享是否确实指向稿件，再决定是否允许外部服务接手。
	local := opts
	if item.URL != nil && (item.IsShort() || dynamicID(item.URL.Host, item.URL.Path) != "") {
		local.Endpoint = ""
	}
	file, err := resolve.Run(ctx, p.Name(), item, dir, local, func(a *resolve.Request) (video.File, error) {
		return p.resolve(a, session, opts, claim)
	})
	if err == nil && item.URL.Query().Has(partKey) {
		part, _ := partNumber(item.URL)
		file.Info.Title = partTitle(strconv.Itoa(part), file.Info.Title)
	}
	return file, err
}

// resolve 展开短链，动态只从详情取回原稿件，不向原视频下载链路传递动态凭证。
func (p *Parser) resolve(a *resolve.Request, session string, opts video.Options, claim func(link.Link) bool) (video.File, error) {
	page, err := a.ExtractorURL()
	if err != nil {
		return video.File{Info: a.Info}, err
	}
	if id := dynamicID(page.Host, page.Path); id != "" {
		bvid, err := lookupDynamic(a.Ctx, a.Client, id, session)
		if err != nil {
			return video.File{Info: a.Info}, err
		}
		target := &url.URL{Scheme: "https", Host: pageHost, Path: "/video/" + bvid}
		item, _ := p.Match(target) // bvid 已按视频编号语法校验。
		if claim != nil && !claim(item) {
			return video.File{Info: a.Info}, video.ErrUnavailable
		}
		a.Item, a.Opts = item, opts
		target, _ = item.Page(target)
		return a.Resolve(func(a *resolve.Request) (video.File, error) { return resolveVideo(a, target, "") })
	}
	if a.Item.IsShort() {
		inferPart := !a.Item.URL.Query().Has(partKey) && page.Query().Get(partKey) != "1"
		item, _ := p.Match(page) // 展开后的地址已经过平台匹配和规范化。
		if claim != nil && !claim(item) {
			return video.File{Info: a.Info}, video.ErrUnavailable
		}
		a.Item, a.Opts = item, opts
		file, err := a.Resolve(func(a *resolve.Request) (video.File, error) { return resolveVideo(a, page, session) })
		if err == nil && inferPart {
			file.Info.Title = partTitle(page.Query().Get(partKey), file.Info.Title)
		}
		return file, err
	}
	return resolveVideo(a, page, session)
}

// resolveVideo 按分 P 提取；登录态原生查询失败后保留游客路径。
func resolveVideo(a *resolve.Request, page *url.URL, session string) (video.File, error) {
	var file video.File
	var err error
	if session != "" {
		start := time.Now()
		ctx := diagnostic.Strategy(a.Ctx, "bilibili_session")
		file, err = download(ctx, a.Client, video.File{Info: a.Info}, page.String(), a.Dir, a.Opts.Limits, session)
		diagnostic.Record(ctx, "parse", start, video.Reason(err))
		if a.Ctx.Err() != nil {
			return file, a.Ctx.Err()
		}
	}
	if session == "" || err != nil && !resolve.Terminal(err) {
		file, err = a.ExtractPage(resolve.Extractor{Names: "BiliBili", Fallback: Download}, page.String())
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
