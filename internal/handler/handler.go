// Package handler 统一注册视频解析插件的管理员命令。
package handler

import (
	"github.com/AlonaBot/AlonaBot/sdk"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/handler/disable"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/handler/enable"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/handler/login"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/handler/logout"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

// Register 为当前插件注册会话开关和凭证管理命令。
func Register(plugin *sdk.Plugin, factory *parser.Factory) {
	enable.Register(plugin)
	disable.Register(plugin)
	loginFlow := login.Register(plugin, factory)
	logout.Register(plugin, factory, loginFlow.Clear)
}
