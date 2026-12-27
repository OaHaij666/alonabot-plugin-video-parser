package parser

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

func TestFactory(t *testing.T) {
	f, other := NewFactory(), NewFactory()
	all := f.Parsers()
	if len(all) != 14 || len(all) != len(link.IDs()) {
		t.Fatalf("registered %d platforms", len(all))
	}
	for i, id := range link.IDs() {
		p, err := f.GetByName(id)
		if err != nil || p != all[i] || p.Name() != id {
			t.Fatalf("lookup %s: %v", id, err)
		}
		if second, _ := other.GetByName(id); second == p {
			t.Fatalf("shared %s across plugins", id)
		}
	}
	all[0] = nil
	p, item, err := f.GetByURL("https://b23.tv/example")
	if err != nil || item.Platform != "bilibili" {
		t.Fatalf("short link: %v", err)
	}
	for _, name := range []string{"B站", "哔哩哔哩", "BiliBili"} {
		if got, err := f.GetByName(name); err != nil || got != p {
			t.Fatalf("lookup %s: %v", name, err)
		}
	}
	if _, err := f.GetByName("unknown"); err == nil {
		t.Fatal("accepted unknown platform")
	}
	if _, _, err := f.GetByURL("https://b23.tv.example.org/example"); err == nil {
		t.Fatal("accepted unrelated host")
	}
	item.Platform = "douyin"
	if _, err := p.Parse(t.Context(), item, t.TempDir(), video.Options{}); !errors.Is(err, video.ErrUnavailable) {
		t.Fatalf("mismatched parser: %v", err)
	}
}

func TestBilibiliRoutes(t *testing.T) {
	p, item, err := NewFactory().GetByURL("https://www.bilibili.com/video/BV1GJ411x7h7?p=2")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		limit int64
		want  error
		calls string
	}{
		{"guest", 10, video.ErrDuration, "resolver"},
		{"guest fallback", 10, safehttp.ErrTooLarge, "view,64,16"},
		{"redirect", 100, video.ErrHelper, "view,64,cdn,edge,16,cdn,edge"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", t.TempDir()) // Force the missing yt-dlp path without external requests.
			client := safehttp.New()
			var calls []string
			client.Transport = resolverTransport(func(req *http.Request) (*http.Response, error) {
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
			a := access{ctx: t.Context(), item: item, client: client, dir: t.TempDir(), opts: opts}
			_, err := p.(*bilibiliParser).parse(&a)
			if !errors.Is(err, tc.want) || strings.Join(calls, ",") != tc.calls {
				t.Fatalf("calls %v, error %v", calls, err)
			}
		})
	}
}

func TestCredentialCapability(t *testing.T) {
	for _, p := range NewFactory().Parsers() {
		managed, ok := p.(interface {
			DisplayName() string
			ValidateCredential(string) error
			CredentialStatus(string) string
			LoginHint() string
		})
		if ok != (p.Name() == "bilibili") {
			t.Fatalf("unexpected credential support for %s", p.Name())
		}
		if !ok {
			continue
		}
		const raw = `{"access_token":"fixture"}`
		if managed.ValidateCredential("") != nil || managed.ValidateCredential(raw) != nil {
			t.Fatal("expected clear and user token to be accepted")
		}
		for _, bad := range []string{`{`, `{"client_secret":"fixture"}`, `{"access_token":"  "}`, `{"access_token":42}`} {
			if err := managed.ValidateCredential(bad); err == nil || strings.Contains(err.Error(), "fixture") {
				t.Fatal("invalid credential accepted or echoed")
			}
		}
		if managed.CredentialStatus("") != "未填写" || managed.CredentialStatus(raw) != "已填写，登录状态未验证" {
			t.Fatal("unexpected credential status")
		}
	}
}

func TestBilibiliPageFallback(t *testing.T) {
	const page = "https://www.bilibili.com/video/BV1GJ411x7h7"
	t.Setenv("PATH", t.TempDir()) // Exercise native fallback without running yt-dlp.
	for _, tc := range []struct{ name, raw, target, want string }{
		{"explicit part", page + "?p=2", "", "view"},
		{"part from redirect", "https://b23.tv/example", page + "?p=2", "short,landing,view"},
		{"part on short link", "https://b23.tv/example?p=2", page, "short,landing,view"},
		{"first part", page + "?p=1", "", "view,page"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, item, err := NewFactory().GetByURL(tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			client := safehttp.New()
			var calls []string
			client.Transport = resolverTransport(func(req *http.Request) (*http.Response, error) {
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
			a := access{ctx: t.Context(), client: client, item: item, dir: t.TempDir(), opts: video.Options{Limits: video.Limits{Bytes: 100, Duration: time.Minute}}}
			file, err := p.(*bilibiliParser).parse(&a)
			if !errors.Is(err, video.ErrHelper) || file.Path != "" || strings.Join(calls, ",") != tc.want {
				t.Fatalf("requests %v, file %+v, err %v", calls, file, err)
			}
		})
	}
}
