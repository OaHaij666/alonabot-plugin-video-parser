// Package handler 注册和执行自动解析与凭证管理命令。
package handler

import (
	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/permission"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/session"
)

type handler struct {
	plugin  *sdk.Plugin
	factory *parser.Factory
}

const (
	enableCommand  = "启用解析"
	disableCommand = "关闭解析"
	loginCommand   = "解析器登录"
	logoutCommand  = "解析器退出"
)

// Register 注册四条管理员命令，凭证操作另限私聊。
func Register(plugin *sdk.Plugin, factory *parser.Factory) {
	p := &handler{plugin: plugin, factory: factory}
	plugin.Command(enableCommand).Permission(permission.Admin).Description("在当前会话启用自动解析").Handle(toggle(true))
	plugin.Command(disableCommand).Permission(permission.Admin).Description("在当前会话关闭自动解析").Handle(toggle(false))
	plugin.Command(loginCommand).Permission(permission.Admin).Description("私聊查看凭证状态或平台登录说明").Handle(p.login)
	plugin.Command(logoutCommand).Permission(permission.Admin).Description("私聊清除指定平台的登录凭证").Handle(p.logout)
}

// toggle 只写当前会话的覆盖值，回复失败时已保存的选择仍然生效。
func toggle(enabled bool) func(*sdk.CommandContext) error {
	return func(c *sdk.CommandContext) error {
		if !session.Allowed(c.Event()) {
			return c.Reply("请在私聊或群聊中使用。")
		}
		if err := session.Set(c, c.Session(), enabled); err != nil {
			return err
		}
		if enabled {
			return c.Reply("已在当前会话启用自动解析。")
		}
		return c.Reply("已在当前会话关闭自动解析。")
	}
}
