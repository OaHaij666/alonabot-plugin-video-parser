// Package parser 为视频链接选择唯一的平台解析器。
//
// [Factory] 在插件实例内复用 [Parser]。各平台自行决定何时调用外部服务、yt-dlp 或原生接口。
package parser

import (
	"context"
	"errors"
	"net/url"

	"slices"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/acfun"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/bilibili"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/douyin"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/heybox"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/instagram"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/kuaishou"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/qzone"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/tiktok"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/twitter"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/weibo"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/xhs"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/youtube"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/zhihu"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// Parser 接收本平台的链接。实例会被并发调用，单次请求的状态应保留在调用内。
type Parser interface {
	// Match 只检查已规范化的网址，不发起网络请求。
	Match(*url.URL) (link.Link, bool)

	// CanResolve 区分可下载的平台和仅识别链接的平台。
	CanResolve() bool

	// Name 返回与链接平台和配置模板一致的标识。
	Name() string

	// MatchesName 接受已去除首尾空白并转为小写的名称。
	MatchesName(string) bool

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

// Factory 按注册顺序保存平台实例，各平台应匹配互不重叠的链接。
type Factory struct{ parsers []Parser }

// NewFactory 每个插件实例只注册一次，各平台同时提供匹配规则和解析行为。
func NewFactory() *Factory {
	return &Factory{parsers: []Parser{
		bilibili.New(),
		acfun.New(),
		douyin.New(),
		kuaishou.New(),
		qzone.New(),
		channels(),
		weibo.New(),
		xhs.New(),
		heybox.New(),
		zhihu.New(),
		tiktok.New(),
		youtube.New(),
		instagram.New(),
		twitter.New(),
	}}
}

// Parsers 返回注册列表的浅拷贝，列表中的解析器仍由同一工厂共享。
func (f *Factory) Parsers() []Parser { return slices.Clone(f.parsers) }

// GetByName 按平台标识或别名查找解析器，忽略大小写与首尾空白。
func (f *Factory) GetByName(name string) (Parser, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, p := range f.parsers {
		if p.MatchesName(name) {
			return p, nil
		}
	}
	return nil, errors.New("unknown video platform")
}

// GetCredentialParser 按名称或别名查找平台，未知平台和未实现凭证接口的平台均返回 nil。
func (f *Factory) GetCredentialParser(name string) CredentialParser {
	platform, err := f.GetByName(name)
	if err != nil {
		return nil
	}
	account, _ := platform.(CredentialParser)
	return account
}

// GetByURL 返回完整网址对应的解析器和规范化链接。仅识别的平台在解析时返回 [video.ErrPlatformPending]。
func (f *Factory) GetByURL(rawURL string) (Parser, link.Link, error) {
	u, ok := link.URL(rawURL)
	if ok {
		for _, p := range f.parsers {
			if item, ok := p.Match(u); ok {
				return p, item, nil
			}
		}
	}
	return nil, link.Link{}, errors.New("unsupported video URL")
}

// Match 将已识别的链接和命中的解析器一起交给后台任务，避免重复分派。
type Match struct {
	Parser Parser
	link.Link
}

// ResolvableURL 只接受具备下载能力的完整链接，供消息实体和分享卡片使用。
func (f *Factory) ResolvableURL(raw string) (Match, bool) {
	p, item, err := f.GetByURL(raw)
	return Match{Parser: p, Link: item}, err == nil && p.CanResolve()
}

// FindResolvable 跳过仅识别的平台，直到找到首个有下载策略的链接。
func (f *Factory) FindResolvable(text string) (Match, bool) {
	return link.Find(text, f.ResolvableURL)
}
