package heybox

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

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
		name     string
		view     string
		video    string
		html     string
		disabled bool
		want     error
		requests int
	}{
		{"api success uses HLS", `{"status":"ok","result":{"link":{"title":"t","linkid":9,"has_video":1}}}`, `{"status":"ok","video_url":"https://videoheybox.max-c.com/list.m3u8?t=1"}`, `<article><video src="https://videoheybox.max-c.com/post.mp4"></video></article>`, false, bytelimit.ErrTooLarge, 4},
		{"api no video stops", `{"status":"ok","result":{"link":{"has_video":0}}}`, ``, `<article><video src="https://videoheybox.max-c.com/post.mp4"></video></article>`, false, video.ErrUnavailable, 1},
		{"api captcha stops", `{"status":"show_captcha"}`, ``, `<article><video src="https://videoheybox.max-c.com/post.mp4"></video></article>`, false, video.ErrUnavailable, 1},
		{"api failed retries then falls back", `{"status":"failed"}`, ``, `<article><video src="https://videoheybox.max-c.com/post.mp4"></video></article>`, false, bytelimit.ErrTooLarge, 4},
		{"page fallback renders shell", `{"status":"failed"}`, ``, `<div id="app"></div>`, false, video.ErrHelper, 3},
		{"page fallback stays quiet when disabled", `{"status":"failed"}`, ``, `<div id="app"></div>`, true, video.ErrUnavailable, 3},
		{"page fallback direct video", `{"status":"failed"}`, ``, `<article><video src="https://videoheybox.max-c.com/post.mp4"></video></article>`, false, bytelimit.ErrTooLarge, 4},
		{"page fallback text post", `{"status":"failed"}`, ``, `<article>图文</article>`, false, video.ErrUnavailable, 3},
	} {
		calls := 0
		client := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			body := tc.html
			switch req.URL.Hostname() {
			case "api.xiaoheihe.cn":
				if strings.HasSuffix(req.URL.Path, "/web/view") {
					body = tc.view
				} else {
					body = tc.video
				}
			case "videoheybox.max-c.com":
				if strings.HasSuffix(req.URL.Path, ".m3u8") {
					body = "#EXTM3U\n#EXTINF:1,\nseg.ts\n#EXT-X-ENDLIST\n"
				}
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: req}, nil
		})}
		_, err := resolvePost(&resolve.Request{Ctx: t.Context(), Client: client, Item: item, Dir: t.TempDir(), Opts: video.Options{Limits: video.Limits{Bytes: 1, Duration: time.Minute}, BrowserPath: "invalid-relative-path", DisableBrowser: tc.disabled}})
		if !errors.Is(err, tc.want) || calls != tc.requests {
			t.Errorf("%s: %v, requests=%d", tc.name, err, calls)
		}
	}
}

func TestGuestQuery(t *testing.T) {
	// 期望值由公开项目的同款算法在同一输入下生成。
	got := guestQuery("/bbs/app/link/web/view", "abc", "0123456789abcdef", "0aB9", 1700000000)
	if got.Get("hkey") != "3D26BB0F" || got.Get("version") != "1.3.396" || got.Get("link_id") != "abc" {
		t.Fatalf("guest query = %v", got)
	}
}
