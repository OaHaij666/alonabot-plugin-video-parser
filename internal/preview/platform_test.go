package preview

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestZhihuVideoAPI(t *testing.T) {
	for _, raw := range []string{
		"https://www.zhihu.com/zvideo/1342930761977176064?foo=bar",
		"https://zhihu.com/zvideo/1342930761977176064/",
	} {
		got := ZhihuVideoAPI(parseURL(t, raw))
		if got == nil || got.String() != "https://www.zhihu.com/api/v4/zvideos/1342930761977176064" {
			t.Errorf("ZhihuVideoAPI(%q) = %v", raw, got)
		}
	}
	for _, raw := range []string{
		"http://www.zhihu.com/zvideo/123", "https://www.zhihu.com.evil.example/zvideo/123",
		"https://www.zhihu.com/zvideo/123/extra", "https://zhuanlan.zhihu.com/p/123",
		"https://www.zhihu.com/zvideo/%31%32", "https://www.zhihu.com:1234/zvideo/123",
		"https://user@www.zhihu.com/zvideo/123",
	} {
		if got := ZhihuVideoAPI(parseURL(t, raw)); got != nil {
			t.Errorf("ZhihuVideoAPI(%q) = %v, want nil", raw, got)
		}
	}
}

func TestExtractZhihuPublicJSON(t *testing.T) {
	page := parseURL(t, "https://www.zhihu.com/api/v4/zvideos/123")
	fixture := `{"type":"zvideo","title":"A fish in water","author":{"name":"Mirror Lake"},"is_visible":true,"video":{"type":"video","status":"success","is_paid":false,"is_trial":false,"duration":123.25,"playlist":{"fhd":{"url":"https://vdn3.vzuu.com/abcd-large.mp4"},"sd":{"url":"/watch.html","play_url":"https://vdn3.vzuu.com/abcd-sd.mp4"}}}}`
	got, err := Extract([]byte(fixture), page)
	want := Result{Title: "A fish in water", Author: "Mirror Lake", MediaURL: "https://vdn3.vzuu.com/abcd-sd.mp4", Duration: 123250 * time.Millisecond}
	if err != nil || got != want {
		t.Fatalf("Extract() = %+v, %v, want %+v", got, err, want)
	}
	for _, change := range [][2]string{{`"is_paid":false`, `"is_paid":true`}, {`"is_trial":false`, `"is_trial":true`}, {`"is_visible":true`, `"is_visible":false`}} {
		body := strings.Replace(fixture, change[0], change[1], 1)
		got, err := Extract([]byte(body), page)
		if !errors.Is(err, ErrNoVideo) || got.MediaURL != "" || got.Title != want.Title {
			t.Errorf("Extract(restricted) = %+v, %v", got, err)
		}
	}
	if _, err := Extract([]byte(fixture), parseURL(t, "https://example.com/zvideos/123")); !errors.Is(err, ErrNoVideo) {
		t.Errorf("Extract(unrelated page) error = %v", err)
	}
}

func TestExtractKuaishouPublicState(t *testing.T) {
	fixture := `<script>window.INIT_STATE = {"share-config":{"share":{}},"opaque-fetch-key":{"photo":{"photoType":"VIDEO","caption":"Afternoon walk","userName":"Blue Sky","duration":412766,"singlePicture":false,"mainMvUrls":[{"cdn":"bad","url":"https://kwimgs.com.example/fake.mp4"},{"cdn":"video-edge","url":"https://tymov2.a.kwimgs.com/video.mp4?token=opaque"}]}}};</script>`
	page := parseURL(t, "https://v.m.chenzhongtech.com/fw/long-video/123")
	want := Result{Title: "Afternoon walk", Author: "Blue Sky", Duration: 412766 * time.Millisecond, MediaURL: "https://tymov2.a.kwimgs.com/video.mp4?token=opaque"}
	for _, finalURL := range []*url.URL{page, parseURL(t, "https://m.gifshow.com/fw/photo/123")} {
		if got, err := ExtractHTML([]byte(fixture), finalURL); err != nil || got != want {
			t.Fatalf("ExtractHTML() = %+v, %v, want %+v", got, err, want)
		}
	}
	for _, tt := range []struct {
		body string
		page *url.URL
	}{
		{fixture, parseURL(t, "https://other.example/fw/long-video/123")},
		{strings.Replace(fixture, `"photoType":"VIDEO"`, `"photoType":"IMAGE"`, 1), page},
		{strings.Replace(fixture, `"singlePicture":false`, `"singlePicture":true`, 1), page},
		{strings.Replace(fixture, `"share-config":{"share":{}}`, `"second-record":{"photo":{"photoType":"VIDEO","mainMvUrls":[{"url":"https://tymov2.a.kwimgs.com/another.mp4"}]}}`, 1), page},
	} {
		if got, err := ExtractHTML([]byte(tt.body), tt.page); !errors.Is(err, ErrNoVideo) || got.MediaURL != "" {
			t.Errorf("ExtractHTML(non-video) = %+v, %v", got, err)
		}
	}
}
