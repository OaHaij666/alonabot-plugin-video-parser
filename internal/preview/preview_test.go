package preview

import (
	"errors"
	"net/url"
	"testing"
	"time"
)

func TestExtract(t *testing.T) {
	tests := []struct {
		name, body string
		want       Result
	}{
		{
			name: "Open Graph typed secure source and HTML entities",
			body: `<meta property="og:title" content="Parks &amp; gardens"><meta name=author content="M. Lee">
<meta property=video:duration content=45><meta property=og:video content="http://cdn.example/watch">
<meta property=og:video:secure_url content="//cdn.example/assets/257?b=2&amp;a=1"><meta property=og:video:type content="video/mp4">`,
			want: Result{Title: "Parks & gardens", Author: "M. Lee", MediaURL: "https://cdn.example/assets/257?b=2&a=1", Duration: 45 * time.Second},
		},
		{
			name: "OG player ignored when direct variant available",
			body: `<meta property=og:video content="https://cdn.example/player">
<meta property=og:video:type content=text/html><meta property=og:video:url content="/stream/trailer.m3u8">`,
			want: Result{MediaURL: "https://page.example/stream/trailer.m3u8"},
		},
		{
			name: "first actual video tag and relative source",
			body: `<title>Midday &amp; dusk</title><picture><source src=/not-a-video.mp4></picture>
<!-- <video src='https://malicious.example/in-comment.mp4'></video> -->
<script>const text = "<video src='/in-script.mp4'></video>";</script>
<template><video src='/in-template.mp4'></video></template>
<video><source src='/some.png' type='image/png'><source src='../films/clip' type='video/mp4'></video>`,
			want: Result{Title: "Midday & dusk", MediaURL: "https://page.example/films/clip"},
		},
		{
			name: "nested JSON-LD video matches typed content",
			body: `<meta property=og:title content='Page title'><script type="application/ld+json">
{"@graph":[{"@type":"WebPage","mainEntity":{"@type":["Thing","VideoObject"],"name":"Field recording","creator":{"name":"J. Lin"},"duration":"PT1M2.25S","contentUrl":"/media/123?sig=a\u0026b=1","embedUrl":"/player/123"}}]}
</script>`,
			want: Result{Title: "Field recording", Author: "J. Lin", MediaURL: "https://page.example/media/123?sig=a&b=1", Duration: 62250 * time.Millisecond},
		},
		{
			name: "pure JSON-LD direct source",
			body: "\ufeff" + `[{"@type":"https://schema.org/VideoObject","contentUrl":"//cdn.example/media/a.ogv","duration":"PT5S"}]`,
			want: Result{MediaURL: "https://cdn.example/media/a.ogv", Duration: 5 * time.Second},
		},
		{
			name: "structured app payload",
			body: `<meta property=og:title content="Night scene"><script type="application/json" id="__NEXT_DATA__">
{"props":{"pageProps":{"author":{"nickname":"wildebeest"},"video":{"sources":[{"type":"video/mp4","src":"//cdn.example/manifestless"}]}}}}
</script>`,
			want: Result{Title: "Night scene", Author: "wildebeest", MediaURL: "https://cdn.example/manifestless"},
		},
		{
			name: "strict JSON assignment",
			body: `<script>window.__INITIAL_STATE__ = {"post":{"title":"Boardwalk","video":{"video_url":"/a.mp4"}}};</script>`,
			want: Result{Title: "Boardwalk", MediaURL: "https://page.example/a.mp4"},
		},
		{
			name: "signed URL survives extraction",
			body: `{"data":{"title":"Signed asset","video":{"url":"https://cdn.example/a%2fb.mp4?a=1&sig=Z%2fb%2B&x=2#section"}}}`,
			want: Result{Title: "Signed asset", MediaURL: "https://cdn.example/a%2fb.mp4?a=1&sig=Z%2fb%2B&x=2"},
		},
		{
			name: "player and thumbnail kept out of results",
			body: `<title>Post with embedded player</title><meta property=og:video content="/player/1"><meta property=og:video:type content=text/html>
<iframe src="https://player.example/embed"></iframe><script type=application/ld+json>
{"@type":"VideoObject","embedUrl":"/player/1","thumbnailUrl":"https://cdn.example/photo.jpg"}</script>`,
			want: Result{Title: "Post with embedded player"},
		},
		{
			name: "generic JSON links not sampled",
			body: `{"data":{"title":"Image post","attachments":[{"type":"image","url":"/img.jpg"}],"related":{"video_url":"/other.mp4"},"description":"https://video.example/video.mp4"}}`,
			want: Result{Title: "Image post"},
		},
		{
			name: "no JavaScript evaluation",
			body: `<script>window.__INITIAL_STATE__ = {video: computeVideo()};</script><script>window.__INITIAL_STATE__ = {"video":{"url":"/clip.mp4"}};doExtra();</script>`,
		},
		{
			name: "blocked schemes and embedded credentials",
			body: `<video src="blob:https://page.example/123"></video><video src="javascript:doSomething()"></video><video src="https://user:secret@video.example/a.mp4"></video><video src="#"></video><video src="/posts/123"></video>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Extract([]byte(tt.body), parseURL(t, "https://page.example/posts/123"))
			if tt.want.MediaURL == "" && !errors.Is(err, ErrNoVideo) || tt.want.MediaURL != "" && err != nil {
				t.Fatalf("Extract() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("Extract() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestExtractFailure(t *testing.T) {
	if _, err := Extract([]byte(`{"not a valid JSON file"`), nil); err == nil || errors.Is(err, ErrNoVideo) {
		t.Errorf("invalid JSON error = %v", err)
	}
	big := make([]byte, MaxDocumentBytes+1)
	for _, extract := range []func([]byte, *url.URL) (Result, error){Extract, ExtractJSON, ExtractHTML} {
		if _, err := extract(big, nil); !errors.Is(err, ErrDocumentTooLarge) {
			t.Errorf("oversized input error = %v", err)
		}
	}
}

func parseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}
