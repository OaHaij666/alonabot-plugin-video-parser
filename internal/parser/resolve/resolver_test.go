package resolve

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/exception"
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

func TestFallbackDiagnostics(t *testing.T) {
	var logs strings.Builder
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(old)
	ctx := diagnostic.Start(t.Context(), "xhs")
	u, ok := link.URL("https://www.xiaohongshu.com/explore/abc123?sign=private-signature")
	if !ok {
		t.Fatal("bad fixture")
	}
	a := Request{Ctx: ctx, Item: link.Link{Platform: "xhs", URL: u}, Opts: video.Options{Endpoint: "https://private-host.example/secret-path", Token: "private-token"}, Client: &http.Client{Transport: resolverTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			return &http.Response{StatusCode: 403, Body: http.NoBody}, nil
		}
		return nil, errors.New("private-error login deleted")
	})}}
	_, err := a.Resolve(func(r *Request) (video.File, error) { return r.Page(nil) })
	if !errors.Is(err, video.ErrBackend) || exception.Fetch(ctx, err) != "配置的解析服务无法处理此链接。" {
		t.Fatal("fallback changed final error or chat hint")
	}
	for _, raw := range []string{"private-", "secret-path", "xiaohongshu", "Bearer", "login", "deleted"} {
		if strings.Contains(logs.String(), raw) {
			t.Fatalf("diagnostic exposed %s", raw)
		}
	}
	dec := json.NewDecoder(strings.NewReader(logs.String()))
	for i, want := range [][3]string{{"external", "http", "http_403"}, {"external", "metadata", "backend_failed"}, {"page", "http", "unknown"}, {"page", "metadata", "unknown"}} {
		var event struct {
			Platform, Strategy, Stage, Reason string
			Seq, Task                         int
			Elapsed                           *int `json:"elapsed_ms"`
		}
		if err := dec.Decode(&event); err != nil {
			t.Fatal(err)
		}
		if event.Task == 0 || event.Platform != "xhs" || event.Seq != i+1 || event.Elapsed == nil || [3]string{event.Strategy, event.Stage, event.Reason} != want {
			t.Fatalf("unexpected stage: %+v", event)
		}
	}
}

func TestDownloadBudgetStopsFallback(t *testing.T) {
	if Terminal(context.DeadlineExceeded) {
		t.Fatal("a single request timeout must allow fallback")
	}
	if !Terminal(video.ErrDownloadBudget) || exception.Fetch(t.Context(), video.ErrDownloadBudget) != exception.Timeout {
		t.Fatal("exhausted download budget must stop retries and preserve the timeout hint")
	}
}

func TestResolverSequence(t *testing.T) {
	for _, mode := range []string{"cancel", "oversize", "fallback"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			u, _ := link.URL("https://www.bilibili.com/video/av1")
			a := Request{Ctx: ctx, Item: link.Link{Platform: "bilibili", URL: u}, Opts: video.Options{Endpoint: "https://a.example", Token: "one", Backups: []video.Resolver{{Endpoint: "https://b.example", Token: "two"}, {Endpoint: "https://c.example"}, {Endpoint: "https://never.example"}}, Limits: video.Limits{Bytes: 10, Duration: time.Minute}}}
			var calls []string
			a.Client = &http.Client{Transport: resolverTransport(func(r *http.Request) (*http.Response, error) {
				host := r.URL.Hostname()
				calls = append(calls, host)
				if r.Header.Get("Authorization") != map[string]string{"a.example": "Bearer one", "b.example": "Bearer two"}[host] {
					t.Fatal("cross-service authorization")
				}
				if host == "a.example" && mode == "cancel" {
					cancel()
				}
				if host == "b.example" {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"title":"discard","video_url":"https://cdn.example/v"}`))}, nil
				}
				if host == "cdn.example" && mode == "oversize" {
					return &http.Response{StatusCode: 200, ContentLength: 11, Body: http.NoBody}, nil
				}
				return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
			})}
			_, err := a.Resolve(func(r *Request) (video.File, error) {
				calls = append(calls, "native")
				if r.Info.Title != "" {
					t.Fatal("failed resolver leaked metadata")
				}
				return video.File{}, nil
			})
			want := "a.example,b.example,cdn.example,c.example,native"
			var cause error
			if mode == "cancel" {
				want = "a.example"
				cause = context.Canceled
			}
			if mode == "oversize" {
				want = "a.example,b.example,cdn.example"
				cause = bytelimit.ErrTooLarge
			}
			if strings.Join(calls, ",") != want || !errors.Is(err, cause) {
				t.Fatalf("calls=%v err=%v", calls, err)
			}
		})
	}
}
