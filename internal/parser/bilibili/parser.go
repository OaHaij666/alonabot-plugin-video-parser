package bilibili

import (
	"context"
	"net/url"
	"regexp"
	"strconv"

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
	}}
}

var biliVideo = regexp.MustCompile(`(?i)^/video/(BV[0-9A-Za-z]{10}|av[0-9]+)/?$`)

func valid(host string, u *url.URL) bool {
	if host == shortHost {
		return link.ShortCode(u.Path)
	}
	return biliVideo.MatchString(u.Path)
}

func normalize(original, page *url.URL) error {
	q := page.Query()
	page.Host = pageHost
	part, err := strconv.Atoi(q.Get(partKey))

	// 短链跳转可能丢失分 P，优先保留用户在短链上指定的后续分集。
	if original.Host == shortHost {
		if requested, e := strconv.Atoi(original.Query().Get(partKey)); e == nil && requested > 1 {
			part, err = requested, nil
		}
	}
	if err != nil || part < 1 {
		part = 1
	}
	page.RawQuery = url.Values{partKey: {strconv.Itoa(part)}}.Encode()
	return nil
}

// Parse 先尝试配置的外部服务，再执行平台下载流程。
func (p *Parser) Parse(ctx context.Context, item link.Link, dir string, opts video.Options) (video.File, error) {
	return resolve.Run(ctx, p.Name(), item, dir, opts, p.resolve)
}

// resolve 展开短链后按分 P 提取，必要时尝试游客接口。
func (p *Parser) resolve(a *resolve.Request) (video.File, error) {
	page, err := a.ExtractorURL()
	if err != nil {
		return video.File{Info: a.Info}, err
	}
	file, err := a.ExtractPage(resolve.Extractor{Names: "BiliBili", Fallback: Download}, page.String())

	// 通用页面可能只给出第一集的地址。其他分 P 解析失败时直接返回，避免发错视频。
	if resolve.Terminal(err) || page.Query().Get(partKey) != "1" {
		return file, err
	}
	a.Info, a.ExtractorErr = file.Info, err
	return a.Page(nil)
}
