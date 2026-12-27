package plugin

import (
	"strings"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/config"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

type credentialParser interface {
	parser.Parser
	DisplayName() string
	ValidateCredential(string) error
	CredentialStatus(string) string
	LoginHint() string
}

type loginArgs struct {
	Platform string `arg:"平台,raw" default:""`
}
type logoutArgs struct {
	Platform string `arg:"平台,raw"`
}

func (p *handler) account(name string) credentialParser {
	platform, err := p.factory.GetByName(name)
	if err != nil {
		return nil
	}
	account, _ := platform.(credentialParser)
	return account
}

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
	return c.Reply(p.accountStatus(c.Config().TemplateList("parsers")))
}

func (p *handler) accountStatus(entries []config.Template) string {
	var lines []string
	for _, platform := range p.factory.Parsers() {
		account, ok := platform.(credentialParser)
		if !ok {
			continue
		}
		var raw string
		for _, entry := range entries {
			if entry.Key() == account.Name() {
				raw = entry.String("credential")
				break
			}
		}
		lines = append(lines, account.DisplayName()+"："+account.CredentialStatus(raw)+"。")
	}
	return strings.Join(lines, "\n")
}

func (p *handler) logout(c *sdk.CommandContext, args logoutArgs) error {
	if c.Event().ChatType != message.ChatPrivate {
		return c.Reply("请私聊机器人使用解析器退出。")
	}
	account := p.account(args.Platform)
	if account == nil {
		return c.Reply("该平台暂不支持退出。")
	}
	cfg, revision := p.plugin.ConfigSnapshot()
	entries := cfg.TemplateList("parsers")
	list := make([]map[string]any, 0, len(entries))
	found := false
	for _, entry := range entries {
		// 同位置同模板的密钥由 Core 保留，只有目标凭证显式清空。
		fields := map[string]any{"endpoint": entry.String("endpoint")}
		if entry.Key() == account.Name() && !found {
			if entry.String("credential") == "" {
				break
			}
			found = true
			fields["credential"] = ""
		}
		list = append(list, map[string]any{entry.Key(): fields})
	}
	if !found {
		return c.Reply("尚未填写 " + account.DisplayName() + " 客户端凭证。")
	}
	result, err := p.plugin.UpdateConfig(c, revision, map[string]any{"parsers": list})
	if err != nil && result.Revision != 0 {
		return c.Reply("已清除 " + account.DisplayName() + " 客户端凭证，但配置文件同步失败。")
	}
	if errcode.Of(err) == errcode.FailedPrecondition {
		return c.Reply("配置已变更或有待应用的修改，请检查配置后重试。")
	}
	if err != nil {
		return err
	}
	return c.Reply("已清除 " + account.DisplayName() + " 客户端凭证。")
}
