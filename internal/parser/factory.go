// Package parser selects a platform once and runs its download policy.
package parser

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

type Parser interface {
	Name() string
	Parse(ctx context.Context, item link.Link, dir string, opts video.Options) (video.File, error)
}

type Factory struct{ parsers []Parser }

func NewFactory() *Factory {
	return &Factory{parsers: []Parser{
		&bilibiliParser{platformParser{"bilibili", (*access).bilibili}},
		&platformParser{"acfun", standard("AcFunVideo")},
		&platformParser{"douyin", (*access).douyin},
		&platformParser{"kuaishou", (*access).kuaishou},
		&platformParser{"qzone", (*access).publicPage},
		&platformParser{"channels", nil},
		&platformParser{"weibo", standard("Weibo,WeiboVideo")},
		&platformParser{"xhs", standard("XiaoHongShu")},
		&platformParser{"heybox", nil},
		&platformParser{"zhihu", (*access).zhihu},
		&platformParser{"tiktok", (*access).tiktok},
		&platformParser{"youtube", standard("youtube")},
		&platformParser{"instagram", standard("Instagram,InstagramIOS")},
		&platformParser{"twitter", standard("twitter")},
	}}
}

func (f *Factory) Parsers() []Parser { return slices.Clone(f.parsers) }

func (f *Factory) GetByName(name string) (Parser, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	switch name {
	case "b站", "b 站", "哔哩哔哩":
		name = "bilibili"
	}
	for _, p := range f.parsers {
		if p.Name() == name {
			return p, nil
		}
	}
	return nil, errors.New("unknown video platform")
}

func (f *Factory) GetByURL(rawURL string) (Parser, link.Link, error) {
	item, ok := link.Parse(rawURL)
	if !ok {
		return nil, link.Link{}, errors.New("unsupported video URL")
	}
	p, err := f.GetByName(item.Platform)
	return p, item, err
}

type platformParser struct {
	name  string
	parse func(*access) (video.File, error)
}

func (p *platformParser) Name() string { return p.name }
func (p *platformParser) Parse(ctx context.Context, item link.Link, dir string, opts video.Options) (video.File, error) {
	if item.Platform != p.name || item.URL == nil {
		return video.File{}, video.ErrUnavailable
	}
	if p.parse == nil {
		return video.File{}, video.ErrPlatformPending
	}
	info := video.Info{URL: item.SafeURL()}
	client, err := safehttp.ClientThrough(ctx, opts.Proxy, opts.DNSOverHTTPS)
	if err != nil {
		return video.File{Info: info}, video.ErrBackend
	}
	defer client.CloseIdleConnections()
	return p.parse(&access{ctx: ctx, client: client, item: item, dir: dir, opts: opts, info: info})
}
