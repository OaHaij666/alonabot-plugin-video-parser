// Package link 提取消息中的候选网址和视频编号，按平台提供的 [Rule] 匹配链接。
package link

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Link 由 [Rule.Match] 创建。匹配结果只读，回显与失败提示沿用命中时的平台规则。
type Link struct {
	Platform string
	URL      *url.URL
	rule     *Rule
}

// Rule 由平台在注册时定义。匹配后由多个请求共享，注册后保持只读。
type Rule struct {
	ID         string
	Aliases    []string // 按小写形式登记的命令别名。
	Hosts      []string
	Path       *regexp.Regexp
	Valid      func(host string, u *url.URL) bool  // 路径正则之外的附加条件。
	Video      func(host, path string) bool        // 缺省时按图文混排处理，解析失败不打扰会话。
	QueryKey   string                              // 回显时可保留的查询参数。
	ShareQuery func(*url.URL) url.Values           // 从分享路径重建公开参数。
	Short      func(*url.URL) bool                 // 交给提取器前需要展开的短链。
	WorkKey    func(*url.URL) string               // 平台可从原始地址提取稳定作品标识，空串沿用通用规则。
	Normalize  func(original, page *url.URL) error // 只改写跳转后的地址副本。
}

// Name 返回平台在配置模板和工厂中的唯一标识。
func (r *Rule) Name() string { return r.ID }

// MatchesName 接受小写平台标识和命令别名。
func (r *Rule) MatchesName(name string) bool { return name == r.ID || slices.Contains(r.Aliases, name) }

// CanResolve 默认允许下载，仅识别的平台覆盖此方法。
func (*Rule) CanResolve() bool { return true }

// Match 检查来自 [URL] 的地址，匹配时保留平台规则供后续解析使用。
func (r *Rule) Match(u *url.URL) (Link, bool) {
	if !hostIn(u.Host, r.Hosts) || !r.Path.MatchString(u.Path) || r.Valid != nil && !r.Valid(u.Host, u) {
		return Link{}, false
	}
	return Link{Platform: r.ID, URL: u, rule: r}, true
}

// DefiniteVideo 判断链接是否明确指向视频，决定自动解析失败时是否提示。
func (l Link) DefiniteVideo() bool {
	return l.URL != nil && l.rule.Video != nil && l.rule.Video(l.URL.Hostname(), l.URL.Path)
}

// IsShort 判断提取前是否需要先访问分享链接。
func (l Link) IsShort() bool { return l.rule.Short != nil && l.rule.Short(l.URL) }

// Page 校验短链跳转后的地址是否仍属原平台，再对副本应用提取规则。
func (l Link) Page(target *url.URL) (*url.URL, error) {
	page := *target
	if l.IsShort() {
		u, ok := URL(target.String())
		if !ok {
			return nil, errors.New("invalid redirect URL")
		}
		if _, ok := l.rule.Match(u); !ok {
			return nil, errors.New("redirect left the video platform")
		}
		page = *u
	}
	if l.rule.Normalize != nil {
		if err := l.rule.Normalize(l.URL, &page); err != nil {
			return nil, err
		}
	}
	return &page, nil
}

const (
	maxURLs        = 32
	maxIDs         = 16
	maxURLBytes    = 4096
	bilibiliPrefix = "https://www.bilibili.com/video/"
	acfunPrefix    = "https://www.acfun.cn/v/"
)

var (
	urlPattern = regexp.MustCompile(`(?i)https?://[^\s<>"'\x{3000}，。！？；、（）【】]+`)
	idPattern  = regexp.MustCompile(`(?i)\b(BV[0-9A-Za-z]{10}|av[0-9]+|ac[0-9]+)\b(?:[?&]p=[0-9]+)?`)
)

// Find 按正文中网址、独立视频编号的顺序，返回 match 接受的第一个链接。
func Find[T any](text string, match func(string) (T, bool)) (T, bool) {
	for _, raw := range urlPattern.FindAllString(text, maxURLs) {
		raw = strings.TrimRight(raw, ").,;!?]}")
		if l, ok := match(raw); ok {
			return l, true
		}
	}
	for _, id := range idPattern.FindAllString(urlPattern.ReplaceAllString(text, " "), maxIDs) {
		prefix := bilibiliPrefix
		if strings.EqualFold(id[:2], "ac") {
			prefix = acfunPrefix
		}
		id = strings.ToUpper(id[:2]) + id[2:]
		if strings.HasPrefix(id, "AC") || strings.HasPrefix(id, "AV") {
			id = strings.ToLower(id[:2]) + id[2:]
		}
		if l, ok := match(prefix + id); ok {
			return l, true
		}
	}
	var zero T
	return zero, false
}

// URL 只接受无用户信息和显式端口的 HTTP(S) 链接，统一为 HTTPS 并移除片段。
func URL(raw string) (*url.URL, bool) {
	if len(raw) > maxURLBytes {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" || (u.Scheme != "https" && u.Scheme != "http") || u.Port() != "" {
		return nil, false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	u.Host, u.Scheme, u.Fragment = host, "https", ""
	return u, true
}

func hostIn(host string, domains []string) bool {
	for _, domain := range domains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

var shortCode = regexp.MustCompile(`^/[a-zA-Z0-9_-]+/?$`)

// ShortCode 只接受单段分享码路径，允许末尾斜杠。
func ShortCode(path string) bool { return shortCode.MatchString(path) }

// SafeURL 只保留平台声明的公开参数，避免回显分享令牌。
func (l Link) SafeURL() string {
	u := *l.URL
	q := make(url.Values)
	if l.rule.ShareQuery != nil {
		q = l.rule.ShareQuery(&u)
	}
	if key := l.rule.QueryKey; key != "" {
		if v := u.Query().Get(key); v != "" && len(v) <= 64 && shortCode.MatchString("/"+strings.ReplaceAll(v, ":", "_")) {
			q.Set(key, v)
		}
	}
	u.RawQuery, u.ForceQuery = q.Encode(), false
	return u.String()
}

// Key 忽略已知跟踪参数，保留分 P 等会改变视频内容的参数。
func (l Link) Key() string {
	if l.rule != nil && l.rule.WorkKey != nil {
		if key := l.rule.WorkKey(l.URL); key != "" {
			return l.Platform + ":" + key
		}
	}
	u := *l.URL
	q := u.Query()
	for _, k := range []string{"utm_source", "utm_campaign", "utm_medium", "utm_content", "utm_term", "spm_id_from", "share_source", "share_medium", "si", "fbclid", "is_copy_url"} {
		q.Del(k)
	}
	u.RawQuery = q.Encode()
	return fmt.Sprintf("%s:%s", l.Platform, u.String())
}
