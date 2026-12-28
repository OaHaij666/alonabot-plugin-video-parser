package bilibili

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPublicPart(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Scheme != "https" || r.URL.Host != "api.bilibili.com" || r.Method != "GET" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || strings.Contains(r.URL.String(), "private") {
			t.Fatal("unexpected destination or credentials")
		}
		body := `{"code":0,"data":{"title":"title","owner":{"name":"author"},"pages":[{"page":1,"cid":3,"duration":1},{"page":2,"cid":7,"duration":9}]}}`
		if r.URL.Query().Get("bvid") != "BV13x41117TL" {
			t.Fatal("wrong video")
		}
		if calls >= 2 {
			if r.URL.Query().Get("qn") != map[int]string{2: "64", 3: "16"}[calls] || r.URL.Path != "/x/player/playurl" || r.URL.Query().Get("cid") != "7" {
				t.Fatal("wrong part")
			}
			body = `{"code":0,"data":{"durl":[{"url":"https://cdn.bilivideo.com/v","size":123}]}}`
		} else if r.URL.Path != "/x/web-interface/view" {
			t.Fatal("unexpected endpoint")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	file, err := Download(t.Context(), client, video.File{}, "https://www.bilibili.com/video/BV13x41117TL?p=2&token=private", t.TempDir(), video.Limits{Bytes: 122, Duration: 9 * time.Second})
	if !errors.Is(err, bytelimit.ErrTooLarge) || calls != 3 || file.Info != (video.Info{Title: "title", Author: "author", Duration: 9 * time.Second}) {
		t.Fatalf("file=%+v calls=%d err=%v", file, calls, err)
	}
}

func TestRefusal(t *testing.T) {
	for _, raw := range []string{"https://cdn.bilivideo.com.example.org/v", "https://127.0.0.1/v", "https://cdn.bilivideo.com:8080/v", "http://cdn.bilivideo.com/v"} {
		u, err := url.Parse(raw)
		if err != nil || AllowedMediaURL(u) {
			t.Fatal(raw)
		}
	}
	for status, want := range map[int]string{302: "302", 200: "-403"} {
		c := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "api.bilibili.com" || r.URL.Query().Get("aid") != "42" {
				t.Fatal("unexpected request")
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://example.org/"}}, Body: io.NopCloser(strings.NewReader(`{"code":-403,"message":"private"}`))}, nil
		})}
		_, err := Download(t.Context(), c, video.File{}, "https://www.bilibili.com/video/av42", t.TempDir(), video.Limits{})
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "private") {
			t.Fatalf("unexpected error %v", err)
		}
	}
}
