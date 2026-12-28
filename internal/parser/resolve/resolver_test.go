package resolve

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

type resolverTransport func(*http.Request) (*http.Response, error)

func (fn resolverTransport) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestAuthorizedResolver(t *testing.T) {
	for platform, raw := range map[string]string{"bilibili": "https://www.bilibili.com/video/BV1GJ411x7h7", "xhs": "https://www.xiaohongshu.com/explore/abc123"} {
		u, ok := link.URL(raw)
		item := link.Link{Platform: platform, URL: u}
		if !ok {
			t.Fatalf("invalid test link %s", raw)
		}
		t.Run(item.Platform, func(t *testing.T) {
			for _, redirect := range []bool{false, true} {
				destination := "https://resolver.example.org/video"
				client := &http.Client{Transport: resolverTransport(func(req *http.Request) (*http.Response, error) {
					if req.URL.String() != destination || req.Method != http.MethodPost || req.Header.Get("Authorization") != "Bearer test-secret" {
						t.Fatal("unexpected resolver request")
					}
					var body map[string]string
					if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body["platform"] != item.Platform || body["url"] != raw {
						t.Fatalf("unexpected request body: %v (%v)", body, err)
					}
					if redirect {
						return &http.Response{StatusCode: http.StatusTemporaryRedirect, Header: http.Header{"Location": {"https://other.example.org/"}}, Body: http.NoBody}, nil
					}
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"title":"Example","author":"Author","video_url":"https://cdn.example.org/movie.mp4","duration_seconds":7}`))}, nil
				})}
				result, err := (&Request{Client: client}).resolve(t.Context(), item, video.Options{Endpoint: destination, Token: "test-secret"})
				if redirect {
					if err == nil {
						t.Fatal("unexpected resolver redirect success")
					}
					continue
				}
				if err != nil || result.Title != "Example" || result.Author != "Author" || result.Duration != 7*time.Second || result.MediaURL != "https://cdn.example.org/movie.mp4" {
					t.Fatalf("unexpected result %+v, %v", result, err)
				}
			}
		})
	}
}
