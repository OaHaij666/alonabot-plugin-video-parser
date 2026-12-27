// Package link recognizes supported video links without making network requests.
package link

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Link pairs a platform identifier with its normalized video or share URL.
type Link struct {
	Platform string
	URL      *url.URL
}

// CanResolve reports whether this platform has video parsing enabled.
func (l Link) CanResolve() bool {
	return l.Platform != "channels" && l.Platform != "heybox"
}

// DefiniteVideo reports whether the URL points at a known video page, as
// opposed to a mixed-media post that may legitimately contain only images.
// Only definite video links justify a failure notice on automatic parse.
func (l Link) DefiniteVideo() bool {
	if l.URL == nil {
		return false
	}
	host, path := l.URL.Hostname(), l.URL.Path
	switch l.Platform {
	case "bilibili":
		return host != "b23.tv"
	case "acfun":
		return true
	case "douyin":
		return douyinVideo.MatchString(path)
	case "kuaishou":
		return strings.Contains(path, "/short-video/") || strings.Contains(path, "/fw/") ||
			strings.Contains(path, "/photo/")
	case "qzone":
		return true
	case "weibo":
		return strings.Contains(path, "/tv/") || strings.Contains(path, "/show") || host == "t.cn"
	case "zhihu":
		return strings.Contains(path, "/zvideo/") || strings.HasPrefix(path, "/video/")
	case "tiktok":
		return strings.Contains(path, "/video/")
	case "youtube":
		return true
	case "instagram":
		return strings.Contains(path, "/reel") || strings.Contains(path, "/tv/")
	default:
		return false
	}
}

type platform struct {
	id    string
	hosts []string
	paths *regexp.Regexp
}

var platforms = []platform{
	{"bilibili", []string{"bilibili.com", "b23.tv"}, rx(`/video/|^/[^/]+/?$`)},
	{"acfun", []string{"acfun.cn"}, rx(`^/(v|video)/ac[0-9]+(_[0-9]+)?/?$`)},
	{"douyin", []string{"douyin.com", "iesdouyin.com"}, rx(`/video/|^/$|^/[^/]+/?$`)},
	{"kuaishou", []string{"kuaishou.com", "chenzhongtech.com", "gifshow.com"}, rx(`^/(short-video|fw/photo|fw/long-video|photo)/[^/]+/?$|^/[^/]+/?$`)},
	{"qzone", []string{"qzone.qq.com"}, rx(`^/(ugc/share|l)(/.*)?$`)},
	{"channels", []string{"weixin.qq.com"}, rx(`^/(sph|finder-preview/pages/sph|finder|cgi-bin|web)(/.*)?$`)},
	{"weibo", []string{"weibo.com", "weibo.cn", "t.cn"}, rx(`/status/|/detail/|/tv/|/show/|^/[0-9]+/[^/]+/?$|^/[^/]+/?$`)},
	{"xhs", []string{"xiaohongshu.com", "xhslink.com", "xhslink.cn"}, rx(`/explore/|/discovery/item/|^/a/|^/m/|^/o/|^/[^/]+/?$`)},
	{"heybox", []string{"xiaoheihe.cn", "heybox.hk"}, rx(`/bbs/|/share/|/app/bbs|^/[^/]+/?$`)},
	{"zhihu", []string{"zhihu.com"}, rx(`^/(p|question|answer|pin|zvideo|video)/[0-9]+`)},
	{"tiktok", []string{"tiktok.com"}, rx(`/video/|^/t/|^/[^/]+/?$`)},
	{"youtube", []string{"youtube.com", "youtu.be"}, rx(`^/(watch|shorts/[^/]+|live/[^/]+|embed/[^/]+|[^/]{11})/?$`)},
	{"instagram", []string{"instagram.com"}, rx(`^/(p|reel|reels|tv|share)/[^/]+`)},
	{"twitter", []string{"x.com", "twitter.com"}, rx(`^/[^/]+/status/[0-9]+|^/i/web/status/[0-9]+`)},
}

var (
	urlPattern = regexp.MustCompile(`(?i)https?://[^\s<>"'\x{3000}，。！？；、（）【】]+`)
	idPattern  = regexp.MustCompile(`(?i)\b(BV[0-9A-Za-z]{10}|av[0-9]+|ac[0-9]+)\b(?:[?&]p=[0-9]+)?`)
)

func rx(pattern string) *regexp.Regexp { return regexp.MustCompile(pattern) }

// IDs lists supported platforms in declaration order, including recognition-only entries.
func IDs() []string {
	ids := make([]string, 0, len(platforms))
	for _, p := range platforms {
		ids = append(ids, p.id)
	}
	return ids
}

// Find examines complete URLs first, then video identifiers in the remaining text.
func Find(text string) (Link, bool) {
	return find(text, func(Link) bool { return true })
}

// FindResolvable skips recognized platforms that only have a placeholder.
func FindResolvable(text string) (Link, bool) {
	return find(text, Link.CanResolve)
}

func find(text string, accept func(Link) bool) (Link, bool) {
	for _, raw := range urlPattern.FindAllString(text, 32) {
		raw = strings.TrimRight(raw, ").,;!?]}")
		if l, ok := Parse(raw); ok && accept(l) {
			return l, true
		}
	}
	for _, id := range idPattern.FindAllString(urlPattern.ReplaceAllString(text, " "), 16) {
		prefix := "https://www.bilibili.com/video/"
		if strings.EqualFold(id[:2], "ac") {
			prefix = "https://www.acfun.cn/v/"
		}
		id = strings.ToUpper(id[:2]) + id[2:]
		if strings.HasPrefix(id, "AC") || strings.HasPrefix(id, "AV") {
			id = strings.ToLower(id[:2]) + id[2:]
		}
		if l, ok := Parse(prefix + id); ok && accept(l) {
			return l, true
		}
	}
	return Link{}, false
}

// Parse matches a complete HTTP(S) URL and returns an HTTPS URL without its fragment.
func Parse(raw string) (Link, bool) {
	if len(raw) > 4096 {
		return Link{}, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" || (u.Scheme != "https" && u.Scheme != "http") || u.Port() != "" {
		return Link{}, false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	for _, p := range platforms {
		if hostIn(host, p.hosts) && p.paths.MatchString(u.Path) && validPath(p.id, host, u) {
			u.Host, u.Scheme, u.Fragment = host, "https", ""
			return Link{Platform: p.id, URL: u}, true
		}
	}
	return Link{}, false
}

func hostIn(host string, domains []string) bool {
	for _, domain := range domains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

var (
	biliVideo    = rx(`(?i)^/video/(BV[0-9A-Za-z]{10}|av[0-9]+)/?$`)
	youtubeID    = rx(`^[A-Za-z0-9_-]{11}$`)
	douyinVideo  = rx(`^/(share/)?video/[0-9]+/?$`)
	shortCode    = rx(`^/[a-zA-Z0-9_-]+/?$`)
	qzoneShareID = rx(`^[0-9A-Fa-f]{32}$`)
)

func validPath(id, host string, u *url.URL) bool {
	switch id {
	case "bilibili":
		if host == "b23.tv" {
			return shortCode.MatchString(u.Path)
		}
		return biliVideo.MatchString(u.Path)
	case "douyin":
		return (host == "v.douyin.com" && shortCode.MatchString(u.Path)) || douyinVideo.MatchString(u.Path) || (u.Path == "/" && u.Query().Get("modal_id") != "")
	case "kuaishou":
		if strings.Count(strings.Trim(u.Path, "/"), "/") == 0 {
			return (host == "v.kuaishou.com" || host == "v.m.chenzhongtech.com" || host == "v.gifshow.com") && shortCode.MatchString(u.Path)
		}
		return true
	case "youtube":
		if host == "youtu.be" {
			return youtubeID.MatchString(strings.Trim(u.Path, "/"))
		}
		if strings.TrimSuffix(u.Path, "/") == "/watch" {
			return youtubeID.MatchString(u.Query().Get("v"))
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		return len(parts) == 2 && youtubeID.MatchString(parts[1])
	case "tiktok":
		return strings.Contains(u.Path, "/video/") || strings.HasPrefix(u.Path, "/t/") || ((host == "vm.tiktok.com" || host == "vt.tiktok.com") && shortCode.MatchString(u.Path))
	case "weibo":
		return host == "t.cn" || strings.Count(strings.Trim(u.Path, "/"), "/") > 0 || (u.Path == "/show" && u.Query().Get("fid") != "")
	case "xhs":
		return host == "xhslink.com" || host == "xhslink.cn" || strings.Contains(u.Path, "/explore/") || strings.Contains(u.Path, "/discovery/item/")
	default:
		return true
	}
}

// SafeURL removes tracking and bearer-like query data before echoing a link in chat.
func (l Link) SafeURL() string {
	u := *l.URL
	q := make(url.Values)
	var keys []string
	switch l.Platform {
	case "bilibili":
		keys = []string{"p"}
	case "douyin":
		keys = []string{"modal_id"}
	case "youtube":
		keys = []string{"v"}
	case "weibo":
		keys = []string{"fid"}
	case "qzone":
		if id := strings.TrimPrefix(u.Path, "/ugc/share/"); qzoneShareID.MatchString(id) {
			q.Set("appid", "311")
			q.Set("ciphertext", id)
		}
	}
	for _, key := range keys {
		if v := u.Query().Get(key); v != "" && len(v) <= 64 && shortCode.MatchString("/"+strings.ReplaceAll(v, ":", "_")) {
			q.Set(key, v)
		}
	}
	u.RawQuery, u.ForceQuery = q.Encode(), false
	return u.String()
}

// Key builds a deduplication key without known tracking parameters. It requires a non-nil URL.
func (l Link) Key() string {
	u := *l.URL
	q := u.Query()
	for _, k := range []string{"utm_source", "utm_campaign", "utm_medium", "utm_content", "utm_term", "spm_id_from", "share_source", "share_medium", "si", "fbclid", "is_copy_url"} {
		q.Del(k)
	}
	u.RawQuery = q.Encode()
	return fmt.Sprintf("%s:%s", l.Platform, u.String())
}
