package bilibili

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/resolve"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

func TestDynamicSharesResolveToOriginalVideo(t *testing.T) {
	const direct = "https://t.bilibili.com/123"
	const videoItem = `{"id_str":"123","type":"DYNAMIC_TYPE_AV","modules":{"module_dynamic":{"major":{"type":"MAJOR_TYPE_ARCHIVE","archive":{"bvid":"BV1J8UKzoEa4"}}}}}`
	forwardItem := `{"id_str":"123","type":"DYNAMIC_TYPE_FORWARD","orig":` + strings.Replace(videoItem, `"123"`, `"456"`, 1) + `}`
	for _, tc := range []struct{ name, raw, detail, session, calls string }{
		{"direct", direct, videoItem, "fixture", "detail,view"},
		{"forward", "https://www.bilibili.com/opus/123?share_source=fixture", forwardItem, "fixture", "detail,view"},
		{"short", "https://b23.tv/example", videoItem, "fixture", "short,landing,detail,view"},
		{"guest", direct, videoItem, "", "detail,view"},
		{"image", direct, `{"id_str":"123","type":"DYNAMIC_TYPE_DRAW","orig":` + videoItem + `}`, "fixture", "detail"},
		{"deleted", direct, `null`, "fixture", "detail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", t.TempDir())
			p, item := biliLink(t, tc.raw)
			if item.DefiniteVideo() {
				t.Fatal("动态或短链不能在解析前当作明确视频")
			}
			client, err := network.NewClient(network.Options{})
			if err != nil {
				t.Fatal(err)
			}
			var calls []string
			client.Transport = transport(func(req *http.Request) (*http.Response, error) {
				res := &http.Response{StatusCode: 200, Request: req, Body: http.NoBody}
				cookie := req.Header.Get("Cookie")
				var body string
				switch req.URL.Host + req.URL.Path {
				case shortHost + "/example":
					calls = append(calls, "short")
					res.StatusCode, res.Header = 302, http.Header{"Location": {direct}}
				case dynamicHost + "/123":
					calls = append(calls, "landing")
				case apiHost + dynamicPath:
					calls = append(calls, "detail")
					want := ""
					if tc.session != "" {
						want = "SESSDATA=" + tc.session
					}
					if cookie != want || req.URL.Query().Get("id") != "123" {
						t.Fatal("动态详情未收到对应编号或登录配置")
					}
					body = `{"code":0,"data":{"item":` + tc.detail + `}}`
				case apiHost + viewPath:
					calls = append(calls, "view")
					if req.URL.Query().Get("bvid") != "BV1J8UKzoEa4" {
						t.Fatal("未查询原稿件")
					}
					body = `{"code":0,"data":{"pages":[{"page":1,"cid":8,"duration":600}]}}`
				default:
					t.Fatal("意外的解析请求")
				}
				if req.URL.Path != dynamicPath && cookie != "" {
					t.Fatal("登录态泄漏到详情接口之外")
				}
				if body != "" {
					res.Body = io.NopCloser(strings.NewReader(body))
				}
				return res, nil
			})
			opts := video.Options{Limits: video.Limits{Bytes: 100, Duration: time.Minute}}
			a := &resolve.Request{Ctx: t.Context(), Client: client, Item: item, Dir: t.TempDir(), Opts: opts}
			_, original := biliLink(t, "https://www.bilibili.com/video/BV1J8UKzoEa4")
			claimed := false
			_, err = p.resolve(a, tc.session, opts, func(item link.Link) bool {
				claimed = item.Key() == original.Key()
				return claimed
			})
			wantVideo := strings.HasSuffix(tc.calls, ",view")
			if strings.Join(calls, ",") != tc.calls || claimed != wantVideo || wantVideo && !errors.Is(err, video.ErrDuration) || !wantVideo && !errors.Is(err, video.ErrUnavailable) {
				t.Fatalf("请求 %v，已认领 %t，结果 %v", calls, claimed, err)
			}
		})
	}
}

func TestDynamicForwardBounds(t *testing.T) {
	item := &dynamicItem{ID: "1", Type: "DYNAMIC_TYPE_FORWARD"}
	item.Original = &dynamicItem{ID: "1", Type: "DYNAMIC_TYPE_AV"}
	item.Original.Modules.Dynamic.Major.Type = "MAJOR_TYPE_ARCHIVE"
	item.Original.Modules.Dynamic.Major.Archive.BVID = "BV1J8UKzoEa4"
	if got := dynamicArchive(item, "1"); got != "" {
		t.Fatal("重复动态不应返回稿件")
	}
	item.Original.ID = "2"
	if got := dynamicArchive(item, "999"); got != "" {
		t.Fatal("响应编号与分享编号不同，不应返回稿件")
	}
	for _, id := range []string{"3", "4", "5", "6"} {
		item = &dynamicItem{ID: id, Type: "DYNAMIC_TYPE_FORWARD", Original: item}
	}
	if got := dynamicArchive(item, "6"); got != "" {
		t.Fatal("不应处理超过上限的转发链")
	}
}
