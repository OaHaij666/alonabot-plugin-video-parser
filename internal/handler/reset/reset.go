// Package reset 恢复当前会话对解析开关的默认继承。
package reset

import (
	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/permission"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/exception"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/session"
)

// Register 只允许管理员清除当前会话的命令覆盖，不修改 Profile 和基础配置。
func Register(plugin *sdk.Plugin) {
	plugin.Command("恢复默认解析").Permission(permission.Admin).Description("让当前会话的解析开关重新跟随 Profile 或基础配置").Handle(func(c *sdk.CommandContext) error {
		if !session.Allowed(c.Event()) {
			return c.Reply(exception.ChatRequired)
		}
		if err := session.Reset(c, c.Session()); err != nil {
			return err
		}
		return c.Reply("当前会话的解析开关已恢复跟随 Profile 或基础配置。")
	})
}
