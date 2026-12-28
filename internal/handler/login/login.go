// Package login 处理“解析器登录”命令。
package login

import (
	"strings"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/message"
	"github.com/AlonaBot/AlonaBot/sdk/permission"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/exception"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

type args struct {
	Platform string `arg:"平台,raw" default:""`
}

// Register 注册仅管理员可用的“解析器登录”命令。
func Register(plugin *sdk.Plugin, factory *parser.Factory) {
	plugin.Command("解析器登录").
		Permission(permission.Admin).
		Description("私聊查看凭证状态或平台登录说明").
		Handle(func(c *sdk.CommandContext, input args) error {
			if c.Event().ChatType != message.ChatPrivate {
				return c.Reply(exception.LoginPrivate)
			}
			if strings.TrimSpace(input.Platform) != "" {
				account := factory.GetCredentialParser(input.Platform)
				if account == nil {
					return c.Reply(exception.LoginUnsupported)
				}
				return c.Reply(account.LoginHint())
			}
			var cfg config.Config
			if err := c.Config().Bind(&cfg); err != nil {
				return err
			}
			var lines []string
			for _, platform := range factory.Parsers() {
				account, ok := platform.(parser.CredentialParser)
				if !ok {
					continue
				}
				status, err := cfg.CredentialStatus(account)
				if err != nil {
					return err
				}
				lines = append(lines, account.DisplayName()+"："+status+"。")
			}
			return c.Reply(strings.Join(lines, "\n"))
		})
}
