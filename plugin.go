// Package plugin 注册视频链接自动解析和管理员命令。
package plugin

import (
	"github.com/AlonaBot/AlonaBot/sdk"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/account"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/autoparse"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/settings"
)

// New 创建独立的插件实例。凭证命令和消息监听器共享同一组平台解析器。
func New() *sdk.Plugin {
	p := sdk.NewPlugin()
	factory := parser.NewFactory()
	p.OnConfigLoad(settings.Migrate)
	account.Register(p, factory)
	autoparse.Register(p, factory)
	return p
}
