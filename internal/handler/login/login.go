// Package login 处理 B 站凭证状态和管理员主动发起的扫码登录。
package login

import (
	"strings"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/permission"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/exception"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

type args struct {
	Platform string `arg:"平台,raw" default:""`
}

// Register 注册管理员私聊命令并返回当前插件实例的扫码状态，供退出命令取消。
func Register(plugin *sdk.Plugin, factory *parser.Factory) *Flow {
	flow := &Flow{plugin: plugin, newClient: network.NewClient}
	plugin.Command("解析器登录").
		Permission(permission.Admin).
		Description("私聊查看 B 站登录状态或发起扫码登录").
		Handle(func(c *sdk.CommandContext, input args) error {
			if !c.IsPrivate() {
				return c.Reply(exception.LoginPrivate)
			}
			platform := strings.TrimSpace(input.Platform)
			platform, scan := strings.CutSuffix(platform, " 扫码")
			platform, check := strings.CutSuffix(platform, " 验证")
			if platform == "" {
				platform = "bilibili"
			}
			account := factory.GetCredentialParser(platform)
			if account == nil {
				return c.Reply(exception.LoginUnsupported)
			}
			if scan && check {
				return c.Reply(account.LoginHint())
			}
			if scan {
				return flow.start(c)
			}
			if check {
				return c.Continue(flow.verify)
			}
			status := account.DisplayName() + "：" + account.CredentialStatus(config.BilibiliSession(c.Config())) + "。"
			if input.Platform != "" {
				status += "\n" + account.LoginHint()
			}
			return c.Reply(status)
		})
	return flow
}
