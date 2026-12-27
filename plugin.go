// Package plugin 自动解析会话中的视频链接和分享卡片。
package plugin

import (
	"context"
	"embed"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/component"
	"github.com/AlonaBot/AlonaBot/sdk/config"
	"github.com/AlonaBot/AlonaBot/sdk/permission"
	"github.com/AlonaBot/AlonaBot/sdk/rule"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

//go:embed plugin.yaml plugin_config_schema.json assets/icon.webp
var projectFiles embed.FS

func New() *sdk.Plugin {
	plugin := sdk.NewPlugin(component.FromFS(projectFiles))
	p := &handler{plugin: plugin, factory: parser.NewFactory()}
	plugin.OnConfigLoad(migrateConfig)
	plugin.OnStart(func(context.Context) error { return p.checkParsers(plugin.Config()) })
	plugin.OnConfigChanged(func(_ context.Context, change config.Change) error { return p.checkParsers(change.New) })
	plugin.Command("启用解析").Permission(permission.Admin).Description("在当前会话启用自动解析").Handle(toggle(true))
	plugin.Command("关闭解析").Permission(permission.Admin).Description("在当前会话关闭自动解析").Handle(toggle(false))
	plugin.Command("解析器登录").Permission(permission.Admin).Description("私聊查看登录状态或登录指定平台").Handle(p.login)
	plugin.Command("解析器退出").Permission(permission.Admin).Description("私聊清除指定平台的登录凭证").Handle(p.logout)
	plugin.OnMessage().ID("parse.detect").Priority(-5).Rule(rule.NotCommand()).Handle(p.detect)
	return plugin
}

type handler struct {
	plugin  *sdk.Plugin
	factory *parser.Factory
	jobs    jobGate
}
