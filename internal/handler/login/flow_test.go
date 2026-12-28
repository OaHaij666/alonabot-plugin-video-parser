package login

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlonaBot/AlonaBot/plugintest"
	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/component"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/handler/logout"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

type mockTransport func(*http.Request) (*http.Response, error)

func (f mockTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestAdminQRLoginAndCancel(t *testing.T) {
	const fixtureSession = "mock-session%2Cvalue"
	p := sdk.NewPlugin(component.FromFS(os.DirFS("../../..")))
	factory := parser.NewFactory()
	config.Register(p, factory)
	flow := Register(p, factory)
	logout.Register(p, factory, flow.Clear)
	var blockPoll atomic.Bool
	var verifyState atomic.Int32
	pollEntered := make(chan struct{}, 1)
	flow.newClient = func(opts network.Options) (*http.Client, error) {
		if opts.DNS != "cloudflare" {
			t.Error("扫码未使用 B 站的网络模板")
		}
		return &http.Client{Transport: mockTransport(func(req *http.Request) (*http.Response, error) {
			res := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header)}
			if req.URL.Host == "api.bilibili.com" && req.URL.Path == "/x/web-interface/nav" {
				if req.Header.Get("Cookie") != "SESSDATA="+fixtureSession {
					t.Error("验证请求未收到当前会话")
				}
				body := `{"code":0,"data":{"isLogin":true}}`
				switch verifyState.Load() {
				case 1:
					body = `{"code":-101}`
				case 2:
					res.StatusCode = http.StatusServiceUnavailable
				}
				res.Body = io.NopCloser(strings.NewReader(body))
				return res, nil
			}
			if req.URL.Host != "passport.bilibili.com" || req.Header.Get("Cookie") != "" {
				t.Error("扫码请求离开 B 站登录地址或携带未授权的 Cookie")
			}
			switch req.URL.Path {
			case "/x/passport-login/web/qrcode/generate":
				res.Body = io.NopCloser(strings.NewReader(`{"code":0,"data":{"url":"https://account.bilibili.com/h5/account-h5/auth/scan-web?qrcode_key=mock-qr","qrcode_key":"mock-qr"}}`))
			case "/x/passport-login/web/qrcode/poll":
				if req.URL.Query().Get("qrcode_key") != "mock-qr" {
					t.Error("轮询未使用本次挑战")
				}
				if blockPoll.Load() {
					pollEntered <- struct{}{}
					<-req.Context().Done()
					return nil, req.Context().Err()
				}
				res.Header.Add("Set-Cookie", "SESSDATA="+fixtureSession+"; Path=/; Secure; HttpOnly")
				res.Body = io.NopCloser(strings.NewReader(`{"code":0,"data":{"code":0}}`))
			default:
				t.Error("意外的 B 站登录请求")
				res.StatusCode, res.Body = http.StatusNotFound, http.NoBody
			}
			return res, nil
		})}, nil
	}
	const fixture = `{"networks":[{"route":{"name":"bili","dns":"cloudflare"}}],"parsers":[{"bilibili":{"route":"bili"}}]}`
	admin := plugintest.User{ID: "owner"}
	private := plugintest.Private(admin.ID)
	h := plugintest.New(t).Plugin(p).Admin(admin.ID).Config(p, fixture).Start()
	result := h.Text(private, admin, "/解析器登录 B 站 扫码")
	if len(result.Sends) != 2 || !strings.Contains(result.Sends[1].Text(), "已保存 SESSDATA") {
		t.Fatalf("预期先收到图片、再收到登录成功，实际有 %d 条发送，诊断 %v", len(result.Sends), result.Diagnostics)
	}
	images := result.Sends[0].Chain.GetSegments[message.ImageSegment]()
	if len(images) != 1 || !strings.Contains(result.Sends[0].Text(), "不要转发") {
		t.Fatal("第一条发送缺少私聊二维码及提醒")
	}
	for _, sent := range result.Sends {
		if strings.Contains(sent.Text(), fixtureSession) || strings.Contains(sent.Text(), "mock-qr") {
			t.Fatal("登录命令向聊天回显了会话值或挑战 key")
		}
	}
	if config.BilibiliSession(p.Config()) != fixtureSession {
		t.Fatal("扫码确认后未保存会话值")
	}
	const verify = "/解析器登录 B站 验证"
	h.Text(private, admin, verify).RequireReply(t, "B 站已确认当前登录态有效。")
	verifyState.Store(1)
	h.Text(private, admin, verify).RequireReply(t, "B 站未接受当前登录态，凭证可能已失效或过期；可退出后重新登录。")
	verifyState.Store(2)
	h.Text(private, admin, verify).RequireReply(t, "暂时无法验证 B 站登录状态，凭证未变更。")
	h.Text(private, admin, "/解析器退出 B站").RequireReply(t, "已清除 B 站 SESSDATA，恢复游客模式。")
	h.Text(private, admin, verify).RequireReply(t, "B 站未保存 SESSDATA，正在使用游客模式。")

	blockPoll.Store(true)
	pending := h.Submit(private, admin, message.Text("/解析器登录 B站 扫码"))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	select {
	case <-pollEntered:
	case <-ctx.Done():
		t.Fatal("第二次扫码未进入轮询")
	}
	h.Text(private, admin, "/解析器登录 B站 扫码").RequireReply(t, "已有 B 站扫码登录正在进行；可用 /解析器退出 B站 取消。")
	h.Text(private, admin, "/解析器退出 B站").RequireReply(t, "已取消 B 站扫码登录，仍使用游客模式。")
	if _, err := pending.Wait(ctx); err != nil || config.BilibiliSession(p.Config()) != "" {
		t.Fatal("取消未结束扫码或残留会话")
	}
}
