// Package parser 为视频链接选择唯一的平台解析器。
//
// [Factory] 在插件实例内复用 [Parser]。各平台自行决定何时调用外部服务、yt-dlp 或原生接口。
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

// Parser 接收本平台的链接。实例会被并发调用，单次请求的状态应保留在调用内。
type Parser interface {
	// Name 返回与链接平台和配置模板一致的标识。
	Name() string

	// Parse 将视频写入调用方负责清理的独立目录。失败时仍可能返回部分元数据。
	Parse(ctx context.Context, item link.Link, dir string, opts video.Options) (video.File, error)
}

// CredentialParser 由支持凭证配置的平台实现。状态文案可以回发给管理员，须隐去原始凭证。
type CredentialParser interface {
	Parser

	// DisplayName 返回命令回复中使用的平台名称。
	DisplayName() string

	// ValidateCredential 检查配置中的凭证，空字符串表示清除。
	ValidateCredential(string) error

	// CredentialStatus 返回可直接展示的凭证状态。
	CredentialStatus(string) string

	// LoginHint 说明当前平台的登录方式或限制。
	LoginHint() string
}

// Factory 按注册顺序保存平台实例，顺序仅影响枚举。
type Factory struct{ parsers []Parser }

// NewFactory 为每个平台创建一个解析器，仅识别链接的平台也会注册。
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

// Parsers 返回注册列表的浅拷贝，列表中的解析器仍由同一工厂共享。
func (f *Factory) Parsers() []Parser { return slices.Clone(f.parsers) }

// GetByName 按平台标识或 B 站别名查找解析器，忽略大小写与首尾空白。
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

// GetByURL 返回完整网址对应的解析器和规范化链接。仅识别的平台在解析时返回 [video.ErrPlatformPending]。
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

// Name 返回该解析器注册时的平台标识。
func (p *platformParser) Name() string { return p.name }

// Parse 为当前链接单独创建网络客户端，解析结束后关闭空闲连接。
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
