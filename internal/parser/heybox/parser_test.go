package heybox

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

func TestPostLinks(t *testing.T) {
	p := New()
	for raw, want := range map[string]string{
		"https://www.xiaoheihe.cn/app/bbs/link/187550351":                           "187550351",
		"https://www.xiaoheihe.cn/bbs/post_share?link_id=31607282a342":              "31607282a342",
		"https://api.xiaoheihe.cn/v3/bbs/app/api/web/share?link_id=ab12&h_src=test": "ab12",
		"https://www.xiaoheihe.cn/bbs/post_share?link_id=a&link_id=b":               "",
		"https://www.xiaoheihe.cn/bbs/post_share?link_id=..":                        "",
		"https://www.xiaoheihe.cn/app/bbs/link/123/comments":                        "",
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		item, ok := p.Match(u)
		if ok != (want != "") || ok && (idOf(u) != want || item.DefiniteVideo()) {
			t.Errorf("unexpected match: %s", raw)
		}
	}
}

func TestPostMedia(t *testing.T) {
	const src = "https://videoheybox.max-c.com/post.mp4?a=1&b=2"
	const player = `<video src="` + src + `"></video>`
	for page, want := range map[string]string{
		`<head><meta property="og:video" content="https://videoheybox.max-c.com/post.mp4?a=1&amp;b=2"></head>`: src,
		`<article><video><source src="` + src + `"></video></article>`:                                         src,
		`<div class="post-content">` + player + `</div>`:                                                       src,
		`<article><section class="comments">` + player + `</section></article>`:                                "",
		`<aside><article>` + player + `</article></aside>`:                                                     "",
		`<div class="recommend"><article>` + player + `</article></div>`:                                       "",
		`<article><video src="https://videoheybox.max-c.com.example.org/video.mp4"></video></article>`:         "",
		`<article><video poster="` + src + `"></video></article>`:                                              "",
		`<script>var video="` + src + `"</script>`:                                                             "",
	} {
		if got, shell := extract([]byte(page)); got != want || shell {
			t.Errorf("%s: got %q, shell=%v", page, got, shell)
		}
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestResolutionOrder(t *testing.T) {
	page, _ := url.Parse("https://www.xiaoheihe.cn/app/bbs/link/ab12")
	item, _ := New().Match(page)
	for _, tc := range []struct {
		html     string
		disabled bool
		want     error
		requests int
	}{
		{`<article><video src="https://videoheybox.max-c.com/post.mp4"></video></article>`, false, bytelimit.ErrTooLarge, 2},
		{`<div id="app"></div>`, false, video.ErrHelper, 1},
		{`<div id="app"></div>`, true, video.ErrUnavailable, 1},
		{`<article>图文</article>`, false, video.ErrUnavailable, 1},
		{`<div id="app">请完成验证</div>`, false, video.ErrUnavailable, 1},
	} {
		calls := 0
		client := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 2 && req.URL.String() != "https://videoheybox.max-c.com/post.mp4" {
				t.Fatal("unexpected media request")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.html)), ContentLength: int64(len(tc.html)), Request: req}, nil
		})}
		_, err := resolvePost(&resolve.Request{Ctx: t.Context(), Client: client, Item: item, Dir: t.TempDir(), Opts: video.Options{Limits: video.Limits{Bytes: 1}, BrowserPath: "invalid-relative-path", DisableBrowser: tc.disabled}})
		if !errors.Is(err, tc.want) || calls != tc.requests {
			t.Errorf("%s: %v, requests=%d", tc.html, err, calls)
		}
	}
}
