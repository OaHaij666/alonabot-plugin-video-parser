package handler

import (
	"strings"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/render"
)

type loginArgs struct {
	Platform string `arg:"平台,raw" default:""`
}

type logoutArgs struct {
	Platform string `arg:"平台,raw"`
}

// account 按名称或别名查找平台，未知平台和未实现凭证接口的平台均返回 nil。
func (p *handler) account(name string) parser.CredentialParser {
	platform, err := p.factory.GetByName(name)
	if err != nil {
		return nil
	}
	account, _ := platform.(parser.CredentialParser)
	return account
}

// login 未指定平台时列出凭证填写情况，指定平台时返回该平台的登录说明。
func (p *handler) login(c *sdk.CommandContext, args loginArgs) error {
	if c.Event().ChatType != message.ChatPrivate {
		return c.Reply("请私聊机器人使用解析器登录。")
	}
	if strings.TrimSpace(args.Platform) != "" {
		account := p.account(args.Platform)
		if account == nil {
			return c.Reply("该平台暂不支持登录。")
		}
		return c.Reply(account.LoginHint())
	}
	var cfg config.Values
	if err := c.Config().Bind(&cfg); err != nil {
		return err
	}
	text, err := p.accountStatus(cfg)
	if err != nil {
		return err
	}
	return c.Reply(text)
}

// accountStatus 按注册顺序列出具备凭证管理能力的平台。
func (p *handler) accountStatus(cfg config.Values) (string, error) {
	var lines []string
	for _, platform := range p.factory.Parsers() {
		account, ok := platform.(parser.CredentialParser)
		if !ok {
			continue
		}
		status, err := cfg.CredentialStatus(account)
		if err != nil {
			return "", err
		}
		lines = append(lines, render.AccountStatus(account.DisplayName(), status))
	}
	return strings.Join(lines, "\n"), nil
}

// logout 清除所有会话共用的本地凭证，不撤销平台授权。
func (p *handler) logout(c *sdk.CommandContext, args logoutArgs) error {
	// 1. 在私聊中确认目标平台支持凭证管理。
	if c.Event().ChatType != message.ChatPrivate {
		return c.Reply("请私聊机器人使用解析器退出。")
	}
	account := p.account(args.Platform)
	if account == nil {
		return c.Reply("该平台暂不支持退出。")
	}

	// 2. 区分配置冲突、未填写和生效后同步失败。
	cleared, err := config.ClearCredential(c, p.plugin, account)
	if err != nil && cleared {
		return c.Reply("已清除 " + account.DisplayName() + " 客户端凭证，但配置文件同步失败。")
	}
	if errcode.Of(err) == errcode.FailedPrecondition {
		return c.Reply("配置已变更或有待应用的修改，请检查配置后重试。")
	}
	if err != nil {
		return err
	}
	if !cleared {
		return c.Reply("尚未填写 " + account.DisplayName() + " 客户端凭证。")
	}
	return c.Reply("已清除 " + account.DisplayName() + " 客户端凭证。")
}
