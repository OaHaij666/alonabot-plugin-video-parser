package login

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/AlonaBot/AlonaBot/sdk/media"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/exception"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/bilibili"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/qrcode"
)

const qrLoginTimeout = 3 * time.Minute

// Flow 每个插件实例只允许一个在途扫码。退出与扫码保存共用一把锁。
type Flow struct {
	plugin    *sdk.Plugin
	newClient func(network.Options) (*http.Client, error)
	mu        sync.Mutex
	pending   *attempt
}

type attempt struct {
	cancel context.CancelFunc
}

// start 在登记续接前申请名额，使随后到达的退出能够取消尚未开始的扫码任务。
func (f *Flow) start(c *sdk.CommandContext) error {
	f.mu.Lock()
	if f.pending != nil {
		f.mu.Unlock()
		return c.Reply("已有 B 站扫码登录正在进行；可用 /解析器退出 B站 取消。")
	}
	if config.BilibiliSession(f.plugin.Config()) != "" {
		f.mu.Unlock()
		return c.Reply("已保存 B 站 SESSDATA；更换登录前请先使用 /解析器退出 B站。")
	}
	a := &attempt{}
	f.pending = a
	f.mu.Unlock()

	if err := c.Continue(func(next *sdk.ContinuationContext) error { return f.run(next, a) }); err != nil {
		f.release(a)
		if errcode.Of(err) == errcode.ResourceExhausted {
			return c.Reply("暂时无法开启扫码登录，请稍后重试。")
		}
		return err
	}
	return nil
}

// release 只清理本次扫码，不影响退出后新发起的扫码。
func (f *Flow) release(a *attempt) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pending == a {
		f.pending = nil
	}
}

// run 只向发起管理员所在的私聊发送二维码，并在同一个网络出口轮询。
func (f *Flow) run(c *sdk.ContinuationContext, a *attempt) error {
	ctx, cancel := context.WithTimeout(c, qrLoginTimeout)
	defer cancel()
	f.mu.Lock()
	if f.pending != a {
		f.mu.Unlock()
		return nil
	}
	a.cancel = cancel
	f.mu.Unlock()
	defer f.release(a)

	// 1. 读取本次 B 站网络配置，生成二维码并确认私聊发送成功。
	var cfg config.Config
	if err := c.Config().Bind(&cfg); err != nil {
		return err
	}
	opts, err := cfg.Options("bilibili")
	if err != nil {
		return err
	}
	client, err := f.newClient(opts.Network)
	if err != nil {
		return c.Reply("无法初始化 B 站登录网络。")
	}
	defer client.CloseIdleConnections()
	challenge, err := bilibili.BeginQR(ctx, client)
	if err != nil {
		return loginFailure(c, ctx, err)
	}
	if err := sendQR(ctx, c, challenge.URL); err != nil {
		return loginFailure(c, ctx, err)
	}

	// 2. 等待 B 站客户端确认。网络失败、过期和取消均不保存会话。
	value, err := challenge.Wait(ctx)
	if err != nil {
		return loginFailure(c, ctx, err)
	}

	// 3. 保存前复查本次扫码未被取消，也没有管理员先手动填写凭证。
	f.mu.Lock()
	if f.pending != a || ctx.Err() != nil {
		f.mu.Unlock()
		return nil
	}
	if config.BilibiliSession(f.plugin.Config()) != "" {
		f.mu.Unlock()
		return c.Reply("已存在 B 站 SESSDATA，本次扫码未替换它。")
	}
	saved, err := config.SaveBilibiliSession(f.plugin, value)
	f.mu.Unlock()
	switch {
	case saved && err == nil:
		return c.Reply("B 站已确认登录，已保存 SESSDATA。仅管理员私聊解析会使用登录态。")
	case saved:
		return c.Reply("B 站登录态已生效，但配置文件同步失败；重启后请检查。")
	case errcode.Of(err) == errcode.FailedPrecondition:
		return c.Reply(exception.ConfigConflict)
	default:
		return c.Reply("B 站已确认扫码，但凭证未能保存；请重试。")
	}
}

// sendQR 在本地生成图片，不将一次性挑战提交给第三方制图服务。
func sendQR(ctx context.Context, c *sdk.ContinuationContext, link string) error {
	png, err := qrcode.PNG(link)
	if err != nil {
		return err
	}
	ref, err := media.Upload(ctx, bytes.NewReader(png), "image/png")
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	msg := message.Chain{
		message.Text("请用自己的 B 站客户端扫描并确认登录此机器人。不要转发二维码；二维码最多 3 分钟有效。"),
		message.Image(ref.Source()),
	}
	result, err := c.Send(msg)
	if err != nil {
		return err
	}
	if result == nil || result.Status != message.SendAccepted {
		return errors.New("bilibili: qr delivery not confirmed")
	}
	return nil
}

// loginFailure 只回显操作状态，不输出一次性挑战、凭证或平台原始响应。
func loginFailure(c *sdk.ContinuationContext, ctx context.Context, err error) error {
	switch {
	case c.Err() != nil || errors.Is(ctx.Err(), context.Canceled):
		return nil
	case errors.Is(err, bilibili.ErrQRExpired) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		return c.Reply("B 站二维码已失效，请重新发起扫码。")
	default:
		return c.Reply("B 站扫码登录未完成，请检查网络和私聊图片发送能力后重试。")
	}
}

// Clear 先取消在途扫码，再清除凭证。清除只影响本插件，不撤销 B 站的其他登录。
func (f *Flow) Clear() (canceled, cleared bool, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if a := f.pending; a != nil {
		f.pending = nil
		canceled = true
		if a.cancel != nil {
			a.cancel()
		}
	}
	if config.BilibiliSession(f.plugin.Config()) != "" {
		cleared, err = config.SaveBilibiliSession(f.plugin, "")
	}
	return canceled, cleared, err
}
