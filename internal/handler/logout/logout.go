// Package logout 处理“解析器退出”命令。
package logout

import (
	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/AlonaBot/AlonaBot/sdk/message"
	"github.com/AlonaBot/AlonaBot/sdk/permission"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/exception"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

type args struct {
	Platform string `arg:"平台,raw"`
}

// Register 注册仅管理员可用的“解析器退出”命令。
func Register(plugin *sdk.Plugin, factory *parser.Factory, clear func() (canceled, cleared bool, err error)) {
	plugin.Command("解析器退出").
		Permission(permission.Admin).
		Description("私聊清除指定平台的登录凭证").
		Handle(func(c *sdk.CommandContext, input args) error {
			// 1. 在私聊中确认目标平台支持凭证管理。
			if c.Event().ChatType != message.ChatPrivate {
				return c.Reply(exception.LogoutPrivate)
			}
			account := factory.GetCredentialParser(input.Platform)
			if account == nil {
				return c.Reply(exception.LogoutUnsupported)
			}

			// 2. 区分配置冲突、未填写和生效后同步失败。
			canceled, cleared, err := clear()
			if err != nil && cleared {
				return c.Reply(exception.CredentialSyncFailed(account.DisplayName()))
			}
			if errcode.Of(err) == errcode.FailedPrecondition {
				return c.Reply(exception.ConfigConflict)
			}
			if err != nil {
				return c.Reply("无法清除 B 站 SESSDATA，请检查管理端配置后重试。")
			}
			switch {
			case cleared:
				return c.Reply("已清除 B 站 SESSDATA，恢复游客模式。")
			case canceled:
				return c.Reply("已取消 B 站扫码登录，仍使用游客模式。")
			default:
				return c.Reply("B 站未保存 SESSDATA，正在使用游客模式。")
			}
		})
}
