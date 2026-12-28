package bilibili

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

func biliLink(t *testing.T, raw string) (*Parser, link.Link) {
	t.Helper()
	u, ok := link.URL(raw)
	if !ok {
		t.Fatal(raw)
	}
	p := New()
	item, ok := p.Match(u)
	if !ok {
		t.Fatal(raw)
	}
	return p, item
}

func TestBilibiliRoutes(t *testing.T) {
	p, item := biliLink(t, "https://www.bilibili.com/video/BV1GJ411x7h7?p=2")

	for _, tc := range []struct {
		name  string
		limit int64
		want  error
		calls string
	}{
		{"guest", 10, video.ErrDuration, "resolver"},
		{"guest fallback", 10, bytelimit.ErrTooLarge, "view,64,16"},
		{"redirect", 100, video.ErrHelper, "view,64,cdn,edge,16,cdn,edge"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", t.TempDir()) // 用空目录模拟未安装 yt-dlp，避免发起外部请求。
			client, err := network.NewClient(network.Options{})
			if err != nil {
				t.Fatal(err)
			}
			var calls []string
			client.Transport = transport(func(req *http.Request) (*http.Response, error) {
				if req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" || strings.Contains(req.URL.String(), "fixture") {
					t.Fatal("unexpected credentials")
				}
				var body string
				switch req.URL.Host + req.URL.Path {
				case "resolver.example.org/video":
					calls = append(calls, "resolver")
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"video_url":"https://media.example.org/file","duration_seconds":12}`))}, nil
				case "api.bilibili.com/x/web-interface/view":
					calls = append(calls, "view")
					body = `{"pages":[{"cid":8,"page":2,"duration":1}]}`
				case "api.bilibili.com/x/player/playurl":
					calls = append(calls, req.URL.Query().Get("qn"))
					body = `{"durl":[{"url":"https://cdn.bilivideo.com/file","size":20}]}`
				case "cdn.bilivideo.com/file", "edge.bilivideo.com/file":
					if req.Referer() != "https://www.bilibili.com/" {
						t.Fatal("missing Bilibili referer")
					}
					host := strings.Split(req.URL.Host, ".")[0]
					calls = append(calls, host)
					next := "https://edge.bilivideo.com/file"
					if host == "edge" {
						next = "https://outside.example.org/file"
					}
					return &http.Response{StatusCode: 302, Header: http.Header{"Location": {next}}, Body: http.NoBody}, nil
				default:
					t.Fatalf("unexpected destination %s", req.URL.Host)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":0,"data":` + body + `}`))}, nil
			})
			opts := video.Options{Limits: video.Limits{Bytes: tc.limit, Duration: 10 * time.Second}}
			if tc.name == "guest" {
				opts.Endpoint = "https://resolver.example.org/video"
			}
			a := resolve.Request{Ctx: t.Context(), Item: item, Client: client, Dir: t.TempDir(), Opts: opts}
			_, err = a.Resolve(p.resolve)
			if !errors.Is(err, tc.want) || strings.Join(calls, ",") != tc.calls {
				t.Fatalf("calls %v, error %v", calls, err)
			}
		})
	}
}

func TestBilibiliPageFallback(t *testing.T) {
	const page = "https://www.bilibili.com/video/BV1GJ411x7h7"
	t.Setenv("PATH", t.TempDir()) // 用空目录模拟未安装 yt-dlp，验证原生解析流程。
	for _, tc := range []struct{ name, raw, target, want string }{
		{"explicit part", page + "?p=2", "", "view"},
		{"part from redirect", "https://b23.tv/example", page + "?p=2", "short,landing,view"},
		{"part on short link", "https://b23.tv/example?p=2", page, "short,landing,view"},
		{"first part", page + "?p=1", "", "view,page"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, item := biliLink(t, tc.raw)

			client, err := network.NewClient(network.Options{})
			if err != nil {
				t.Fatal(err)
			}
			var calls []string
			client.Transport = transport(func(req *http.Request) (*http.Response, error) {
				body := ""
				switch req.URL.Host {
				case "b23.tv":
					calls = append(calls, "short")
					return &http.Response{StatusCode: 302, Header: http.Header{"Location": {tc.target}}, Body: http.NoBody}, nil
				case "www.bilibili.com":
					if len(calls) == 1 && calls[0] == "short" {
						calls = append(calls, "landing")
					} else {
						calls = append(calls, "page")
					}
				case "api.bilibili.com":
					if req.URL.Path != "/x/web-interface/view" {
						t.Fatal("unexpected stream request")
					}
					calls = append(calls, "view")
					body = `{"code":0,"data":{"pages":[]}}`
				default:
					t.Fatalf("unexpected request %s", req.URL)
				}
				return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			a := resolve.Request{Ctx: t.Context(), Client: client, Item: item, Dir: t.TempDir(), Opts: video.Options{Limits: video.Limits{Bytes: 100, Duration: time.Minute}}}
			file, err := a.Resolve(p.resolve)
			if !errors.Is(err, video.ErrHelper) || file.Path != "" || strings.Join(calls, ",") != tc.want {
				t.Fatalf("requests %v, file %+v, err %v", calls, file, err)
			}
		})
	}
}

func TestPartIdentity(t *testing.T) {
	const raw = "https://www.bilibili.com/video/BV1et411b73Z"
	p, first := biliLink(t, raw)
	for _, url := range []string{raw + "/?p=1&spm_id_from=test", "https://m.bilibili.com/video/BV1et411b73Z?p=01"} {
		_, same := biliLink(t, url)
		if first.Key() != same.Key() {
			t.Fatal("equivalent parts were not deduplicated")
		}
	}
	_, second := biliLink(t, raw+"?p=2")
	if first.Key() == second.Key() {
		t.Fatal("different parts share a key")
	}
	for _, query := range []string{"?p=0", "?p=-1", "?p=word", "?p=1&p=2", "?p=99999999999999999999999"} {
		u, _ := link.URL(raw + query)
		if _, ok := p.Match(u); ok {
			t.Errorf("invalid part accepted: %s", query)
		}
	}
	_, short := biliLink(t, "https://b23.tv/example?p=1")
	page, err := short.Page(second.URL)
	if err != nil || page.Query().Get("p") != "1" {
		t.Fatal("explicit part lost on redirect")
	}
}

func TestCredentialExpiryIsNotAuthorization(t *testing.T) {
	p := New()
	for raw, want := range map[string]string{"": "未填写", `{"access_token":"fixture","expires_at":1}`: "已过期", `{"access_token":"fixture","expires_at":4102444800}`: "未验证", `{"access_token":"fixture","expires_in":3600}`: "未验证", `{"access_token":"fixture","expires_at":"bad"}`: "不可用"} {
		status := p.CredentialStatus(raw)
		if !strings.Contains(status, want) || strings.Contains(status, "fixture") {
			t.Fatal("incorrect or sensitive credential status")
		}
	}
}
