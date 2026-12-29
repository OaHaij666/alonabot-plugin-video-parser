package parser

import (
	"bytes"

	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

func TestFetchRejectsRecognitionOnlyPlatforms(t *testing.T) {
	for _, raw := range []string{"https://weixin.qq.com/sph/example", "https://channels.weixin.qq.com/finder-preview/pages/sph?id=example"} {
		item, ok := match(raw)
		if !ok {
			t.Fatalf("link recognition failed for %s", raw)
		}
		parser, err := NewFactory().GetByName(item.Platform)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.Parse(t.Context(), item, t.TempDir(), video.Options{
			Network: network.Options{Proxy: "invalid proxy URL"}, Endpoint: "https://resolver.example.org/video",
		})
		if !errors.Is(err, video.ErrPlatformPending) || file != (video.File{}) {
			t.Fatalf("%s: got %+v, %v", item.Platform, file, err)
		}
	}
}

func TestFetchFromAuthorizedResolver(t *testing.T) {
	for _, helper := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(helper); err != nil {
			t.Skipf("%s not installed", helper)
		}
	}
	dir := t.TempDir()
	original := filepath.Join(dir, "fixture.mp4")
	if err := video.RunHelper(t.Context(), dir, "ffmpeg", nil, "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=red:s=32x32:r=24:d=1", "-c:v", "libx264", original); err != nil {
		t.Fatal(err)
	}
	media, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		"https://www.douyin.com/video/123456",
		"https://www.xiaohongshu.com/explore/abc123",
	} {
		item, ok := match(raw)
		if !ok {
			t.Fatalf("invalid test link %s", raw)
		}
		t.Run(item.Platform, func(t *testing.T) {
			for _, oversized := range []bool{false, true} {
				calls := 0
				a := resolve.Request{Client: &http.Client{Transport: resolverTransport(func(req *http.Request) (*http.Response, error) {
					calls++
					switch req.URL.Host {
					case "resolver.example.org":
						if req.Method != http.MethodPost || req.Header.Get("Authorization") != "Bearer test-secret" {
							t.Fatal("resolver credentials or method missing")
						}
						return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"title":"Resolver fixture","video_url":"https://cdn.example.org/clip.mp4"}`))}, nil
					case "cdn.example.org":
						if req.Method != http.MethodGet || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
							t.Fatal("unexpected request or credentials sent to media origin")
						}
						return &http.Response{StatusCode: http.StatusOK, ContentLength: -1, Body: io.NopCloser(bytes.NewReader(media))}, nil
					default:
						return nil, errors.New("unexpected request destination")
					}
				})}}
				limit := int64(len(media))
				if oversized {
					limit--
				}
				a.Ctx, a.Item, a.Info, a.Dir = t.Context(), item, video.Info{URL: item.SafeURL()}, t.TempDir()
				a.Opts = video.Options{
					Endpoint: "https://resolver.example.org/video",
					Token:    "test-secret",
					Limits:   video.Limits{Bytes: limit, Duration: 2 * time.Second},
				}
				file, err := a.Resolve(func(*resolve.Request) (video.File, error) { t.Fatal("unexpected fallback"); return video.File{}, nil })
				if calls != 2 || file.Info.Title != "Resolver fixture" {
					t.Fatalf("resolver flow made %d requests, returned %+v", calls, file)
				}
				if oversized {
					if !errors.Is(err, bytelimit.ErrTooLarge) || file.Path != "" {
						t.Fatalf("oversized media returned %+v, %v", file, err)
					}
					continue
				}
				if err != nil || file.Info.Duration != time.Second {
					t.Fatalf("media returned %+v, %v", file, err)
				}
				actual, err := os.ReadFile(file.Path)
				if err != nil || !bytes.Equal(actual, media) {
					t.Fatalf("download did not match the fixture, error %v", err)
				}
			}
		})
	}
}

type resolverTransport func(*http.Request) (*http.Response, error)

func (fn resolverTransport) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestExtractorBilibiliPage(t *testing.T) {
	l, ok := match("https://www.bilibili.com/video/BV1GJ411x7h7?p=2&spm_id_from=123")
	if !ok {
		t.Fatal("could not recognize test video link")
	}
	a := resolve.Request{Ctx: t.Context(), Item: l}
	got, err := a.ExtractorURL()
	if want := "https://www.bilibili.com/video/BV1GJ411x7h7?p=2"; err != nil || got.String() != want {
		t.Fatalf("extractorURL() = %q, %v; want %q", got, err, want)
	}
}
