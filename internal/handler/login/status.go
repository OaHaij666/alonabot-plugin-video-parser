package login

import (
	"context"
	"strings"
	"time"

	"github.com/AlonaBot/AlonaBot/sdk"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/bilibili"
)

const verifyTimeout = 8 * time.Second

// verify 由管理员私聊发起，只报告本次平台验证的结论，不清除凭证或保存账号详情。
func (f *Flow) verify(c *sdk.ContinuationContext) error {
	view := c.Config()
	raw := config.BilibiliSession(view)
	if strings.TrimSpace(raw) == "" {
		return c.Reply("B 站未保存 SESSDATA，正在使用游客模式。")
	}
	var cfg config.Config
	if err := view.Bind(&cfg); err != nil {
		return err
	}
	opts, err := cfg.Options("bilibili")
	if err != nil {
		return err
	}
	client, err := f.newClient(opts.Network)
	if err != nil {
		return c.Reply("无法初始化 B 站登录网络，凭证未变更。")
	}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(c, verifyTimeout)
	defer cancel()
	ok, err := bilibili.CheckSession(ctx, client, raw)
	switch {
	case c.Err() != nil:
		return nil
	case config.BilibiliSession(f.plugin.Config()) != raw:
		return c.Reply("验证期间 B 站配置已变更，请重试。")
	case err != nil:
		return c.Reply("暂时无法验证 B 站登录状态，凭证未变更。")
	case !ok:
		return c.Reply("B 站未接受当前登录态，凭证可能已失效或过期；可退出后重新登录。")
	default:
		return c.Reply("B 站已确认当前登录态有效。")
	}
}
