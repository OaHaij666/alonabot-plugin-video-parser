// Package enable 处理当前会话的“启用解析”命令。
package enable

import (
	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/permission"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/exception"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/session"
)

// Register 注册仅管理员可用的“启用解析”命令。
func Register(plugin *sdk.Plugin) {
	plugin.Command("启用解析").Permission(permission.Admin).Description("在当前会话启用自动解析").Handle(handle)
}

// handle 先保存会话设置，回复失败时设置仍然生效。
func handle(c *sdk.CommandContext) error {
	if !session.Allowed(c.Event()) {
		return c.Reply(exception.ChatRequired)
	}
	if err := session.Set(c, c.Session(), true); err != nil {
		return err
	}
	return c.Reply("已在当前会话启用自动解析。")
}
