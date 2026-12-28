package tiktok

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/exception"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// challengePage 模拟 HTTP 200 但没有作品元数据的验证页，不向站点发送请求。
type challengePage struct{ requests int }

func (p *challengePage) RoundTrip(req *http.Request) (*http.Response, error) {
	p.requests++
	return &http.Response{Request: req, StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`<html><title>Challenge</title></html>`))}, nil
}

func TestExtractorFailureAndChallengePage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture requires /bin/sh")
	}
	// 只模拟工具非零退出，不依赖本机 yt-dlp、凭证或真实站点。
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "yt-dlp"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	p := New()
	for _, raw := range []string{"https://www.tiktok.com/@scout2015/video/6718335390845095173", "https://vm.tiktok.com/ZMS6nWQFF/"} {
		u, ok := link.URL(raw)
		if !ok {
			t.Fatal("invalid fixture URL")
		}
		item, ok := p.Match(u)
		if !ok {
			t.Fatal("unsupported TikTok fixture")
		}
		page := &challengePage{}
		a := resolve.Request{Ctx: t.Context(), Client: &http.Client{Transport: page}, Item: item, Dir: dir,
			Opts: video.Options{Limits: video.Limits{Bytes: 1 << 20, Duration: time.Minute}}}
		file, err := a.ExtractThenPage(p.Extractor)
		if !errors.Is(a.ExtractorErr, video.ErrUnavailable) || !errors.Is(err, video.ErrUnavailable) || page.requests != 1 || file.Path != "" {
			t.Fatalf("expected one page fallback and no playable video: extractor=%v, result=%v, requests=%d", a.ExtractorErr, err, page.requests)
		}
	}
}

type noticeTransport struct{ target, body string }

func (n noticeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.Contains(r.URL.Path, "/video/") {
		return &http.Response{Request: r, StatusCode: 302, Header: http.Header{"Location": {n.target}}, Body: http.NoBody}, nil
	}
	return &http.Response{Request: r, StatusCode: 200, Body: io.NopCloser(strings.NewReader(n.body))}, nil
}

func TestRegionalNotice(t *testing.T) {
	const notice = "Service discontinued in Hong Kong"
	const target = "https://www.tiktok.com/hk/about"
	for _, tc := range []struct {
		url, body string
		expected  bool
	}{
		{target, notice, true}, {target + "/?lang=en", notice, true}, {target, "challenge", false}, {"https://example.org/hk/about", notice, false}, {"https://www.tiktok.com/about", notice, false},
	} {
		u, _ := url.Parse("https://www.tiktok.com/@scout2015/video/6718335390845095173")
		item, _ := New().Match(u)
		req := resolve.Request{Ctx: t.Context(), Item: item, Client: &http.Client{Transport: noticeTransport{tc.url, tc.body}}}
		_, err := req.Page(nil)
		if tc.expected {
			if video.Reason(err) != "region_unavailable" || exception.Fetch(t.Context(), err) != "视频平台提示当前访问地区已停止服务。" {
				t.Fatalf("unexpected notice: %v", err)
			}
		} else if !errors.Is(err, video.ErrUnavailable) {
			t.Fatalf("false region classification: %v", err)
		}
	}
}
