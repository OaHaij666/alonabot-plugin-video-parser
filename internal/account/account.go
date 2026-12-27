// Package account 管理解析器的单账号凭证，所有会话共用插件基础配置。
//
// [Register] 注册私聊命令和配置校验。各平台自行解释凭证格式和状态。
package account

import (
	"context"
	"fmt"
	"strings"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/config"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/AlonaBot/AlonaBot/sdk/message"
	"github.com/AlonaBot/AlonaBot/sdk/permission"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

type handler struct {
	plugin  *sdk.Plugin
	factory *parser.Factory
}

// Register 在启动和配置变更时校验凭证，并注册管理员登录与退出命令。
func Register(plugin *sdk.Plugin, factory *parser.Factory) {
	p := &handler{plugin: plugin, factory: factory}
	plugin.OnStart(func(context.Context) error { return p.checkParsers(plugin.Config()) })
	plugin.OnConfigChanged(func(_ context.Context, change config.Change) error { return p.checkParsers(change.New) })
	plugin.Command("解析器登录").Permission(permission.Admin).Description("私聊查看凭证状态或平台登录说明").Handle(p.login)
	plugin.Command("解析器退出").Permission(permission.Admin).Description("私聊清除指定平台的登录凭证").Handle(p.logout)
}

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
	return c.Reply(p.accountStatus(c.Config().TemplateList("parsers")))
}

func (p *handler) accountStatus(entries []config.Template) string {
	var lines []string
	for _, platform := range p.factory.Parsers() {
		account, ok := platform.(parser.CredentialParser)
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

	// 2. 以同一份基础配置快照重建模板列表，保留重复条目的顺序。
	cfg, revision := p.plugin.ConfigSnapshot()
	entries := cfg.TemplateList("parsers")
	list := make([]map[string]any, 0, len(entries))
	found := false
	for _, entry := range entries {
		// Core 按位置和模板保留省略的密钥。每行都要原位写回，仅显式清空目标凭证。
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

	// 3. 按读取时的修订号提交。修订已生效时，单独提示文件同步失败。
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

// checkParsers 只允许同一平台的首条配置保存凭证，首条留空时也拒绝后续条目中的凭证。
func (p *handler) checkParsers(cfg config.Config) error {
	seen := make(map[string]bool)
	for _, entry := range cfg.TemplateList("parsers") {
		account := p.account(entry.Key())
		if account == nil {
			continue
		}
		raw := entry.String("credential")
		if seen[entry.Key()] && raw != "" {
			return fmt.Errorf("请只在第一条 %s 配置中填写客户端凭证", account.DisplayName())
		}
		seen[entry.Key()] = true
		if err := account.ValidateCredential(raw); err != nil {
			return err
		}
	}
	return nil
}
